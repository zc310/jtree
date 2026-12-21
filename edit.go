package jtree

import (
	"strconv"
	"unicode/utf8"
)

// Set parses one complete JSON value, applies [Value.Set], and returns compact
// JSON or an empty string on error. An empty path replaces the root.
// Strings remain strings; use json.RawMessage for a JSON-encoded value.
// For multiple edits, call [Parse] once and modify the resulting *Value.
func Set(text, path string, value any) (string, error) {
	out, err := editJSON(text, path, value, false)
	return string(out), err
}

// SetBytes is like [Set] for byte slices. It leaves data unchanged and returns
// an independent slice on success or nil on error.
func SetBytes(data []byte, path string, value any) ([]byte, error) {
	return editJSON(string(data), path, value, false)
}

func editJSON(text, path string, value any, remove bool) ([]byte, error) {
	var inline [8]pathPart
	parts, err := parsePath(path, inline[:0])
	if err != nil {
		return nil, err
	}
	s := editScanner{jsonParser: jsonParser{data: text}, remove: remove}
	if len(parts) == 0 && !remove {
		s.end = len(text)
	}
	if !(remove && len(parts) == 0) && s.scan(parts, 0) && s.nextToken() == 0 && s.pos == len(text) {
		return s.splice(value)
	}
	// Preserve tree semantics and diagnostics for ambiguous keys, missing
	// intermediate containers, type mismatches and invalid documents.
	v, err := Parse(text)
	if err != nil {
		return nil, err
	}
	if remove {
		_, err = v.Delete(path)
	} else {
		err = v.Set(path, value)
	}
	if err != nil {
		return nil, err
	}
	return v.MarshalTo(nil)
}

// Delete parses one complete JSON value, removes the field or array element
// at path, and returns compact JSON or an empty string on error. A missing
// path succeeds; an empty path is invalid. For multiple edits or to check
// whether a value was removed, call [Parse] once and use [Value.Delete].
func Delete(text, path string) (string, error) {
	out, err := editJSON(text, path, nil, true)
	return string(out), err
}

// DeleteBytes is like [Delete] for byte slices. It leaves data unchanged and
// returns an independent slice on success or nil on error.
func DeleteBytes(data []byte, path string) ([]byte, error) {
	return editJSON(string(data), path, nil, true)
}

type editScanner struct {
	jsonParser
	start, end            int
	remove, spaced, comma bool
	addKey                bool
	key                   string
}

func (s *editScanner) nextToken() byte {
	if s.pos < len(s.data) && s.data[s.pos] <= ' ' {
		s.spaced = true
		s.skipWhitespace()
	}
	if s.pos == len(s.data) {
		return 0
	}
	return s.data[s.pos]
}

// scan validates every value, including siblings after the edit. Only the
// branch matching parts can record a splice. A false result requests Parse.
func (s *editScanner) scan(parts []pathPart, depth int) bool {
	c := s.nextToken()
	if c == '{' || c == '[' {
		if depth >= jsonMaxNestingDepth || len(parts) > 0 && parts[0].isIndex != (c == '[') {
			return false
		}
		s.pos++
		return s.container(parts, depth+1, c == '{')
	}
	if len(parts) != 0 {
		return false
	}
	switch c {
	case '"':
		_, ok := s.stringToken()
		return ok
	case 't':
		return s.consume("true")
	case 'f':
		return s.consume("false")
	case 'n':
		return s.consume("null")
	default:
		return (c == '-' || isJSONDigit(c)) && s.scanNumber() == nil
	}
}

// Decode escaped keys for comparison. Let the tree repair invalid UTF-8
// instead of copying those bytes into the result.
func (s *editScanner) stringToken() (string, bool) {
	start := s.pos
	i := s.plainStringEnd()
	if i < len(s.data) && s.data[i] == '"' {
		s.pos = i + 1
		return s.data[start+1 : i], true
	}
	text, err := s.parseComplexString(i)
	return text, err == nil && utf8.ValidString(s.data[start:s.pos])
}

func (s *editScanner) container(parts []pathPart, depth int, object bool) bool {
	close := byte(']')
	if object {
		close = '}'
	}
	// For a terminal [-1], keep replacing the candidate span until the
	// array ends. Other relative indexes need the length before descent.
	last := !object && len(parts) == 1 && parts[0].index == -1
	if !object && len(parts) > 0 && parts[0].index < 0 && !last {
		return false
	}
	count, comma := 0, -1
	found := false
	for c := s.nextToken(); c != close; c = s.nextToken() {
		if count > 0 {
			if c != ',' {
				return false
			}
			comma = s.pos
			s.pos++
			c = s.nextToken()
		}
		member := s.pos
		match := last || len(parts) > 0 && parts[0].index == count
		if object {
			if c != '"' {
				return false
			}
			key, ok := s.stringToken()
			if !ok {
				return false
			}
			match = len(parts) > 0 && parts[0].key == key
			if s.nextToken() != ':' {
				return false
			}
			s.pos++
			s.nextToken()
		}
		var child []pathPart
		if match {
			if found && !last {
				return false
			}
			found = true
			child = parts[1:]
		}
		start := s.pos
		if !s.scan(child, depth) {
			return false
		}
		if match && len(child) == 0 {
			s.start, s.end = start, s.pos
			if s.remove {
				// Prefer the preceding comma, or consume the following one
				// when deleting the first of several members.
				s.start = member
				if comma >= 0 {
					s.start = comma
				} else if s.nextToken() == ',' {
					s.end = s.pos + 1
				}
			}
		}
		count++
	}
	if !found && len(parts) > 0 && !s.remove {
		if len(parts) != 1 || !object && parts[0].index != count {
			return false
		}
		s.start, s.end, s.comma = s.pos, s.pos, count > 0
		if object {
			s.addKey, s.key = true, parts[0].key
		}
	}
	s.pos++
	return true
}

func (s *editScanner) splice(value any) ([]byte, error) {
	size := len(s.data) - (s.end - s.start)
	if !s.remove {
		size += 24
		if s.addKey {
			size += len(s.key) + 3
		}
	}
	out := make([]byte, 0, size)
	out = append(out, s.data[:s.start]...)
	if s.comma {
		out = append(out, ',')
	}
	if s.addKey {
		out = appendJSONString(out, s.key)
		out = append(out, ':')
	}
	if !s.remove {
		switch v := value.(type) {
		case int:
			out = strconv.AppendInt(out, int64(v), 10)
		case bool:
			out = strconv.AppendBool(out, v)
		case string:
			out = appendJSONString(out, v)
		case nil:
			out = append(out, "null"...)
		default:
			item, err := New(value)
			if err != nil {
				return nil, err
			}
			out, err = item.MarshalTo(out)
			if err != nil {
				return nil, err
			}
		}
	}
	out = append(out, s.data[s.end:]...)
	if s.spaced {
		out = compactEdit(out)
	}
	return out, nil
}

// compactEdit removes whitespace in place from an already validated document.
func compactEdit(data []byte) []byte {
	out := data[:0]
	for i := 0; i < len(data); i++ {
		if data[i] == '"' {
			end := quickQuoteEnd(data, i+1)
			out = append(out, data[i:end+1]...)
			i = end
		} else if data[i] > ' ' {
			out = append(out, data[i])
		}
	}
	return out
}
