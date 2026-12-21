package jtree

import (
	"encoding/json"
	"unicode/utf8"
)

// chargeCopy subtracts the compact JSON size from the remaining budget.
// Patch input trees are acyclic. Stop as soon as the limit is exceeded;
// key ordering does not affect size, so maps need no sorted key list.
func chargeCopy(v *Value, remaining int) int {
	if remaining <= 0 {
		return -1
	}
	if v == nil || v.kind == KindNull {
		return remaining - 4
	}
	switch v.kind {
	case KindBool:
		if v.boolean {
			return remaining - 4
		}
		return remaining - 5
	case KindNumber:
		return remaining - len(v.text)
	case KindString:
		return chargeString(v.text, remaining)
	}

	remaining -= 2 // brackets or braces
	switch data := v.data.(type) {
	case []*Value:
		if len(data) > 1 {
			remaining -= len(data) - 1
		}
		for _, child := range data {
			remaining = chargeCopy(child, remaining)
			if remaining < 0 {
				return -1
			}
		}
	case *fields:
		if len(*data) > 1 {
			remaining -= len(*data) - 1
		}
		for _, entry := range *data {
			remaining = chargeMember(entry.key, entry.value, remaining)
			if remaining < 0 {
				return -1
			}
		}
	case map[string]*Value:
		if len(data) > 1 {
			remaining -= len(data) - 1
		}
		for key, child := range data {
			remaining = chargeMember(key, child, remaining)
			if remaining < 0 {
				return -1
			}
		}
	}
	return remaining
}

func chargeMember(key string, child *Value, remaining int) int {
	remaining = chargeString(key, remaining)
	if remaining <= 0 {
		return -1
	}
	return chargeCopy(child, remaining-1) // colon
}

// Go versions differ in whether these characters use short escapes or
// Unicode escapes. Measure only a single byte, never the source string.
func escapeOverhead(c byte) int {
	encoded, _ := json.Marshal(string([]byte{c}))
	return len(encoded) - 3 // exclude the quotes and the original byte
}

var (
	backspaceExtra = escapeOverhead('\b')
	formFeedExtra  = escapeOverhead('\f')
	invalidExtra   = escapeOverhead(0xff)
)

// Match appendJSONString, including encoding/json's HTML escaping.
func chargeString(text string, remaining int) int {
	if remaining < 2 || len(text) > remaining-2 {
		return -1
	}
	remaining -= len(text) + 2
	for i := 0; i < len(text); i++ {
		c := text[i]
		if safeASCII[c] {
			continue
		}
		switch c {
		case '"', '\\', '\n', '\r', '\t':
			remaining--
		case '\b':
			remaining -= backspaceExtra
		case '\f':
			remaining -= formFeedExtra
		default:
			if c < utf8.RuneSelf {
				remaining -= 5 // one byte becomes \u00xx
			} else {
				r, width := utf8.DecodeRuneInString(text[i:])
				if width == 1 {
					remaining -= invalidExtra
				} else if r == '\u2028' || r == '\u2029' {
					remaining -= 6 - width
				}
				i += width - 1
			}
		}
		if remaining < 0 {
			return -1
		}
	}
	return remaining
}
