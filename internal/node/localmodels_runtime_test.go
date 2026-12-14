package node

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/localmodels/features"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/office"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// textPDF is a one-page document with a text layer.
func textPDF() []byte {
	content := "BT /F1 24 Tf 20 40 Td (Hello) Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var document bytes.Buffer
	document.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for index, object := range objects {
		offsets[index] = document.Len()
		fmt.Fprintf(&document, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	start := document.Len()
	fmt.Fprintf(&document, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&document, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&document, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, start)
	return document.Bytes()
}

// TestLocalModelRuntime checks document inspection on a Node that has no
// onnxruntime library beside its executable and no installed model: the
// runtimes are unavailable, OCR requests report their configuration fault and
// documents with text are read as before. Starting and stopping the Node
// takes most of its two seconds.
func TestLocalModelRuntime(t *testing.T) {
	t.Parallel()
	environment := process.NewEnvironment([]string{"PATH=/usr/bin:/bin"})
	node, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), Options{
		Environment: &environment, MCP: fixtureMCPOptions(),
		LocalModels: localmodels.Options{Capabilities: LocalModelCapabilities()},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer node.Stop(context.Background())
	registry := node.localModels.registry

	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	code := func(err error) protocol.ErrorCode {
		var fault *protocol.Fault
		if errors.As(err, &fault) {
			return fault.Code
		}
		return ""
	}

	t.Run("embedding default requires installation", func(t *testing.T) {
		kind := protocol.ModelsKindEmbedding
		read := func() protocol.ModelsLocalSettings {
			t.Helper()
			value, valid := dispatchPayload[protocol.ModelsLocalSettings](commandFixture(t, node, protocol.Command{Kind: "read_local_model_settings"}).Data)
			if !valid {
				t.Fatal("local model settings were not returned")
			}
			return value
		}
		initial := read()
		if choice := initial.Choices[kind]; choice.Enabled || choice.Model != nil {
			t.Fatalf("new embedding defaults = %+v, want keyword only", choice)
		}
		draft := read()
		draft.Choices[kind] = protocol.ModelsLocalChoice{Enabled: true, Model: new(localmodels.DefaultEmbedding)}
		save := func() *protocol.Fault {
			t.Helper()
			command := protocol.Command{Kind: "save_local_model_settings", Data: draft}
			return dispatchFixture(t, node, node.ID(), protocol.NewRequest(node.ID(), command)).Fault
		}
		if fault := save(); fault == nil || fault.Code != protocol.ErrorCodeNotConfigured {
			t.Fatalf("selecting an uninstalled model failed with %v, want not configured", fault)
		}
		draft.Revision++
		if fault := save(); fault == nil || fault.Code != protocol.ErrorCodeRevisionConflict {
			t.Fatalf("saving at the wrong revision failed with %v, want revision conflict", fault)
		}
		if stored, applied := read(), registry.Settings(); !reflect.DeepEqual(stored, initial) || !reflect.DeepEqual(applied, initial) {
			t.Fatalf("rejected choice changed the settings: persisted %+v, applied %+v", stored, applied)
		}
	})

	for _, kind := range []protocol.ModelsKind{protocol.ModelsKindEmbedding, protocol.ModelsKindOcr} {
		t.Run("unavailable "+string(kind), func(t *testing.T) {
			err := registry.Capabilities().Ensure(kind)
			want := "ONNX Runtime file is unavailable"
			if !features.ONNX || kind == protocol.ModelsKindOcr && !features.OCR {
				want = "runtime is unavailable"
			}
			if code(err) != protocol.ErrorCodeUnavailable || !strings.Contains(err.Error(), want) {
				t.Fatalf("Ensure = %v", err)
			}
		})
	}

	inspections := []struct {
		name    string
		file    string
		data    []byte
		code    protocol.ErrorCode
		message string
	}{
		{"image without a model", "scan.png", picture.Bytes(), protocol.ErrorCodeNotConfigured, "an OCR model must be installed"},
		{"image by extension only", "notes.JPEG", []byte("not an image"), protocol.ErrorCodeUnavailable, "OCR failed: "},
		{"oversized image", "huge.gif", []byte("GIF89a\x40\x1f\x40\x1f\x00\x00\x00"), protocol.ErrorCodeInvalidRequest, "OCR image dimensions exceed their limit"},
		{"unsupported file", "notes.txt", []byte("text"), protocol.ErrorCodeInvalidRequest, "supported extensions"},
	}
	for _, test := range inspections {
		t.Run(test.name, func(t *testing.T) {
			if !features.OCR && test.file != "notes.txt" {
				test.code, test.message = protocol.ErrorCodeUnavailable, "OCR is unavailable"
			}
			_, err := node.inspectDocument(t.Context(), test.file, test.data, 0)
			if code(err) != test.code || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("inspectDocument error = %v, want %s %q", err, test.code, test.message)
			}
		})
	}

	t.Run("document with text", func(t *testing.T) {
		data := textPDF()
		want, err := office.Inspect("report.pdf", data, 0)
		if err != nil || len(want.Sections) != 1 || !strings.Contains(want.Sections[0].Text, "Hello") {
			t.Fatalf("office.Inspect = %#v, %v", want, err)
		}
		got, err := node.inspectDocument(t.Context(), "report.pdf", data, 0)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("inspectDocument = %#v, %v", got, err)
		}
		if _, err := node.inspectDocument(t.Context(), "report.pdf", data, 2); code(err) != protocol.ErrorCodeInvalidRequest {
			t.Fatalf("offset error = %v", err)
		}
	})

	// A deleted model leaves the catalog and its per-kind limit, unless the
	// settings or a knowledge collection still name it. Its own Node has
	// runtimes that accept registrations; nothing is downloaded or loaded.
	t.Run("deleting a model forgets its registration", func(t *testing.T) {
		load := func(localmodels.Resource, bool) (localmodels.Engine, error) {
			return localmodels.Engine{}, errors.New("no model is loaded")
		}
		node, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), Options{
			Environment: &environment, MCP: fixtureMCPOptions(),
			LocalModels: localmodels.Options{Capabilities: localmodels.Capabilities{
				protocol.ModelsKindDecision: {Load: load}, protocol.ModelsKindEmbedding: {Load: load},
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer node.Stop(context.Background())
		source := protocol.ModelsSource{Hub: protocol.ModelsHubHuggingFace, Repository: "org/model", Revision: strings.Repeat("0123456789abcdef", 3)[:40]}
		asset := func(name string) protocol.ModelsAsset {
			return protocol.ModelsAsset{Source: source, Path: name, Name: name, Bytes: 4, Sha256: strings.Repeat("ab", 32)}
		}
		decision := protocol.ModelsDefinition{Source: source, Name: "Fixture decision", License: "mit",
			Format: protocol.ModelsFormat{Kind: "decision", Data: protocol.ModelsFormatDecisionPayload{}},
			Assets: []protocol.ModelsAsset{asset("model.gguf")}}
		embedding := protocol.ModelsDefinition{Source: source, Name: "Fixture embedding", License: "mit",
			Format: protocol.ModelsFormat{Kind: "static", Data: protocol.ModelsFormatStaticPayload{Dimension: 8}},
			Assets: []protocol.ModelsAsset{asset("config.json"), asset("model.safetensors"), asset("tokenizer.json")}}
		register := func(definition protocol.ModelsDefinition) string {
			t.Helper()
			output := commandFixture(t, node, protocol.Command{Kind: "register_local_model", Data: protocol.CommandRegisterLocalModelPayload{Definition: definition}})
			registered, _ := dispatchPayload[protocol.OutputLocalModelPayload](output.Data)
			return registered.ID
		}
		listed := func(id string) bool {
			t.Helper()
			catalog, _ := dispatchPayload[protocol.ModelsCatalog](commandFixture(t, node, protocol.Command{Kind: "read_local_models", Data: protocol.CommandReadLocalModelsPayload{}}).Data)
			stored := false
			if err := node.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
				return db.QueryRowContext(t.Context(), "SELECT EXISTS(SELECT 1 FROM local_models WHERE id=?1)", id).Scan(&stored)
			}); err != nil {
				t.Fatal(err)
			}
			known := slices.ContainsFunc(catalog.Models, func(model protocol.ModelsLocalModel) bool { return model.ID == id })
			if known != stored {
				t.Fatalf("model %s listed %v, stored %v", id, known, stored)
			}
			return known
		}
		remove := func(id string) {
			t.Helper()
			commandFixture(t, node, protocol.Command{Kind: "delete_local_model", Data: protocol.CommandDeleteLocalModelPayload{ID: id}})
		}
		choose := func(kind protocol.ModelsKind, model *string) {
			t.Helper()
			settings, _ := dispatchPayload[protocol.ModelsLocalSettings](commandFixture(t, node, protocol.Command{Kind: "read_local_model_settings"}).Data)
			settings.Choices[kind] = protocol.ModelsLocalChoice{Enabled: model != nil, Model: model}
			commandFixture(t, node, protocol.Command{Kind: "save_local_model_settings", Data: settings})
		}

		// Its files were never installed: the registration alone goes.
		id := register(decision)
		if !listed(id) {
			t.Fatal("a registered model is not listed")
		}
		remove(id)
		if listed(id) {
			t.Fatal("a deleted model is still registered")
		}

		// The selected model keeps its registration until it is no longer
		// selected, so the choice keeps its name.
		id = register(decision)
		choose(protocol.ModelsKindDecision, &id)
		remove(id)
		if !listed(id) {
			t.Fatal("deleting the selected model removed its registration")
		}
		choose(protocol.ModelsKindDecision, nil)
		remove(id)
		if listed(id) {
			t.Fatal("a deleted model is still registered after its selection was cleared")
		}

		// So does the model a knowledge collection names.
		id = register(embedding)
		created, _ := dispatchPayload[protocol.KnowledgeCollection](commandFixture(t, node, protocol.Command{Kind: "create_knowledge_collection",
			Data: protocol.CommandCreateKnowledgeCollectionPayload{Definition: protocol.KnowledgeDefinition{
				Name: "Fixture", Model: &id, Globs: []string{}, Tags: []string{}, SharedWith: []string{},
				Source: protocol.KnowledgeSource{Kind: "directory", Data: protocol.KnowledgeSourceDirectoryPayload{Path: t.TempDir()}},
			}}}).Data)
		remove(id)
		if !listed(id) {
			t.Fatal("deleting a collection's model removed its registration")
		}
		commandFixture(t, node, protocol.Command{Kind: "delete_knowledge_collection",
			Data: protocol.CommandDeleteKnowledgeCollectionPayload{ID: created.ID, ExpectedRevision: created.Revision}})
		remove(id)
		if listed(id) {
			t.Fatal("a deleted model is still registered after its collection was deleted")
		}

		// A pinned model has no registration and stays listed.
		remove(localmodels.DefaultEmbedding)
		catalog, _ := dispatchPayload[protocol.ModelsCatalog](commandFixture(t, node, protocol.Command{Kind: "read_local_models", Data: protocol.CommandReadLocalModelsPayload{}}).Data)
		if !slices.ContainsFunc(catalog.Models, func(model protocol.ModelsLocalModel) bool { return model.ID == localmodels.DefaultEmbedding }) {
			t.Fatal("deleting a pinned model removed it from the catalog")
		}
	})

	t.Run("OCR disabled", func(t *testing.T) {
		settings := registry.Settings()
		settings.Choices[protocol.ModelsKindOcr] = protocol.ModelsLocalChoice{}
		if err := registry.Configure(settings, nil); err != nil {
			t.Fatal(err)
		}
		_, err := node.inspectDocument(t.Context(), "scan.png", picture.Bytes(), 0)
		if !features.OCR {
			if code(err) != protocol.ErrorCodeUnavailable {
				t.Fatalf("disabled OCR returned %v", err)
			}
			return
		}
		if code(err) != protocol.ErrorCodeNotConfigured || !strings.Contains(err.Error(), "OCR is disabled") {
			t.Fatalf("inspectDocument error = %v", err)
		}
	})

	t.Run("PDF text and image modes", func(t *testing.T) {
		data := textPDF()
		textOut, err := node.inspectDocumentOptions(t.Context(), "report.pdf", data, protocol.OfficeRead{Mode: "text", Pages: []uint32{1, 1}})
		if err != nil {
			t.Fatalf("PDF text mode page 1 failed: %v", err)
		}
		if textOut.TotalPages == nil || *textOut.TotalPages != 1 || len(textOut.Sections) != 1 || !strings.Contains(textOut.Sections[0].Text, "Hello") || len(textOut.InlineData) != 0 {
			t.Fatalf("unexpected PDF text inspection: %+v", textOut)
		}
		defaultOut, err := node.inspectDocumentOptions(t.Context(), "report.pdf", data, protocol.OfficeRead{Pages: []uint32{1, 1}})
		if err != nil || !reflect.DeepEqual(defaultOut, textOut) {
			t.Fatalf("default page mode differs from explicit text: %+v, %v", defaultOut, err)
		}
		rendered, err := node.inspectDocumentOptions(t.Context(), "report.pdf", data, protocol.OfficeRead{Mode: "images", Pages: []uint32{1, 1}})
		if err != nil {
			t.Fatalf("render PDF page 1 failed: %v", err)
		}
		if rendered.TotalPages == nil || *rendered.TotalPages != 1 || len(rendered.InlineData) != 1 || len(rendered.Sections) != 1 {
			t.Fatalf("unexpected rendered inspection: %+v", rendered)
		}
		raw, err := base64.StdEncoding.DecodeString(rendered.InlineData[0].Data)
		if err != nil {
			t.Fatalf("invalid base64 page image: %v", err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			t.Fatalf("rendered PDF page is not a valid image: %+v %v", cfg, err)
		}
		// Image mode without explicit pages renders from offset.
		byOffset, err := node.inspectDocumentOptions(t.Context(), "report.pdf", data, protocol.OfficeRead{Mode: "images", Offset: 0})
		if err != nil || len(byOffset.InlineData) != 1 || byOffset.Next != nil {
			t.Fatalf("render PDF images by offset failed: %+v %v", byOffset, err)
		}
		for _, bad := range []struct {
			name string
			file string
			data []byte
			opts protocol.OfficeRead
		}{
			{"non-pdf text mode", "notes.docx", []byte("not pdf"), protocol.OfficeRead{Mode: "text"}},
			{"non-pdf image mode", "notes.docx", []byte("not pdf"), protocol.OfficeRead{Mode: "images", Pages: []uint32{1}}},
			{"invalid mode", "report.pdf", data, protocol.OfficeRead{Mode: "raw"}},
			{"zero page", "report.pdf", data, protocol.OfficeRead{Mode: "images", Pages: []uint32{0}}},
			{"out of range page", "report.pdf", data, protocol.OfficeRead{Mode: "images", Pages: []uint32{2}}},
			{"out of range offset", "report.pdf", data, protocol.OfficeRead{Mode: "images", Offset: 1}},
			{"too many image pages", "report.pdf", data, protocol.OfficeRead{Mode: "images", Pages: []uint32{1, 2, 3, 4, 5}}},
		} {
			if _, err := node.inspectDocumentOptions(t.Context(), bad.file, bad.data, bad.opts); code(err) != protocol.ErrorCodeInvalidRequest {
				t.Errorf("%s: got %v, want invalid_request", bad.name, err)
			}
		}
	})
}
