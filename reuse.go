package jtree

import (
	"strings"
	"unsafe"
)

// Parser reuses storage across JSON and XML documents. Its zero value is ready to use.
// A returned tree and all its nodes are valid only until the next parsing
// call, even if that call fails. Clone nodes before keeping them.
// Do not copy a Parser after first use or use it concurrently.
type Parser struct {
	input      []byte // reused backing storage for ParseBytes
	values     blocks[Value]
	fields     blocks[field]
	headers    blocks[fields]
	arrays     []any // boxed []*Value slices, in opening bracket order
	usedArrays int
	layouts    [16]*objectLayout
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
	p.input = append(p.input[:0], data...)
	return p.parse(readOnlyString(p.input), true)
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
	for _, boxed := range p.arrays[:p.usedArrays] {
		if boxed != nil {
			s := boxed.([]*Value)
			for i := range s {
				s[i] = nil
			}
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

func (p *Parser) startArray() (int, []*Value) {
	i := p.usedArrays
	p.usedArrays++
	if i == len(p.arrays) {
		p.arrays = append(p.arrays, nil)
	}
	if cached := p.arrays[i]; cached != nil {
		return i, cached.([]*Value)[:0]
	}
	return i, nil
}

func (p *Parser) finishArray(i int, items []*Value) any {
	// Reuse the boxed slice header when both length and storage match.
	if cached := p.arrays[i]; cached != nil {
		old := cached.([]*Value)
		if len(old) == len(items) {
			return cached // appending exactly len(old) items cannot reallocate
		}
	}
	p.arrays[i] = items[:len(items):len(items)]
	return p.arrays[i]
}
