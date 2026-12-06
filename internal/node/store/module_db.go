package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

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

// OpenAllModuleDBs opens any valid on-disk module databases under
// <profile>/storage/modules/*.turso that have not yet been opened and returns
// all module database handles in deterministic namespace order.
func (storage *Store) OpenAllModuleDBs(ctx context.Context) ([]*Handle, error) {
	if storage == nil {
		return nil, core.ErrStopped
	}
	storage.moduleDBsMu.Lock()
	defer storage.moduleDBsMu.Unlock()
	dir := filepath.Join(storage.Profile, "storage", "modules")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".turso") {
			continue
		}
		namespace := strings.TrimSuffix(name, ".turso")
		if !validModuleDBNamespace.MatchString(namespace) {
			continue
		}
		if storage.moduleDBs != nil && storage.moduleDBs[namespace] != nil {
			continue
		}
		handle, err := OpenHandle(ctx, filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if storage.moduleDBs == nil {
			storage.moduleDBs = make(map[string]*Handle)
		}
		storage.moduleDBs[namespace] = handle
	}
	if len(storage.moduleDBs) == 0 {
		return nil, nil
	}
	namespaces := make([]string, 0, len(storage.moduleDBs))
	for ns, h := range storage.moduleDBs {
		if h != nil {
			namespaces = append(namespaces, ns)
		}
	}
	slices.Sort(namespaces)
	handles := make([]*Handle, 0, len(namespaces))
	for _, ns := range namespaces {
		handles = append(handles, storage.moduleDBs[ns])
	}
	return handles, nil
}
