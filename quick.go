package jtree

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"unicode/utf8"
)

// GetRaw returns the first matching JSON value as a view of data, or nil.
// Each key names a literal object member or a decimal array index. No keys
// selects the root. Assumes valid JSON and stops at the match. Invalid input
// may return malformed tokens; use ParseBytes for validation.
func GetRaw(data []byte, keys ...string) []byte {
	s := quickScanner{data: data}
	if !s.scan(keys, 0) {
		return nil
	}
	return data[s.start:s.pos:s.pos]
}

// Exists reports whether the path exists, including JSON null.
func Exists(data []byte, keys ...string) bool {
	return GetRaw(data, keys...) != nil
}

// GetBytes returns decoded string bytes or the text of a number or boolean.
// The result may alias data. Missing, null and composite values return nil.
func GetBytes(data []byte, keys ...string) []byte {
	b, _ := quickBytes(data, keys)
	return b
}

// The second result reports whether the bytes are independent of data.
func quickBytes(data []byte, keys []string) ([]byte, bool) {
	raw := GetRaw(data, keys...)
	if len(raw) == 0 {
		return nil, false
	}
	switch raw[0] {
	case '"':
		return quickStringBytes(raw)
	case 'n', '[', '{':
		return nil, false
	}
	return raw, false
}

func quickUnquote(raw []byte) []byte {
	b, _ := quickStringBytes(raw)
	return b
}

func quickStringBytes(raw []byte) ([]byte, bool) {
	b := raw[1 : len(raw)-1 : len(raw)-1]
	if utf8.Valid(b) {
		if bytes.IndexByte(b, '\\') < 0 {
			return b, false
		}
		for _, c := range b {
			if c < 0x20 {
				return nil, false
			}
		}
		return decodeEscapes(readOnlyString(b)), true
	}
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return nil, false
	}
	return []byte(text), true
}

// GetString returns an independent string with the same conversions as GetBytes.
func GetString(data []byte, keys ...string) string {
	b, owned := quickBytes(data, keys)
	if owned {
		return readOnlyString(b)
	}
	return string(b)
}

// The returned text may alias data and is consumed before the getter returns.
func quickNumber(data []byte, keys []string) string {
	raw := GetRaw(data, keys...)
	if len(raw) == 0 {
		return ""
	}
	switch raw[0] {
	case 't':
		return "1"
	case 'f':
		return "0"
	case '"':
		return readOnlyString(quickUnquote(raw))
	case 'n', '[', '{':
		return ""
	}
	return readOnlyString(raw)
}

// GetInt reads a decimal integer, numeric string or boolean, returning zero on failure.
func GetInt(data []byte, keys ...string) int {
	n := GetInt64(data, keys...)
	if int64(int(n)) != n {
		return 0
	}
	return int(n)
}

// GetInt64 is like GetInt with a fixed 64-bit range.
func GetInt64(data []byte, keys ...string) int64 {
	s := quickNumber(data, keys)
	if len(s) == 0 {
		return 0
	}
	negative := s[0] == '-'
	if negative || s[0] == '+' {
		s = s[1:]
	}
	// Numeric strings may have arbitrarily many leading zeroes. At most
	// 19 significant decimal digits fit in int64, and 19 cannot wrap uint64.
	for len(s) > 19 && s[0] == '0' {
		s = s[1:]
	}
	if len(s) > 19 {
		return 0
	}
	var n uint64
	for i := 0; i < len(s); i++ {
		d := s[i] - '0'
		if d > 9 {
			return 0
		}
		n = n*10 + uint64(d)
	}
	if negative && n <= 1<<63 {
		return -int64(n)
	}
	if n > math.MaxInt64 {
		return 0
	}
	return int64(n)
}

// GetFloat reads a finite number, numeric string or boolean, returning zero on failure.
func GetFloat(data []byte, keys ...string) float64 {
	s := quickNumber(data, keys)
	if s == "" {
		return 0
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return n
}

// GetBool accepts booleans, strconv.ParseBool strings and nonzero finite numbers.
func GetBool(data []byte, keys ...string) bool {
	b := GetBytes(data, keys...)
	if len(b) == 0 {
		return false
	}
	switch b[0] {
	case 't', 'T', 'f', 'F':
		v, _ := strconv.ParseBool(string(b))
		return v
	}
	n, err := strconv.ParseFloat(string(b), 64)
	return err == nil && n != 0 && !math.IsNaN(n) && !math.IsInf(n, 0)
}

type quickScanner struct {
	data       []byte
	start, pos int
}

func (s *quickScanner) next() byte {
	i := s.pos
	for i < len(s.data) {
		if c := s.data[i]; c > ' ' {
			return c
		}
		i++
		s.pos = i
	}
	return 0
}

func (s *quickScanner) quoted() []byte {
	start := s.pos
	end := quickQuoteEnd(s.data, start+1)
	if end < 0 {
		return nil
	}
	s.pos = end + 1
	return s.data[start:s.pos]
}

// IndexByte can search long strings in blocks. A quote ends the string
// only when preceded by an even number of consecutive backslashes.
func quickQuoteEnd(data []byte, from int) int {
	for {
		n := bytes.IndexByte(data[from:], '"')
		if n < 0 {
			return -1
		}
		i := from + n
		j := i
		for j > 0 && data[j-1] == '\\' {
			j--
		}
		if (i-j)%2 == 0 {
			return i
		}
		from = i + 1
	}
}

// Compare ordinary ASCII keys directly during the first scan.
func (s *quickScanner) matchKey(key string) bool {
	start := s.pos + 1
	i := start
	for i <= len(s.data)-4 && plainStringByte[s.data[i]] && plainStringByte[s.data[i+1]] &&
		plainStringByte[s.data[i+2]] && plainStringByte[s.data[i+3]] {
		i += 4
	}
	for i < len(s.data) && plainStringByte[s.data[i]] {
		i++
	}
	if i < len(s.data) && s.data[i] == '"' {
		s.pos = i + 1
		return string(s.data[start:i]) == key
	}
	end := quickQuoteEnd(s.data, i)
	if end < 0 {
		return false
	}
	s.pos = end + 1
	if i-start > len(key) || string(s.data[start:i]) != key[:i-start] {
		return false
	}
	return matchKeySuffix(readOnlyString(s.data[i:end]), key[i-start:])
}

// Compare one escape or UTF-8 rune at a time without materializing the key.
func matchKeySuffix(raw, key string) bool {
	for len(raw) != 0 {
		if len(key) == 0 {
			return false
		}
		var r rune
		var n int
		switch {
		case raw[0] == '\\':
			if len(raw) < 2 {
				return false
			}
			if raw[1] == 'u' {
				r, n = unicodeEscape(raw[2:])
				if n == 0 {
					return false
				}
				n += 2
			} else {
				r, n = rune(simpleEscape[raw[1]]), 2
				if r == 0 {
					return false
				}
			}
		case raw[0] >= utf8.RuneSelf:
			r, n = utf8.DecodeRuneInString(raw)
		default:
			if raw[0] != key[0] {
				return false
			}
			raw, key = raw[1:], key[1:]
			continue
		}
		got, size := utf8.DecodeRuneInString(key)
		if got != r || (got == utf8.RuneError && size == 1) {
			return false
		}
		raw, key = raw[n:], key[size:]
	}
	return len(key) == 0
}

var quickStructural = [256]bool{'"': true, '[': true, ']': true, '{': true, '}': true}

// Skip a sibling container without visiting its members. Only unquoted
// delimiters affect nesting; escaped quotes stay inside their string.
func (s *quickScanner) skipContainer(depth int) bool {
	if len(s.data)-s.pos >= 128 {
		return s.skipBlocks(depth)
	}
	return s.skipScalar(s.pos+1, depth, depth+1)
}

func (s *quickScanner) skipScalar(from, depth, level int) bool {
	data := s.data
	for i := from; i < len(data); i++ {
		c := data[i]
		if !quickStructural[c] {
			continue
		}
		switch c {
		case '"':
			i++
			// Handle common short strings inline.
			stop := minInt(len(data), i+16)
			for i < stop && data[i] != '"' {
				i++
			}
			if i < stop && data[i-1] != '\\' {
				continue
			}
			i = quickQuoteEnd(data, i)
			if i < 0 {
				return false
			}
		case '[', '{':
			level++
			if level > jsonMaxNestingDepth {
				return false
			}
		default:
			level--
			if level == depth {
				s.pos = i + 1
				return true
			}
		}
	}
	return false
}

var quickDelimiter = func() [256]bool {
	d := [256]bool{',': true, ']': true, '}': true}
	for i := 0; i <= ' '; i++ {
		d[i] = true
	}
	return d
}()

// The caller has already skipped whitespace and ruled out containers.
func (s *quickScanner) skipPrimitive(c byte) bool {
	if c == '"' {
		// Avoid a full quote search for short, unescaped string values.
		i := s.pos + 1
		for i < len(s.data) && i-s.pos <= 8 && s.data[i] != '\\' {
			if s.data[i] == '"' {
				s.pos = i + 1
				return true
			}
			i++
		}
		end := quickQuoteEnd(s.data, i)
		if end < 0 {
			return false
		}
		s.pos = end + 1
		return true
	}
	i := s.pos
	for i < len(s.data) && !quickDelimiter[s.data[i]] {
		i++
	}
	if i == s.pos {
		return false
	}
	s.pos = i
	return true
}

// Descend iteratively, consuming only the matched value and its predecessors.
func (s *quickScanner) scan(keys []string, depth int) bool {
descend:
	c := s.next()
	start := s.pos
	if c != '{' && c != '[' {
		s.start = start
		return len(keys) == 0 && s.skipPrimitive(c)
	}
	if depth >= jsonMaxNestingDepth {
		return false
	}
	end := byte('}')
	index := -1
	if c == '[' {
		end = ']'
		if len(keys) > 0 {
			n, err := strconv.ParseUint(keys[0], 10, strconv.IntSize)
			if err != nil || int(n) < 0 {
				return false
			}
			index = int(n)
		}
	}
	s.pos++
	token := s.next()
	if token != end {
		for i := 0; ; i++ {
			match := i == index
			if c == '{' {
				if token != '"' {
					return false
				}
				if len(keys) > 0 {
					match = s.matchKey(keys[0])
				} else if s.quoted() == nil {
					return false
				}
				if s.next() != ':' {
					return false
				}
				s.pos++
			}
			if match {
				keys = keys[1:]
				depth++
				goto descend
			}
			v := token
			if c == '{' {
				v = s.next()
			}
			if v == '[' || v == '{' {
				if depth+1 >= jsonMaxNestingDepth || !s.skipContainer(depth+1) {
					return false
				}
			} else if !s.skipPrimitive(v) {
				return false
			}
			token = s.next()
			if token == end {
				break
			}
			if token != ',' {
				return false
			}
			s.pos++
			token = s.next()
		}
	}
	s.pos++
	s.start = start
	return len(keys) == 0
}
