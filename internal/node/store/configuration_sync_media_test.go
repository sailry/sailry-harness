package store

import (
	"database/sql"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConfigurationMirrorRetainsUnsupportedMediaBinding(t *testing.T) {
	target, executor, desktop, remote := controllerCacheFixture(t)
	_, _, source := schemaFixture(t)
	ctx := t.Context()
	var doc ConfigurationDocument
	if err := source.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		doc, err = ExportConfigurationSync(ctx, db, desktop)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	provider := providerFixture()
	doc.Providers = []ConfigurationProvider{{Provider: provider}}
	kind := protocol.MediaKindVideo
	binding := protocol.MediaBinding{Provider: provider.ID, Model: provider.DefaultModel}
	doc.Media.Bindings = map[protocol.MediaKind]*protocol.MediaBinding{kind: &binding}
	if err := target.Node.Write(remote, func(db *sql.Conn) error {
		if _, err := ApplyConfigurationSync(remote, db, executor, doc, ConfigurationTargets{}); err != nil {
			return err
		}
		media, err := ReadMediaSettings(remote, db)
		if err != nil {
			return err
		}
		if got := media.Bindings[kind]; got == nil || *got != binding || len(media.Unavailable) != 1 || media.Unavailable[0] != kind {
			t.Fatal("mirror lost the unavailable binding")
		}
		if p, listed, err := MediaProvider(remote, db, kind, binding); err != nil || !listed || p != nil {
			t.Fatal("listed but unsupported model must not run", err)
		}
		// Only a mirror may restore an existing unsupported assignment.
		if _, _, err := saveMediaSettings(remote, db, protocol.MediaSettings{Revision: media.Revision}); err != nil {
			return err
		}
		media.Revision++
		if _, _, err := saveMediaSettings(remote, db, media); !isFault(err, protocol.ErrorCodeInvalidRequest) {
			t.Fatal("ordinary write accepted unsupported assignment", err)
		}
		for _, bad := range []protocol.MediaBinding{{Provider: provider.ID}, {Model: provider.DefaultModel}} {
			media.Bindings[kind] = &bad
			if _, _, err := storeMediaSettings(remote, db, media, true); err == nil {
				t.Fatal("mirror accepted malformed assignment")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
