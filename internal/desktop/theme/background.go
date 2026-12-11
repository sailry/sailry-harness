package theme

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"
)

const (
	customBackgroundMaxBytes  = 16 << 20
	customBackgroundMaxPixels = 64 << 20
	customBackgroundMaxEdge   = 2560
)

// CustomBackground configures an optional user-supplied window background image.
type CustomBackground struct {
	File    string  // basename inside profile's backgrounds/ dir; empty disables custom background
	AutoDim bool    // automatically dim the background in dark mode
	Dim     float32 // dark-mode scrim strength, 0..0.85
	Opacity float32 // image opacity, 0.10..1.0
}

// DefaultCustomBackground enables dark-mode auto-dimming at 50% with full image opacity.
var DefaultCustomBackground = CustomBackground{
	AutoDim: true,
	Dim:     0.50,
	Opacity: 1.0,
}

// Normalized clamps Dim and Opacity to valid bounds.
func (b CustomBackground) Normalized() CustomBackground {
	if b.Dim < 0 {
		b.Dim = 0
	} else if b.Dim > 0.85 {
		b.Dim = 0.85
	}
	if b.Opacity <= 0 {
		b.Opacity = 1.0
	} else if b.Opacity < 0.10 {
		b.Opacity = 0.10
	} else if b.Opacity > 1.0 {
		b.Opacity = 1.0
	}
	return b
}

// ValidCustomBackgroundFile reports whether name is a safe managed background filename.
func ValidCustomBackgroundFile(name string) bool {
	if name == "" || len(name) > 128 || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") || strings.ContainsFunc(name, unicode.IsControl) {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp":
		return true
	default:
		return false
	}
}

var customBgState = struct {
	mu      sync.Mutex
	dir     string
	file    string
	bitmap  *ui.Bitmap
	loading bool
	failed  bool
}{}

// SetCustomBackgroundRoot sets the desktop profile directory whose backgrounds/
// subdirectory stores managed custom background images.
func SetCustomBackgroundRoot(profileDir string) {
	dir := ""
	if strings.TrimSpace(profileDir) != "" {
		dir = filepath.Join(profileDir, "backgrounds")
	}
	customBgState.mu.Lock()
	if customBgState.dir != dir {
		customBgState.dir = dir
		customBgState.file = ""
		customBgState.bitmap = nil
		customBgState.loading = false
		customBgState.failed = false
	}
	customBgState.mu.Unlock()
}

// CustomBackgroundBitmap returns the decoded bitmap for file, loading it off the
// UI thread on first request and waking registered picture watchers when ready.
func CustomBackgroundBitmap(file string) *ui.Bitmap {
	if !ValidCustomBackgroundFile(file) {
		return nil
	}
	customBgState.mu.Lock()
	dir := customBgState.dir
	if dir == "" {
		customBgState.mu.Unlock()
		return nil
	}
	if customBgState.file == file {
		bmp := customBgState.bitmap
		if bmp != nil || customBgState.loading || customBgState.failed {
			customBgState.mu.Unlock()
			return bmp
		}
	} else {
		customBgState.file = file
		customBgState.bitmap = nil
		customBgState.failed = false
	}
	customBgState.loading = true
	customBgState.mu.Unlock()

	go func(rootDir, name string) {
		var bmp *ui.Bitmap
		data, err := readBoundedFile(filepath.Join(rootDir, name), customBackgroundMaxBytes)
		if err == nil {
			if cfg, _, cfgErr := image.DecodeConfig(bytes.NewReader(data)); cfgErr == nil && cfg.Width > 0 && cfg.Height > 0 && uint64(cfg.Width)*uint64(cfg.Height) <= customBackgroundMaxPixels {
				bmp, _ = ui.DecodeBitmapScaled(data, customBackgroundMaxEdge)
			}
		}
		customBgState.mu.Lock()
		if customBgState.dir == rootDir && customBgState.file == name {
			customBgState.bitmap = bmp
			customBgState.loading = false
			customBgState.failed = bmp == nil
		}
		customBgState.mu.Unlock()
		if bmp != nil {
			picturesChanged()
		}
	}(dir, file)
	return nil
}

var customBgOpMu sync.Mutex

// ImportCustomBackground validates srcPath, copies it into profileDir/backgrounds,
// warms the decoded bitmap cache, and returns the managed filename.
func ImportCustomBackground(ctx context.Context, profileDir, srcPath string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if strings.TrimSpace(profileDir) == "" {
		return "", errors.New("profile directory is required")
	}
	ext := strings.ToLower(filepath.Ext(srcPath))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp":
	default:
		return "", errors.New("unsupported background image format")
	}
	data, err := readBoundedFile(srcPath, customBackgroundMaxBytes)
	if err != nil {
		return "", err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || uint64(cfg.Width)*uint64(cfg.Height) > customBackgroundMaxPixels {
		return "", errors.New("invalid background image")
	}
	bmp, err := ui.DecodeBitmapScaled(data, customBackgroundMaxEdge)
	if err != nil || bmp == nil {
		return "", errors.New("could not decode background image")
	}
	customBgOpMu.Lock()
	defer customBgOpMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dir := filepath.Join(profileDir, "backgrounds")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	name := "custom-" + hex.EncodeToString(sum[:6]) + ext
	tmp, err := os.CreateTemp(dir, ".bg-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := errors.Join(tmp.Sync(), tmp.Close()); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, filepath.Join(dir, name)); err != nil {
		return "", err
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			if entry.Name() != name && strings.HasPrefix(entry.Name(), "custom-") {
				_ = os.Remove(filepath.Join(dir, entry.Name()))
			}
		}
	}
	customBgState.mu.Lock()
	customBgState.dir = dir
	customBgState.file = name
	customBgState.bitmap = bmp
	customBgState.loading = false
	customBgState.failed = false
	customBgState.mu.Unlock()
	picturesChanged()
	return name, nil
}

// ClearCustomBackground clears the cached background bitmap and removes managed
// custom background files from profileDir/backgrounds.
func ClearCustomBackground(profileDir string) {
	customBgOpMu.Lock()
	defer customBgOpMu.Unlock()
	dir := ""
	if strings.TrimSpace(profileDir) != "" {
		dir = filepath.Join(profileDir, "backgrounds")
	}
	customBgState.mu.Lock()
	if dir == "" || customBgState.dir == dir {
		customBgState.file = ""
		customBgState.bitmap = nil
		customBgState.loading = false
		customBgState.failed = false
	}
	customBgState.mu.Unlock()
	if dir != "" {
		if entries, err := os.ReadDir(dir); err == nil {
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), "custom-") {
					_ = os.Remove(filepath.Join(dir, entry.Name()))
				}
			}
		}
	}
	picturesChanged()
}

func readBoundedFile(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return nil, errors.New("background image exceeds size limit")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("background image exceeds size limit")
	}
	return data, nil
}
