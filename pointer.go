package jtree

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Pointer is an immutable RFC 6901 JSON Pointer in plain string form.
// Its zero value selects the root. A Pointer may be shared by goroutines.
type Pointer struct {
	tokens []string
}

// CompilePointer parses a JSON Pointer for repeated lookups. URI fragments
// beginning with '#' are not accepted. Array indexes are checked at lookup
// time because a token may also be a literal object key.
func CompilePointer(text string) (Pointer, error) {
	var tokens []string
	if len(text) > 0 && text[0] == '/' {
		tokens = make([]string, 0, strings.Count(text, "/"))
	}
	tokens, err := parsePointer(text, tokens)
	if err != nil {
		return Pointer{}, err
	}
	return Pointer{tokens: tokens}, nil
}

// MustCompilePointer is like [CompilePointer] but panics on invalid syntax.
func MustCompilePointer(text string) Pointer {
	p, err := CompilePointer(text)
	if err != nil {
		panic(err)
	}
	return p
}

func parsePointer(text string, tokens []string) ([]string, error) {
	if text == "" {
		return tokens, nil
	}
	if text[0] != '/' || !utf8.ValidString(text) {
		return nil, fmt.Errorf("%w: expected a UTF-8 JSON pointer starting with /", ErrInvalidPath)
	}
	text = text[1:]
	for {
		token, rest, more := strings.Cut(text, "/")
		if i := strings.IndexByte(token, '~'); i >= 0 {
			// Decode once: ~01 is the literal key "~1", not "/".
			var b strings.Builder
			b.Grow(len(token))
			b.WriteString(token[:i])
			for ; i < len(token); i++ {
				if token[i] != '~' {
					b.WriteByte(token[i])
					continue
				}
				i++
				if i == len(token) || (token[i] != '0' && token[i] != '1') {
					return nil, fmt.Errorf("%w: invalid escape in pointer token %d", ErrInvalidPath, len(tokens)+1)
				}
				if token[i] == '0' {
					b.WriteByte('~')
				} else {
					b.WriteByte('/')
				}
			}
			token = b.String()
		}
		tokens = append(tokens, token)
		if !more {
			return tokens, nil
		}
		text = rest
	}
}

// GetPointer looks up a plain RFC 6901 pointer. Missing members, out-of-range
// indexes and the array token "-" return (nil, false, nil). Invalid syntax
// wraps [ErrInvalidPath]; descending into a scalar wraps [ErrTypeMismatch].
func (v *Value) GetPointer(text string) (*Value, bool, error) {
	if v == nil {
		return nil, false, ErrNilValue
	}
	var inline [8]string
	tokens, err := parsePointer(text, inline[:0])
	if err != nil {
		return nil, false, err
	}
	return Pointer{tokens: tokens}.Get(v)
}

// Get resolves p against v using [Value.GetPointer] rules.
func (p Pointer) Get(v *Value) (*Value, bool, error) {
	if v == nil {
		return nil, false, ErrNilValue
	}
	for i, token := range p.tokens {
		switch v.kind {
		case KindObject:
			child, ok := v.lookup(token)
			if !ok {
				return nil, false, nil
			}
			v = child
		case KindArray:
			if token == "-" {
				return nil, false, nil
			}
			index, err := pointerIndex(token)
			if err != nil {
				return nil, false, fmt.Errorf("jtree: pointer token %d: %w", i+1, err)
			}
			items := v.data.([]*Value)
			if index < 0 || index >= len(items) {
				return nil, false, nil
			}
			v = items[index]
		default:
			return nil, false, fmt.Errorf("%w at pointer token %d: got %s", ErrTypeMismatch, i+1, v.kind)
		}
	}
	return v, true, nil
}

func pointerIndex(token string) (int, error) {
	if token == "" || len(token) > 1 && token[0] == '0' {
		return 0, fmt.Errorf("%w: invalid array index %q", ErrInvalidPath, token)
	}
	for i := 0; i < len(token); i++ {
		if !isJSONDigit(token[i]) {
			return 0, fmt.Errorf("%w: invalid array index %q", ErrInvalidPath, token)
		}
	}
	n, err := strconv.Atoi(token)
	if err != nil {
		// A well-formed index too large for int cannot select an element.
		return -1, nil
	}
	return n, nil
}

// JSONPointer converts a compiled path into a plain RFC 6901 pointer.
// Negative indexes depend on array length and return [ErrInvalidPath].
func (p Path) JSONPointer() (string, error) {
	var buf [128]byte
	out := buf[:0]
	for _, part := range p.parts {
		if part.isIndex {
			if part.index < 0 {
				return "", fmt.Errorf("%w: negative index has no fixed JSON pointer", ErrInvalidPath)
			}
			out = strconv.AppendInt(append(out, '/'), int64(part.index), 10)
			continue
		}
		out = appendPointerKey(out, part.key)
	}
	return string(out), nil
}

func appendPointerKey(dst []byte, key string) []byte {
	dst = append(dst, '/')
	for i := 0; i < len(key); i++ {
		switch key[i] {
		case '~':
			dst = append(dst, '~', '0')
		case '/':
			dst = append(dst, '~', '1')
		default:
			dst = append(dst, key[i])
		}
	}
	return dst
}
