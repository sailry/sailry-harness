// Package raster identifies image formats eligible for text extraction.
package raster

import (
	"path/filepath"
	"strings"
)

func Supported(name string) bool {
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(name), ".")) {
	case "png", "jpg", "jpeg", "webp", "gif":
		return true
	}
	return false
}
