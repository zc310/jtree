package jtree

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unsafe"
)

// Parser reuses storage across JSON and XML documents. Its zero value is ready to use.
// A returned tree and all its nodes are valid only until Reset, Release or
// the next parsing call, even if that call fails. Clone nodes before keeping them.
// Do not copy a Parser after first use or use it concurrently.
type Parser struct {
	input      bytes.Buffer // shared by byte, reader and stream parsing
	values     blocks[Value]
	fields     blocks[field]
	headers    blocks[fields]
	arrays     []arrayCache // in opening bracket order
	usedArrays int
	maxDepth   int
	layouts    [16]*objectLayout
}

// ErrDepthLimit indicates that the JSON parser encountered a container
// deeper than the permitted nesting depth.
var ErrDepthLimit = errors.New("exceeded max nesting depth")

// SetMaxDepth limits nesting for subsequent JSON parsing calls, including
// stream elements. Each array or object counts as one level, including the
// outer array in DecodeArray. Zero restores the default of 10000.
// Invalid limits leave the previous setting unchanged. XML is unaffected.
func (p *Parser) SetMaxDepth(limit int) error {
	if limit < 0 || limit > jsonMaxNestingDepth {
		return fmt.Errorf("jtree: JSON depth limit must be between 0 and %d", jsonMaxNestingDepth)
	}
	p.maxDepth = limit
	return nil
}

// Reset invalidates the last tree and clears its node references while
// retaining allocated storage, learned object layouts and the depth limit.
// Parsing already resets the tree; use Reset before leaving a parser idle.
// It does not erase the bytes in the input buffer.
func (p *Parser) Reset() {
	p.reset()
	p.input.Reset()
}

// Release invalidates the last tree and drops all cached storage, returning
// p to its ready-to-use zero value, including the default depth limit.
// It does not force garbage collection.
func (p *Parser) Release() {
	*p = Parser{}
}

// Keep up to two bounded layouts per nesting level. A token includes the
// quotes and colon, so an exact match also validates the key and separator.
type objectLayout struct {
	alternate *objectLayout
	keys      [8]string
	slots     [8]int
	n         int
}

func (l *objectLayout) learn(keys []string, sorted fields) {
	if len(keys) != len(sorted) {
		return
	}
	var slots [8]int
	for i, token := range keys {
		if len(token) < 3 || len(token) > 66 || token[len(token)-2] != '"' {
			return
		}
		key := token[1 : len(token)-2]
		j := 0
		for j < len(sorted) && sorted[j].key != key {
			j++
		}
		if j == len(sorted) || strings.IndexByte(key, '\\') >= 0 {
			return
		}
		slots[i] = j
	}
	for i, token := range keys {
		if l.keys[i] != token {
			l.keys[i] = strings.Clone(token)
		}
	}
	l.slots, l.n = slots, len(keys)
}

// Parse parses exactly one JSON value from text.
func (p *Parser) Parse(text string) (*Value, error) {
	return p.parse(text, false)
}

// ParseBytes parses one JSON value. The caller may immediately reuse data.
func (p *Parser) ParseBytes(data []byte) (*Value, error) {
	return p.parse(p.copyInput(data), true)
}

func (p *Parser) copyInput(data []byte) string {
	p.input.Reset()
	p.input.Write(data)
	return readOnlyString(p.input.Bytes())
}

func (p *Parser) copyPair(a, b []byte) (string, string) {
	p.Reset()
	p.input.Write(a)
	p.input.Write(b)
	// Either write may grow the buffer. Borrow only after both writes.
	text := readOnlyString(p.input.Bytes())
	return text[:len(a)], text[len(a):]
}

// Separate cursors share storage without resetting the first tree while
// reading the second. A nil parser uses independent, immutable strings.
func parsePair(p *Parser, a, b, first, second string) (*Value, *Value, error) {
	left, err := (&jsonParser{data: a, reuse: p, borrowed: p != nil}).parse()
	if err != nil {
		return nil, nil, fmt.Errorf("jtree: %s: %w", first, err)
	}
	right, err := (&jsonParser{data: b, reuse: p, borrowed: p != nil}).parse()
	if err != nil {
		return nil, nil, fmt.Errorf("jtree: %s: %w", second, err)
	}
	return left, right, nil
}

// readOnlyString borrows data using the shared pointer and length prefix
// of slice and string headers. The string must not outlive the immutable
// use of data. In particular, never pass it across a user callback.
func readOnlyString(data []byte) string {
	return *(*string)(unsafe.Pointer(&data))
}

func (p *Parser) parse(text string, borrowed bool) (*Value, error) {
	p.reset()
	return (&jsonParser{data: text, borrowed: borrowed, reuse: p}).parse()
}

func (p *Parser) reset() {
	p.values.reset()
	p.fields.reset()
	p.headers.reset()
	for _, a := range p.arrays[:p.usedArrays] {
		for i := range a.items {
			a.items[i] = nil
		}
	}
	p.usedArrays = 0
}

// Separate blocks keep published node and field pointers stable as we grow.
type blocks[T any] struct {
	list [][]T
	used int
}

func (b *blocks[T]) reset() {
	var zero T
	for _, block := range b.list[:b.used] {
		for i := range block {
			block[i] = zero
		}
	}
	b.used = 0
}

func (b *blocks[T]) next(size int) []T {
	i := b.used
	if i == len(b.list) {
		b.list = append(b.list, make([]T, size))
	} else if len(b.list[i]) < size {
		b.list[i] = make([]T, size)
	}
	b.used++
	return b.list[i]
}

type arrayCache struct {
	items []*Value // full capacity stays private to the parser
	boxed any      // published slice, capped at its length
}

func (p *Parser) startArray() (int, []*Value) {
	i := p.usedArrays
	p.usedArrays++
	if i == len(p.arrays) {
		p.arrays = append(p.arrays, arrayCache{})
	}
	a := &p.arrays[i]
	// If parsing fails before finishArray, reset must clear every slot
	// that might have been written, even beyond the previous length.
	a.items = a.items[:cap(a.items)]
	return i, a.items[:0]
}

func (p *Parser) finishArray(i int, items []*Value) any {
	// Reuse the boxed slice header when both length and storage match.
	a := &p.arrays[i]
	a.items = items
	if a.boxed == nil || len(a.boxed.([]*Value)) != len(items) {
		a.boxed = items[:len(items):len(items)]
	}
	return a.boxed
}
