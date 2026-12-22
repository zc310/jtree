package jtree

import (
	"encoding/json"
	"sort"
	"unicode/utf8"
)

// appendJSONValue writes the tree directly to avoid first copying it to a
// second tree of interface{} values.
func appendJSONValue(dst []byte, value *Value, active map[*Value]bool, depth int) ([]byte, error) {
	if value == nil || value.kind == KindNull {
		return append(dst, "null"...), nil
	}
	switch value.kind {
	case KindBool:
		if value.boolean {
			return append(dst, "true"...), nil
		}
		return append(dst, "false"...), nil
	case KindNumber:
		return append(dst, value.text...), nil
	case KindString:
		return appendJSONString(dst, value.text), nil
	case KindArray, KindObject:
		// A cycle will eventually cross this threshold. Keep shallow
		// encodings free of map operations, as in encoding/json.
		if depth >= 32 {
			if active == nil {
				active = make(map[*Value]bool)
			}
			if active[value] {
				return nil, ErrCycle
			}
			active[value] = true
			defer delete(active, value)
		}
	}

	if value.kind == KindArray {
		dst = append(dst, '[')
		for i, child := range value.data.([]*Value) {
			if i != 0 {
				dst = append(dst, ',')
			}
			var err error
			dst, err = appendJSONValue(dst, child, active, depth+1)
			if err != nil {
				return nil, err
			}
		}
		return append(dst, ']'), nil
	}

	dst = append(dst, '{')
	if f, ok := value.data.(*fields); ok {
		for i, entry := range *f {
			if i != 0 {
				dst = append(dst, ',')
			}
			dst = appendJSONString(dst, entry.key)
			dst = append(dst, ':')
			var err error
			dst, err = appendJSONValue(dst, entry.value, active, depth+1)
			if err != nil {
				return nil, err
			}
		}
		return append(dst, '}'), nil
	}
	return appendMapFields(dst, value.data.(map[string]*Value), active, depth)
}

// Keep the temporary key array out of the recursive array and compact-object path.
func appendMapFields(dst []byte, obj map[string]*Value, active map[*Value]bool, depth int) ([]byte, error) {
	var small [8]string
	keys := small[:0]
	if len(obj) > len(small) {
		keys = make([]string, 0, len(obj))
	}
	for key := range obj {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for i, key := range keys {
		if i != 0 {
			dst = append(dst, ',')
		}
		dst = appendJSONString(dst, key)
		dst = append(dst, ':')
		var err error
		dst, err = appendJSONValue(dst, obj[key], active, depth+1)
		if err != nil {
			return nil, err
		}
	}
	return append(dst, '}'), nil
}

var safeASCII = func() [256]bool {
	var safe [256]bool
	for c := 0x20; c < utf8.RuneSelf; c++ {
		safe[c] = c != '"' && c != '\\' && c != '<' && c != '>' && c != '&'
	}
	return safe
}()

// Match the active encoding/json version, including short control escapes
// and its representation of invalid UTF-8. Share these bytes with chargeString.
func encodedByte(c byte) string {
	b, _ := json.Marshal(string([]byte{c}))
	return string(b[1 : len(b)-1])
}

var invalidUTF8Escape = encodedByte(0xff)

var asciiEscape = func() [utf8.RuneSelf]string {
	var table [utf8.RuneSelf]string
	for i := range table {
		if !safeASCII[i] {
			table[i] = encodedByte(byte(i))
		}
	}
	return table
}()

func appendJSONString(dst []byte, text string) []byte {
	i := 0
	for ; i <= len(text)-4; i += 4 {
		if !safeASCII[text[i]] || !safeASCII[text[i+1]] || !safeASCII[text[i+2]] || !safeASCII[text[i+3]] {
			break
		}
	}
	for ; i < len(text); i++ {
		c := text[i]
		if !safeASCII[c] {
			if c >= utf8.RuneSelf {
				r, width := utf8.DecodeRuneInString(text[i:])
				if width > 1 && r != '\u2028' && r != '\u2029' {
					i += width - 1
					continue
				}
			}
			return appendEscapedString(dst, text, i)
		}
	}
	dst = append(dst, '"')
	dst = append(dst, text...)
	return append(dst, '"')
}

func appendEscapedString(dst []byte, text string, first int) []byte {
	dst = append(dst, '"')
	start := 0
	for i := first; i < len(text); i++ {
		c := text[i]
		if safeASCII[c] {
			continue
		}
		var escape string
		width := 1
		if c < utf8.RuneSelf {
			escape = asciiEscape[c]
		} else {
			var r rune
			r, width = utf8.DecodeRuneInString(text[i:])
			switch {
			case width == 1:
				escape = invalidUTF8Escape
			case r == '\u2028':
				escape = `\u2028`
			case r == '\u2029':
				escape = `\u2029`
			default:
				i += width - 1
				continue
			}
		}
		dst = append(dst, text[start:i]...)
		dst = append(dst, escape...)
		i += width - 1
		start = i + 1
	}
	dst = append(dst, text[start:]...)
	return append(dst, '"')
}
