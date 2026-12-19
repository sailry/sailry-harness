package live

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPluginArchiveReview(t *testing.T) {
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	w, err := z.Create("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(w, `{"$schema":"https://agent-plugins.org/schemas/1.0.0/plugin.schema.json","name":"notes","version":"1.2.0","description":"Archive test","extensions":{"dev.sailry.platform":{"api_version":"v1","scope":"host","actions":["http.request"]}}}`); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	manager := plugins.NewManager(t.TempDir())
	defer manager.Close()
	info, err := manager.InspectArchive(t.Context(), bytes.NewReader(archive.Bytes()), int64(archive.Len()), "")
	if err != nil || len(info.Issues) > 0 {
		t.Fatalf("fixture error: %v %+v", err, info.Issues)
	}
	for _, action := range []string{"Cancel", "Install", "Replace", "invalid", "retry"} {
		t.Run(action, func(t *testing.T) {
			node := &directoryUpdateTestNode{stream: protocol.StreamID{3}}
			node.snapshot = protocol.DefaultSnapshot()
			node.snapshot.Node = protocol.NodeID{1}
			var revision uint64
			if action == "Replace" {
				revision = 7
				current := protocol.DefaultPluginSummary()
				current.Name, current.Version, current.Revision = "notes", new("1.0.0"), revision
				current.Compatibility.Kind = "compatible"
				node.snapshot.Plugins = []protocol.PluginSummary{current}
			}
			node.respond = func(request protocol.Request) link.Response {
				switch request.Command.Kind {
				case "upload_plugin":
					spec, _ := detail[protocol.PluginUploadSpec](request.Command.Data)
					return link.Response{Output: protocol.Output{Kind: "plugin_upload", Data: protocol.PluginUpload{Stream: node.stream, Spec: spec}}}
				case "install_plugin_upload":
					return link.Response{Output: protocol.Output{Kind: "ok"}}
				default:
					return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "unexpected command"}}
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			controller := client.New(link.NewLocal(node.snapshot.Node, node.snapshot.Node, node))
			r := &Runtime{ctx: ctx, controller: controller, packages: newPackageState(), busy: map[string]bool{}}
			defer func() { cancel(); r.workers.Wait(); controller.Close() }()
			if err := controller.Start(ctx); err != nil {
				t.Fatal(err)
			}
			downloads := 0
			download := func(_ context.Context, _ string, dst io.Writer) (string, error) {
				downloads++
				if action == "retry" && downloads == 1 {
					return "", io.ErrUnexpectedEOF
				}
				data := archive.Bytes()
				if action == "invalid" {
					data = []byte("invalid")
				}
				_, err := dst.Write(data)
				return "https://cdn.example.org/download", err
			}
			r.beginPluginArchive("https://example.org/path?private=value", download)
			r.beginPluginArchive("https://other.example.org/path", download)
			tester := ui.NewTester(func(c *ui.Context) {
				theme.Apply(c, "", theme.Dark)
				r.mu.Lock()
				queued := r.queue
				r.queue = nil
				r.mu.Unlock()
				for _, apply := range queued {
					apply(c)
				}
				r.pluginArchiveDialog(c)
			}, 850, 720)
			tester.SetLocale("en")
			waitReview := func() *pluginArchiveReview {
				review := r.packages.archiveReview
				for until := time.Now().Add(4 * time.Second); time.Now().Before(until) && review.row.ID == "" && review.failure == ""; {
					tester.Frame()
					time.Sleep(time.Millisecond)
				}
				tester.Frame()
				return review
			}
			review := waitReview()
			wantDownloads, button := 1, action
			if action == "retry" {
				if review.failure != "files_download_failed" {
					t.Fatal("expected a failed download")
				}
				for _, item := range tester.AccessAll() {
					if item.Role == ui.RoleButton && item.Name == "Install" {
						t.Fatal("offered to install after download failed")
					}
				}
				r.beginPluginArchive("https://example.org/path?private=value", download)
				next := waitReview()
				if next == review || next.failure != "" {
					t.Fatal("a fresh activation did not retry the failed download")
				}
				review = next
				wantDownloads, button = 2, "Cancel"
			}
			r.beginPluginArchive("https://other.example.org/path", download)
			if r.packages.archiveReview != review {
				t.Fatal("another link replaced the reviewed archive")
			}
			if len(node.sent("upload_plugin")) != 0 || len(node.sent("install_plugin_upload")) != 0 {
				t.Fatal("started installation without confirmation")
			}
			if action == "invalid" {
				if review.failure == "" || review.row.Installable {
					t.Fatal("invalid archive was installable")
				}
				return
			}
			if !tester.HasText("notes") || !tester.HasText("1.2.0") || !tester.HasText("https://example.org → https://cdn.example.org") || strings.Contains(strings.Join(tester.Texts(), " "), "private") || len(review.row.Permissions) != 1 {
				t.Fatalf("incomplete preview: %v, %s", tester.Texts(), review.failure)
			}
			if err := tester.Click(button); err != nil {
				t.Fatalf("%v: %v", err, tester.Texts())
			}
			for until := time.Now().Add(4 * time.Second); time.Now().Before(until) && r.packages.archiveReview != nil; {
				tester.Frame()
				time.Sleep(time.Millisecond)
			}
			if r.packages.archiveReview != nil {
				t.Fatalf("did not dismiss: %v", tester.Texts())
			}
			r.workers.Wait()
			if downloads != wantDownloads {
				t.Fatal("unexpected redownload")
			}
			sent := node.sent("install_plugin_upload")
			if button == "Cancel" {
				if len(sent) != 0 || len(node.sent("upload_plugin")) != 0 {
					t.Fatal("cancellation installed a plugin")
				}
				return
			}
			if len(sent) != 1 || !bytes.Equal(node.uploaded, archive.Bytes()) {
				t.Fatal("did not install the inspected archive exactly once")
			}
			payload, _ := detail[protocol.CommandInstallPluginUploadPayload](sent[0].Data)
			if payload.ExpectedRevision != revision || payload.Name != "notes" || payload.Stream != node.stream || payload.Source != protocol.PluginUploadSourceArchive {
				t.Fatalf("unexpected install: %+v", payload)
			}
		})
	}
}
