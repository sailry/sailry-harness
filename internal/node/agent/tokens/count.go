package tokens

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"math"
	"regexp"
	"strconv"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/pkoukk/tiktoken-go"
	"github.com/pkoukk/tiktoken-go-loader/assets"
)

// Counting needs only the forward ranks. The general encoder also builds
// a reverse vocabulary and sorted byte copies of all 200k entries.
var ranks = sync.OnceValue(func() map[string]int {
	// Read the embedded vocabulary one line at a time. Splitting the entire
	// file would hold several copies and hundreds of thousands of slices.
	f, err := assets.Assets.Open("o200k_base.tiktoken")
	if err != nil {
		panic(err)
	}
	defer f.Close()
	table := make(map[string]int, 200_000)
	scan := bufio.NewScanner(f)
	var token []byte
	for scan.Scan() {
		key, id, _ := bytes.Cut(scan.Bytes(), []byte(" "))
		rank, err := strconv.Atoi(string(id))
		if err != nil {
			panic(err)
		}
		token, err = base64.StdEncoding.AppendDecode(token[:0], key)
		if err != nil {
			panic(err)
		}
		// Long pieces store the byte length of each merged token in 16 bits.
		if len(token) > math.MaxUint16 || uint64(rank) >= math.MaxUint32 {
			panic("invalid o200k token size or rank")
		}
		table[string(token)] = rank
	}
	if err := scan.Err(); err != nil {
		panic(err)
	}
	return table
})

// o200k_base piece boundaries adapted from tiktoken-go v0.1.8
// (MIT, see LICENSE.tiktoken-go). Use Unicode space as in regexp2.
// The whitespace lookahead is handled below, outside the RE2 expression.
const (
	space       = `\p{Z}\t-\r\x{85}`
	contraction = `(?:'[sStTmMdD]|'[rR][eE]|'[vV][eE]|'[lL][lL])?`
	upper       = `[\p{Lu}\p{Lt}\p{Lm}\p{Lo}\p{M}]`
	lower       = `[\p{Ll}\p{Lm}\p{Lo}\p{M}]`
	prefix      = `[^\r\n\p{L}\p{N}]?`
)

var piecePattern = regexp.MustCompile(`^(?:` +
	prefix + upper + `*` + lower + `+` + contraction + `|` +
	prefix + upper + `+` + lower + `*` + contraction +
	`|\p{N}{1,3}| ?[^` + space + `\p{L}\p{N}]+[\r\n/]*|[` + space + `]*[\r\n]+|[` + space + `]+)`)

var specialPattern = regexp.MustCompile(regexp.QuoteMeta(tiktoken.ENDOFTEXT) + "|" + regexp.QuoteMeta(tiktoken.ENDOFPROMPT))

// Text counts tokens as each piece is read, without materializing the
// matches, decoded runes or token IDs for the entire request.
func Text(value string) uint64 {
	if value == "" {
		return 0
	}
	if !utf8.ValidString(value) {
		value = string([]rune(value))
	}
	table := ranks()
	var total uint64
	for len(value) > 0 {
		rest := ""
		if special := specialPattern.FindStringIndex(value); special != nil {
			total++
			value, rest = value[:special[0]], value[special[1]:]
		}
		for len(value) > 0 {
			part := piecePattern.FindString(value)
			if part == "" {
				// The pattern covers every Unicode category. Always make progress
				// even if a future change leaves a rune unmatched.
				_, n := utf8.DecodeRuneInString(value)
				part = value[:n]
			}
			// Before a non-space, leave one trailing space to join the next
			// piece. A line break has its own higher-priority match.
			if len(part) > 1 && len(part) < len(value) {
				last, n := utf8.DecodeLastRuneInString(part)
				if last != '\n' && last != '\r' && unicode.IsSpace(last) && n < len(part) {
					part = part[:len(part)-n]
				}
			}
			total += uint64(pieceCount(part, table))
			value = value[len(part):]
		}
		value = rest
	}
	return total
}

// Each merge removes one boundary. Only the two adjacent pairs need
// new ranks. Equal ranks merge from left to right.
func pieceCount(piece string, table map[string]int) int {
	if _, ok := table[piece]; ok {
		return 1
	}
	// Linear scans are cheaper for short pieces. Long unbroken runs
	// would copy and scan almost the entire slice on every merge.
	if len(piece) >= 256 && uint64(len(piece)) <= math.MaxUint32 {
		return longPieceCount(piece, table)
	}
	type boundary struct{ start, rank int }
	var small [64]boundary
	parts := small[:]
	if len(piece) >= len(small) {
		parts = make([]boundary, len(piece)+1)
	}
	parts = parts[:len(piece)+1]
	for i := range parts {
		parts[i].start = i
	}
	update := func(i int) {
		rank, ok := table[piece[parts[i].start:parts[i+2].start]]
		if !ok {
			rank = math.MaxInt
		}
		parts[i].rank = rank
	}
	for i := 0; i+2 < len(parts); i++ {
		update(i)
	}
	for {
		lowest, idx := math.MaxInt, -1
		for i := 0; i+2 < len(parts); i++ {
			if parts[i].rank < lowest {
				lowest, idx = parts[i].rank, i
			}
		}
		if idx < 0 {
			return len(parts) - 1
		}
		copy(parts[idx+1:], parts[idx+2:])
		parts = parts[:len(parts)-1]
		if idx > 0 {
			update(idx - 1)
		}
		if idx+2 < len(parts) {
			update(idx)
		}
	}
}

// A boundary's index is its original byte offset. The lengths of the
// tokens on its left and right link it to the next live boundaries.
// Each slot also holds one internal node of a tournament tree over
// those offsets, keeping storage at 12 bytes per input byte.
type mergeTree []struct {
	left, right uint16
	rank, best  uint32
}

// Leaves start at len(tree). Index zero is never a merge candidate.
func (tree mergeTree) winner(i int) uint32 {
	if i >= len(tree) {
		return uint32(i - len(tree))
	}
	return tree[i].best
}

func (tree mergeTree) replay(i int) {
	a, b := tree.winner(i*2), tree.winner(i*2+1)
	ra, rb := tree[a].rank, tree[b].rank
	if rb < ra || rb == ra && b < a {
		a = b
	}
	tree[i].best = a
}

// longPieceCount merges the lowest-ranked adjacent pair in O(log n)
// time, rechecking only its two neighbors and their paths to the root.
func longPieceCount(piece string, table map[string]int) int {
	n := len(piece)
	tree := make(mergeTree, n)
	tree[0].rank = math.MaxUint32
	rank := func(i uint32) {
		p := &tree[i]
		r, ok := table[piece[i-uint32(p.left):i+uint32(p.right)]]
		p.rank = math.MaxUint32
		if ok {
			p.rank = uint32(r)
		}
	}
	for i := uint32(1); i < uint32(n); i++ {
		tree[i].left, tree[i].right = 1, 1
		rank(i)
	}
	for i := n - 1; i > 0; i-- {
		tree.replay(i)
	}
	fix := func(i uint32) {
		for parent := (n + int(i)) / 2; parent > 0; parent /= 2 {
			previous := tree[parent].best
			tree.replay(parent)
			if previous != i && previous == tree[parent].best {
				break // This subtree still contributes the same candidate and rank.
			}
		}
	}
	for count := n; ; count-- {
		i := tree[1].best
		if tree[i].rank == math.MaxUint32 {
			return count
		}
		left, right := i-uint32(tree[i].left), i+uint32(tree[i].right)
		width := tree[i].left + tree[i].right
		tree[i].rank = math.MaxUint32
		fix(i)
		if left != 0 {
			tree[left].right = width
			rank(left)
			fix(left)
		}
		if right != uint32(n) {
			tree[right].left = width
			rank(right)
			fix(right)
		}
	}
}
