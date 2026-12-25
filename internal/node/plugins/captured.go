package plugins

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/protocol"
)

var ErrResourceMissing = &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "plugin resource is missing"}

func (manager *Manager) captured(ctx context.Context, reference protocol.PluginReference) ([]packageEntry, error) {
	directory, err := manager.PackageRoot(reference)
	if err != nil {
		return nil, err
	}
	root, err := core.OpenFiles(directory, core.ManualFiles)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	tree, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer tree.Close()
	return capturePublished(ctx, tree.FS(), root.Open, reference.Digest)
}

// Read the files directly into the canonical digest input. These entry slices
// share a single snapshot, so callers must copy any bytes that escape it.
func capturePublished(ctx context.Context, tree fs.FS, open func(string) (*os.File, error), expected string) ([]packageEntry, error) {
	var entries []packageEntry
	var files []fs.FileInfo
	size := 0
	issues, err := walkPackage(ctx, tree, packageCaptureOptions{maximum: MaxPackageEntries}, func(entry packageEntry, metadata fs.FileInfo, _ int64) (int64, error) {
		entries = append(entries, entry)
		files = append(files, metadata)
		size += entry.headerSize()
		if entry.directory {
			return 0, nil
		}
		size += int(metadata.Size())
		return metadata.Size(), nil
	})
	if err != nil {
		return nil, err
	}
	if len(issues) != 0 {
		return nil, errPackageChanged
	}
	var encoded bytes.Buffer
	encoded.Grow(size + bytes.MinRead)
	openFile := func(name string) (io.ReadCloser, error) { return open(name) }
	for i := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry, metadata := &entries[i], files[i]
		entry.writeHeader(&encoded, metadata.Size())
		if !entry.directory {
			if err := readPackageFile(entry, metadata, openFile, metadata.Size(), &encoded); err != nil {
				return nil, err
			}
		}
	}
	if digestEncodedPackage(encoded.Bytes()) != expected {
		return nil, errPackageChanged
	}
	return entries, nil
}

func (manager *Manager) VerifyPackage(ctx context.Context, reference protocol.PluginReference) error {
	_, err := manager.captured(ctx, reference)
	return err
}

func (manager *Manager) CapturedInfo(ctx context.Context, reference protocol.PluginReference) (protocol.PluginInfo, error) {
	entries, err := manager.captured(ctx, reference)
	if err != nil {
		return protocol.PluginInfo{}, err
	}
	info, err := describePackageWithDigest(entries, nil, reference.Name, reference.Digest, RuntimeFromContext(ctx))
	info.Summary.SettingsRevision = reference.SettingsRevision
	if err != nil {
		return info, err
	}
	return info, EnsureCompatible(info.Summary.Compatibility)
}
