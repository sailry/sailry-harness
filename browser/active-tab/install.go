// Package browserextension prepares the bundled unpacked extension on a user's request.
package browserextension

import (
	"bytes"
	"embed"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/sailry/sailry-harness/internal/node/externalbrowser/tabbridge"
)

//go:embed extension/*.js extension/*.html extension/*.json extension/*.png
var files embed.FS

// EdgeStoreURL identifies the same extension authorized by the native host.
const EdgeStoreURL = "https://microsoftedge.microsoft.com/addons/detail/sailry-browser/" + tabbridge.EdgeStoreID

// RegisterEdge connects the store build without extracting an offline copy.
func RegisterEdge() error { return tabbridge.Install("edge") }

// Preparation describes the shared folder and any partial registration failure.
type Preparation struct {
	Path          string
	FailedBrowser string
}

func Prepare() (Preparation, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return Preparation{}, err
	}
	return prepare(filepath.Join(root, "Sailry"), tabbridge.Install)
}

func prepare(root string, install func(string) error) (Preparation, error) {
	path, err := extract(root)
	if err != nil {
		return Preparation{}, err
	}
	result := Preparation{Path: path}
	chrome, edge := install("chrome"), install("edge")
	switch {
	case chrome != nil && edge != nil:
		return result, errors.Join(chrome, edge)
	case chrome != nil:
		result.FailedBrowser = "Chrome"
	case edge != nil:
		result.FailedBrowser = "Edge"
	}
	return result, nil
}

// Keep an unpacked release immutable. Refuse modified or extra files instead
// of directing the user to load an unverified extension.
func extract(root string) (string, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	entries, err := files.ReadDir("extension")
	if err != nil {
		return "", err
	}
	target := filepath.Join(root, "Sailry Browser 1.3.2")
	if info, err := os.Lstat(target); err == nil {
		list, err := os.ReadDir(target)
		// Finder can add this file when the folder opens.
		list = slices.DeleteFunc(list, func(entry os.DirEntry) bool {
			return entry.Name() == ".DS_Store" && entry.Type().IsRegular()
		})
		if !info.IsDir() || err != nil || len(list) != len(entries) {
			return "", errors.New("unexpected browser extension directory")
		}
		for i, entry := range entries {
			if !list[i].Type().IsRegular() || list[i].Name() != entry.Name() {
				return "", errors.New("unexpected extension file")
			}
			data, err := os.ReadFile(filepath.Join(target, entry.Name()))
			expected, _ := files.ReadFile("extension/" + entry.Name())
			if err != nil || !bytes.Equal(data, expected) {
				return "", errors.New("modified browser extension")
			}
		}
		return target, nil
	}
	dir, err := os.MkdirTemp(root, ".extension-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	for _, entry := range entries {
		data, err := files.ReadFile("extension/" + entry.Name())
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, entry.Name()), data, 0600); err != nil {
			return "", err
		}
	}
	return target, os.Rename(dir, target)
}
