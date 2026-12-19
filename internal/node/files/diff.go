package files

import (
	"bytes"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	fdiff "github.com/go-git/go-git/v5/plumbing/format/diff"
	udiff "github.com/go-git/go-git/v5/utils/diff"
	"github.com/sergi/go-diff/diffmatchpatch"
)

type diffFile struct {
	path string
	hash plumbing.Hash
}

func (f diffFile) Path() string            { return f.path }
func (f diffFile) Hash() plumbing.Hash     { return f.hash }
func (f diffFile) Mode() filemode.FileMode { return filemode.Regular }

type diffChunk struct {
	text string
	kind fdiff.Operation
}

func (c diffChunk) Content() string       { return c.text }
func (c diffChunk) Type() fdiff.Operation { return c.kind }

type textPatch struct {
	from, to fdiff.File
	chunks   []fdiff.Chunk
}

func (p textPatch) IsBinary() bool                  { return false }
func (p textPatch) Files() (fdiff.File, fdiff.File) { return p.from, p.to }
func (p textPatch) Chunks() []fdiff.Chunk           { return p.chunks }

type diffPatch struct{ file textPatch }

func (p diffPatch) FilePatches() []fdiff.FilePatch { return []fdiff.FilePatch{p.file} }
func (p diffPatch) Message() string                { return "" }

func TextDiff(path, before, after string) (string, uint64, uint64) {
	p := textPatch{from: diffFile{path, plumbing.ComputeHash(plumbing.BlobObject, []byte(before))}, to: diffFile{path, plumbing.ComputeHash(plumbing.BlobObject, []byte(after))}}
	added, removed := diffLines(before, after, &p)
	var out bytes.Buffer
	_ = fdiff.NewUnifiedEncoder(&out, 3).Encode(diffPatch{p})
	return out.String(), added, removed
}

// TextDiffStats counts the same edits as TextDiff without hashing blobs or
// constructing a unified patch for a summary that never displays it.
func TextDiffStats(before, after string) (uint64, uint64) {
	switch {
	case before == after:
		return 0, 0
	case before == "":
		return diffLineCount(after), 0
	case after == "":
		return 0, diffLineCount(before)
	}
	return diffLines(before, after, nil)
}

func diffLineCount(text string) uint64 {
	n := uint64(strings.Count(text, "\n"))
	if text != "" && !strings.HasSuffix(text, "\n") {
		n++
	}
	return n
}

func diffLines(before, after string, p *textPatch) (uint64, uint64) {
	var added, removed uint64
	for _, d := range udiff.Do(before, after) {
		kind := fdiff.Equal
		switch d.Type {
		case diffmatchpatch.DiffInsert:
			kind = fdiff.Add
			added += diffLineCount(d.Text)
		case diffmatchpatch.DiffDelete:
			kind = fdiff.Delete
			removed += diffLineCount(d.Text)
		}
		if p != nil {
			p.chunks = append(p.chunks, diffChunk{d.Text, kind})
		}
	}
	return added, removed
}
