package jtree

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

func hexQuad(s string) (rune, bool) {
	if len(s) < 4 {
		return 0, false
	}
	var r rune
	for i := 0; i < 4; i++ {
		c := s[i]
		switch {
		case '0' <= c && c <= '9':
			c -= '0'
		case 'a' <= c|32 && c|32 <= 'f':
			c = (c | 32) - 'a' + 10
		default:
			return 0, false
		}
		r = r<<4 | rune(c)
	}
	return r, true
}

// decodeEscapes takes the contents of a quoted, valid UTF-8 string.
// The caller handles malformed escapes. Unpaired surrogates become U+FFFD.
func decodeEscapes(s string) []byte {
	out := make([]byte, 0, len(s))
	for {
		i := strings.IndexByte(s, '\\')
		if i < 0 {
			return append(out, s...)
		}
		if i+1 == len(s) {
			return nil
		}
		out = append(out, s[:i]...)
		c := s[i+1]
		s = s[i+2:]
		if b := simpleEscape[c]; b != 0 {
			out = append(out, b)
			continue
		}
		if c != 'u' {
			return nil
		}
		r, ok := hexQuad(s)
		if !ok {
			return nil
		}
		s = s[4:]
		if r >= 0xd800 && r <= 0xdbff && strings.HasPrefix(s, `\u`) {
			if low, ok := hexQuad(s[2:]); ok && low >= 0xdc00 && low <= 0xdfff {
				r = utf16.DecodeRune(r, low)
				s = s[6:]
			}
		}
		// AppendRune replaces any remaining surrogate with RuneError.
		out = utf8.AppendRune(out, r)
	}
}
