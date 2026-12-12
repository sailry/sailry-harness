package logging

import (
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Keep the existing archive names and retention policy. The installation
// serializes Write and Close, and joins its one archive worker before giving
// up the directory lease. Rotation never waits for compression on the UI thread.
const archiveTime = "2006-01-02T15-04-05.000"
const maxLogBytes = maxFileMegabytes << 20

type rotatingFile struct {
	path string
	file *os.File
	size int64
	work chan struct{}
	done chan struct{}
}

func newRotatingFile(path string) *rotatingFile {
	f := &rotatingFile{path: path, work: make(chan struct{}, 1), done: make(chan struct{})}
	go f.maintain()
	return f
}

func (f *rotatingFile) Close() error {
	close(f.work)
	var err error
	if f.file != nil {
		err = f.file.Close()
		f.file = nil
	}
	<-f.done
	return err
}

func (f *rotatingFile) open() error {
	file, err := os.OpenFile(f.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return err
	}
	f.file, f.size = file, info.Size()
	select {
	case f.work <- struct{}{}:
	default:
	}
	return nil
}

func (f *rotatingFile) rotate() error {
	if f.file != nil {
		err := f.file.Close()
		f.file = nil
		if err != nil {
			return err
		}
	}
	// Multiple rotations can occur in the same clock tick.
	for at := time.Now().UTC(); ; at = at.Add(time.Millisecond) {
		name := filepath.Join(filepath.Dir(f.path), "current-"+at.Format(archiveTime)+".log")
		if _, err := os.Lstat(name); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		if _, err := os.Lstat(name + ".gz"); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := os.Rename(f.path, name); err != nil {
			return err
		}
		return f.open()
	}
}

func (f *rotatingFile) Write(p []byte) (int, error) {
	if len(p) > maxLogBytes {
		return 0, fmt.Errorf("diagnostic record exceeds %d bytes", maxLogBytes)
	}
	if f.file == nil {
		if err := f.open(); err != nil {
			return 0, err
		}
	}
	if f.size+int64(len(p)) > maxLogBytes {
		if err := f.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := f.file.Write(p)
	f.size += int64(n)
	return n, err
}

func (f *rotatingFile) maintain() {
	defer close(f.done)
	for range f.work {
		maintainArchives(filepath.Dir(f.path), time.Now().UTC())
	}
}

func maintainArchives(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	// ReadDir sorts these UTC names chronologically. Count an interrupted
	// compression's source and output as one archive.
	count := 0
	last := ""
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		if !entry.Type().IsRegular() {
			continue
		}
		name, compressed := strings.CutSuffix(entry.Name(), ".gz")
		stamp, ok := strings.CutPrefix(name, "current-")
		if !ok || !strings.HasSuffix(stamp, ".log") {
			continue
		}
		at, err := time.Parse(archiveTime, strings.TrimSuffix(stamp, ".log"))
		if err != nil {
			continue
		}
		if last != name {
			count++
			last = name
		}
		path := filepath.Join(dir, entry.Name())
		if count >= retainedFiles || at.Before(now.AddDate(0, 0, -maxAgeDays)) {
			_ = os.Remove(path)
		} else if !compressed {
			compressArchive(path)
		}
	}
}

// Publish only complete gzip streams. Any failure leaves the original intact.
func compressArchive(path string) {
	in, err := os.Open(path)
	if err != nil {
		return
	}
	// This directory has a single owner. Reuse one staging name so that
	// a crash cannot leave an unbounded number of partial archives.
	stage := filepath.Join(filepath.Dir(path), ".current.log.gz.tmp")
	_ = os.Remove(stage)
	tmp, err := os.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		_ = in.Close()
		return
	}
	defer os.Remove(tmp.Name())
	out := gzip.NewWriter(tmp)
	_, copyErr := io.Copy(out, in)
	_ = in.Close()
	gzipErr := out.Close()
	fileErr := tmp.Close()
	if copyErr != nil || gzipErr != nil || fileErr != nil {
		return
	}
	if err := os.Rename(tmp.Name(), path+".gz"); err == nil {
		_ = os.Remove(path)
	}
}
