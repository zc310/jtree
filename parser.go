package jtree

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	jsonMaxNestingDepth = 10000
	valueBlockSize      = 256
)

type jsonParser struct {
	learned    uint32 // at most one update per layout per document
	reuse      *Parser
	data       string
	borrowed   bool // data is Parser's reusable input buffer
	pos        int
	free       []Value
	freeFields fields
	headers    []fields
}

func parseJSON(data string) (*Value, error) {
	return (&jsonParser{data: data}).parse()
}

func (p *jsonParser) parse() (*Value, error) {
	return p.parseAtDepth(0)
}

func (p *jsonParser) parseAtDepth(depth int) (*Value, error) {
	value, err := p.parseValue(depth)
	if err == nil {
		p.skipSpace()
		if p.pos != len(p.data) {
			err = p.errorf("unexpected data after top-level value")
		}
	}
	if err != nil {
		if p.reuse != nil {
			p.reuse.Reset()
		}
		return nil, err
	}
	// Bound speculative allocation for whitespace-heavy or later edited trees.
	if value.kind == KindObject || value.kind == KindArray {
		value.sizeHint = uint32(minInt(len(p.data), 1<<20))
	}
	return value, nil
}

func (p *jsonParser) errorf(format string, args ...any) error {
	return fmt.Errorf("jtree: decode JSON at byte %d: %s", p.pos, fmt.Sprintf(format, args...))
}

func (p *jsonParser) newValue() *Value {
	if len(p.free) == 0 {
		p.growValues()
	}
	value := &p.free[0]
	p.free = p.free[1:]
	value.borrowed = p.borrowed
	return value
}

func (p *jsonParser) growValues() {
	n := minInt(valueBlockSize, 1+len(p.data)/12)
	if n < 4 && p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ',', ']', '}':
			n = 4
		}
	}
	if p.reuse != nil {
		p.free = p.reuse.values.next(n)
	} else {
		p.free = make([]Value, n)
	}
}

func (p *jsonParser) skipSpace() {
	if p.pos < len(p.data) && p.data[p.pos] <= ' ' {
		p.skipWhitespace()
	}
}

func (p *jsonParser) skipWhitespace() {
	for p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *jsonParser) consume(literal string) bool {
	if len(p.data)-p.pos < len(literal) {
		return false
	}
	if p.data[p.pos:p.pos+len(literal)] != literal {
		return false
	}
	p.pos += len(literal)
	return true
}

func (p *jsonParser) parseValue(depth int) (*Value, error) {
retry:
	if p.pos >= len(p.data) {
		return nil, p.errorf("unexpected end of JSON input")
	}
	switch c := p.data[p.pos]; {
	case c == '{':
		return p.parseObject(depth)
	case c == '[':
		return p.parseArray(depth)
	case c == '"':
		text, err := p.parseString()
		if err != nil {
			return nil, err
		}
		value := p.newValue()
		value.kind = KindString
		value.text = text
		return value, nil
	case c == 't':
		if !p.consume("true") {
			return nil, p.errorf("invalid literal")
		}
		value := p.newValue()
		value.kind = KindBool
		value.boolean = true
		return value, nil
	case c == 'f':
		if !p.consume("false") {
			return nil, p.errorf("invalid literal")
		}
		value := p.newValue()
		value.kind = KindBool
		return value, nil
	case c == 'n':
		if !p.consume("null") {
			return nil, p.errorf("invalid literal")
		}
		return p.newValue(), nil
	case c == '-' || c >= '0' && c <= '9':
		return p.parseNumber()
	default:
		if c == ' ' || c == '\n' || c == '\r' || c == '\t' {
			p.skipWhitespace()
			goto retry
		}
		return nil, p.errorf("invalid character %q", c)
	}
}

func (p *jsonParser) depthExceeded(depth int) bool {
	return depth >= jsonMaxNestingDepth ||
		(p.reuse != nil && p.reuse.maxDepth != 0 && depth >= p.reuse.maxDepth)
}

func (p *jsonParser) parseObject(depth int) (*Value, error) {
	if p.depthExceeded(depth) {
		return nil, fmt.Errorf("jtree: decode JSON at byte %d: %w", p.pos, ErrDepthLimit)
	}
	p.pos++ // opening brace
	p.skipSpace()
	if p.pos < len(p.data) && p.data[p.pos] == '}' {
		p.pos++
		value := p.newValue()
		value.kind = KindObject
		value.data = new(fields)
		return value, nil
	}
	var layout *objectLayout
	if p.reuse != nil && depth < len(p.reuse.layouts) {
		layout = p.reuse.layouts[depth]
		if layout == nil {
			layout = new(objectLayout)
			p.reuse.layouts[depth] = layout
		}
	}
	if layout == nil || layout.n == 0 {
		return p.parseMembers(depth, layout, nil, 0)
	}
	// Reserve before descending so children cannot overwrite our fields.
	slots := p.reserveFields(layout.n)
	for count := 0; count < layout.n; count++ {
		token := layout.keys[count]
		if !p.consume(token) {
			if count != 0 {
				return p.parseMembers(depth, layout, slots, count)
			}
			if layout.alternate == nil {
				layout.alternate = new(objectLayout)
			}
			layout = layout.alternate
			if layout.n == 0 || !p.consume(layout.keys[0]) {
				return p.parseMembers(depth, layout, nil, 0)
			}
			token = layout.keys[0]
			if layout.n > len(slots) {
				slots = p.reserveFields(layout.n)
			} else {
				slots = slots[:layout.n:layout.n]
			}
		}
		child, err := p.parseValue(depth + 1)
		if err != nil {
			return nil, err
		}
		slots[layout.slots[count]] = field{token[1 : len(token)-2], child}
		p.skipSpace()
		if p.pos >= len(p.data) {
			return nil, p.errorf("unexpected end of JSON input")
		}
		switch p.data[p.pos] {
		case '}':
			p.pos++
			if count+1 < layout.n {
				slots = compactPrefix(slots)
			}
			// All keys came from immutable layout tokens, including prefixes.
			obj := p.smallObject(slots)
			obj.borrowed = false
			return obj, nil
		case ',':
			p.pos++
		default:
			return nil, p.errorf("expected ',' or '}' after object value")
		}
	}
	return p.parseMembers(depth, layout, slots, layout.n)
}

func (p *jsonParser) parseMembers(depth int, layout *objectLayout, prefix fields, count int) (*Value, error) {
	var local [8]field
	small := fields(local[:0])
	var tokens [8]string
	if count > 0 {
		small = append(small, compactPrefix(prefix)...)
		copy(tokens[:count], layout.keys[:count])
	}
	mask := uint32(1) << depth
	if layout != nil && layout != p.reuse.layouts[depth] {
		mask <<= 16
	}
	if p.learned&mask != 0 {
		layout = nil
	}
	var object map[string]*Value
	for {
		p.skipSpace()
		start := p.pos
		if p.pos >= len(p.data) || p.data[p.pos] != '"' {
			return nil, p.errorf("expected object key string")
		}
		key, err := p.parseString()
		if err != nil {
			return nil, err
		}
		p.skipSpace()
		if p.pos >= len(p.data) || p.data[p.pos] != ':' {
			return nil, p.errorf("expected ':' after object key")
		}
		p.pos++
		if layout != nil {
			if count == len(tokens) {
				layout = nil
			} else {
				tokens[count] = p.data[start:p.pos]
				count++
			}
		}
		child, err := p.parseValue(depth + 1)
		if err != nil {
			return nil, err
		}
		if object != nil {
			object[key] = child
		} else if len(small) == len(local) {
			object = small.asMap()
			object[key] = child
		} else {
			i := len(small)
			for i > 0 && key < small[i-1].key {
				i--
			}
			if i > 0 && key == small[i-1].key {
				small[i-1].value = child
			} else {
				small = small[:len(small)+1]
				copy(small[i+1:], small[i:])
				small[i] = field{key, child}
			}
		}
		p.skipSpace()
		if p.pos >= len(p.data) {
			return nil, p.errorf("unexpected end of JSON input")
		}
		switch p.data[p.pos] {
		case ',':
			p.pos++
		case '}':
			p.pos++
			if object != nil {
				value := p.newValue()
				value.kind = KindObject
				value.data = object
				return value, nil
			}
			if layout != nil {
				p.learned |= mask
				layout.learn(tokens[:count], small)
			}
			dest := p.reserveFields(len(small))
			copy(dest, small)
			return p.smallObject(dest), nil
		default:
			return nil, p.errorf("expected ',' or '}' after object value")
		}
	}
}

func compactPrefix(slots fields) fields {
	out := slots[:0]
	for _, entry := range slots {
		if entry.value != nil {
			out = append(out, entry)
		}
	}
	return out
}

func (p *jsonParser) reserveFields(n int) fields {
	if len(p.freeFields) < n {
		size := maxInt(n, minInt(256, len(p.data)/14))
		if p.reuse != nil {
			p.freeFields = p.reuse.fields.next(size)
		} else {
			p.freeFields = make(fields, size)
		}
	}
	dest := p.freeFields[:n:n]
	p.freeFields = p.freeFields[n:]
	return dest
}

func (p *jsonParser) smallObject(small fields) *Value {
	value := p.newValue()
	value.kind = KindObject
	// Batch the slice headers too, avoiding an interface allocation
	// for each object. Published headers remain immutable.
	if len(p.headers) == 0 {
		size := minInt(128, 1+len(p.data)/72)
		if p.reuse != nil {
			p.headers = p.reuse.headers.next(size)
		} else {
			p.headers = make([]fields, size)
		}
	}
	p.headers[0] = small
	value.data = &p.headers[0]
	p.headers = p.headers[1:]
	return value
}

func (p *jsonParser) parseArray(depth int) (*Value, error) {
	if p.depthExceeded(depth) {
		return nil, fmt.Errorf("jtree: decode JSON at byte %d: %w", p.pos, ErrDepthLimit)
	}
	p.pos++ // opening bracket
	p.skipSpace()
	if p.pos < len(p.data) && p.data[p.pos] == ']' {
		p.pos++
		value := p.newValue()
		value.kind = KindArray
		value.data = []*Value{}
		return value, nil
	}
	var array []*Value
	var index int
	if p.reuse != nil {
		index, array = p.reuse.startArray()
	} else {
		array = make([]*Value, 0, 4)
	}
	for {
		child, err := p.parseValue(depth + 1)
		if err != nil {
			return nil, err
		}
		array = append(array, child)
		p.skipSpace()
		if p.pos >= len(p.data) {
			return nil, p.errorf("unexpected end of JSON input")
		}
		switch p.data[p.pos] {
		case ',':
			p.pos++
		case ']':
			p.pos++
			value := p.newValue()
			value.kind = KindArray
			if p.reuse != nil {
				value.data = p.reuse.finishArray(index, array)
			} else {
				value.data = array
			}
			return value, nil
		default:
			return nil, p.errorf("expected ',' or ']' after array element")
		}
	}
}

var plainStringByte = func() [256]bool {
	var plain [256]bool
	for c := 0x20; c < utf8.RuneSelf; c++ {
		plain[c] = c != '"' && c != '\\'
	}
	return plain
}()

func (p *jsonParser) parseString() (string, error) {
	i := p.plainStringEnd()
	if i < len(p.data) && p.data[i] == '"' {
		start := p.pos + 1
		p.pos = i + 1
		return p.data[start:i], nil
	}
	return p.parseComplexString(i)
}

func (p *jsonParser) plainStringEnd() int {
	start := p.pos + 1
	i := start
	for i < len(p.data) && plainStringByte[p.data[i]] {
		i++
	}
	return i
}

var simpleEscape = [256]byte{
	'"': '"', '\\': '\\', '/': '/', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t',
}

// Each verified two-byte escape shrinks by one byte.
func decodeSimpleEscapes(text string, count int) string {
	var out strings.Builder
	out.Grow(len(text) - count)
	for ; count > 0; count-- {
		i := strings.IndexByte(text, '\\')
		out.WriteString(text[:i])
		out.WriteByte(simpleEscape[text[i+1]])
		text = text[i+2:]
	}
	out.WriteString(text)
	return out.String()
}

func (p *jsonParser) parseComplexString(first int) (string, error) {
	start := p.pos
	p.pos++ // opening quote
	contentStart := p.pos
	escapes := 0
	fallback := false
	var high byte
	for i := first; i < len(p.data); i++ {
		c := p.data[i]
		switch {
		case c == '"':
			p.pos = i + 1
			raw := p.data[contentStart:i]
			if high < utf8.RuneSelf || utf8.ValidString(raw) {
				if escapes == 0 {
					return raw, nil
				}
				if !fallback {
					return decodeSimpleEscapes(raw, escapes), nil
				}
				if decoded := decodeEscapes(raw); decoded != nil {
					return readOnlyString(decoded), nil
				}
			}
			// Preserve standard diagnostics and invalid UTF-8 replacement.
			var text string
			if err := json.Unmarshal([]byte(p.data[start:p.pos]), &text); err != nil {
				return "", fmt.Errorf("jtree: decode JSON at byte %d: %w", start, err)
			}
			return text, nil
		case c == '\\':
			if i+1 >= len(p.data) {
				p.pos = i
				return "", p.errorf("unexpected end of JSON input in string escape")
			}
			i++
			escapes++
			if simpleEscape[p.data[i]] == 0 {
				fallback = true
			}
		case c < 0x20:
			p.pos = i
			return "", p.errorf("invalid control character in string")
		default:
			high |= c
		}
	}
	p.pos = len(p.data)
	return "", p.errorf("unexpected end of JSON input in string")
}

func (p *jsonParser) parseNumber() (*Value, error) {
	start := p.pos
	if err := p.scanNumber(); err != nil {
		return nil, err
	}
	value := p.newValue()
	value.kind = KindNumber
	value.text = p.data[start:p.pos]
	return value, nil
}

func (p *jsonParser) scanNumber() error {
	data := p.data
	i := p.pos
	if data[i] == '-' {
		i++
	}
	if i >= len(data) {
		p.pos = i
		return p.errorf("invalid number")
	}
	switch c := data[i]; {
	case c == '0':
		i++
	case c >= '1' && c <= '9':
		i++
		for i < len(data) && isJSONDigit(data[i]) {
			i++
		}
	default:
		p.pos = i
		return p.errorf("invalid number")
	}
	if i < len(data) && data[i] == '.' {
		i++
		if i >= len(data) || !isJSONDigit(data[i]) {
			p.pos = i
			return p.errorf("invalid number")
		}
		for i < len(data) && isJSONDigit(data[i]) {
			i++
		}
	}
	if i < len(data) && (data[i] == 'e' || data[i] == 'E') {
		i++
		if i < len(data) && (data[i] == '+' || data[i] == '-') {
			i++
		}
		if i >= len(data) || !isJSONDigit(data[i]) {
			p.pos = i
			return p.errorf("invalid number")
		}
		for i < len(data) && isJSONDigit(data[i]) {
			i++
		}
	}
	p.pos = i
	return nil
}

func isJSONDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
