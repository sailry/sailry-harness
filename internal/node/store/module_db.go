package store

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"

	"github.com/sailry/sailry-harness/internal/core"
)

var validModuleDBNamespace = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// OpenModuleDB opens or returns the cached Turso/SQLite handle dedicated to a
// native module under <profile>/storage/modules/<namespace>.turso.
func (storage *Store) OpenModuleDB(ctx context.Context, namespace string) (*Handle, error) {
	if storage == nil {
		return nil, core.ErrStopped
	}
	if !validModuleDBNamespace.MatchString(namespace) {
		return nil, fmt.Errorf("invalid module database namespace %q", namespace)
	}
	storage.moduleDBsMu.Lock()
	defer storage.moduleDBsMu.Unlock()
	if storage.moduleDBs != nil {
		if existing, ok := storage.moduleDBs[namespace]; ok && existing != nil {
			return existing, nil
		}
	}
	dir := filepath.Join(storage.Profile, "storage", "modules")
	if err := core.PrivateDirectory(dir); err != nil {
		return nil, err
	}
	handle, err := OpenHandle(ctx, filepath.Join(dir, namespace+".turso"))
	if err != nil {
		return nil, err
	}
	if storage.moduleDBs == nil {
		storage.moduleDBs = make(map[string]*Handle)
	}
	storage.moduleDBs[namespace] = handle
	return handle, nil
}
