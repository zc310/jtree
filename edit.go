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
	out, err := editJSON(text, path, editSet, value)
	return string(out), err
}

// SetBytes is like [Set] for byte slices. It leaves data unchanged and returns
// an independent slice on success or nil on error.
func SetBytes(data []byte, path string, value any) ([]byte, error) {
	return editJSON(editInput(data, value), path, editSet, value)
}

// Custom marshalers can modify data through another reference. Snapshot
// the input before converting values that might invoke user code.
func editInput(data []byte, values ...any) string {
	for _, v := range values {
		switch v.(type) {
		case nil, int, string, bool:
		default:
			return string(data)
		}
	}
	return readOnlyString(data)
}

type editOp uint8

const (
	editSet editOp = iota + 1
	editDelete
	editAppend
	editInsert
	editRename
)

// Insert inserts values before the array index at the end of path and
// returns compact JSON. See [Value.Insert] for indexing rules.
func Insert(text, path string, values ...any) (string, error) {
	out, err := editJSON(text, path, editInsert, values...)
	return string(out), err
}

// InsertBytes is like [Insert] but returns an independent slice or nil on error.
func InsertBytes(data []byte, path string, values ...any) ([]byte, error) {
	return editJSON(editInput(data, values...), path, editInsert, values...)
}

// Append adds values to the array at path and returns compact JSON.
// An empty path selects the root array. Missing arrays are created using
// [Value.Set] rules. Existing non-arrays, including null, are errors.
func Append(text, path string, values ...any) (string, error) {
	out, err := editJSON(text, path, editAppend, values...)
	return string(out), err
}

// AppendBytes is like [Append] but returns an independent slice or nil on error.
func AppendBytes(data []byte, path string, values ...any) ([]byte, error) {
	return editJSON(editInput(data, values...), path, editAppend, values...)
}

func editJSON(text, path string, op editOp, values ...any) ([]byte, error) {
	return editDocument(text, path, op, "", values)
}

func editDocument(text, path string, op editOp, newKey string, values []any) ([]byte, error) {
	var inline [8]pathPart
	parts, err := parsePath(path, inline[:0])
	if err != nil {
		return nil, err
	}
	compiled := Path{parts: parts}
	if op == editInsert {
		if err := compiled.checkInsert(); err != nil {
			return nil, err
		}
	}
	if op == editAppend {
		parts = append(parts, pathPart{isIndex: true, appendAtEnd: true})
	}
	s := editScanner{jsonParser: jsonParser{data: text}, op: op}
	if op == editRename {
		s.key = newKey
		if err := compiled.checkRename(s.key); err != nil {
			return nil, err
		}
	}
	if len(parts) == 0 && op == editSet {
		s.end = len(text)
	}
	if !(op == editDelete && len(parts) == 0) && s.scan(parts, 0) && s.nextToken() == 0 && s.pos == len(text) {
		// Inserting before an existing element keeps its original bytes.
		// At the array end the scanner already selected an empty span.
		before := op == editInsert && s.start < s.end
		if before {
			s.end = s.start
		}
		return s.splice(values, before)
	}
	// Preserve tree semantics and diagnostics for ambiguous keys, missing
	// intermediate containers, type mismatches and invalid documents.
	v, err := Parse(text)
	if err != nil {
		return nil, err
	}
	if err := applyEdit(v, compiled, op, newKey, values); err != nil {
		return nil, err
	}
	return v.MarshalTo(nil)
}

func applyEdit(v *Value, path Path, op editOp, newKey string, values []any) error {
	switch op {
	case editRename:
		_, err := path.Rename(v, newKey)
		return err
	case editInsert:
		return path.Insert(v, values...)
	case editAppend:
		return path.Append(v, values...)
	case editDelete:
		_, err := path.Delete(v)
		return err
	case editSet:
		return path.Set(v, values[0])
	default:
		return errInvalidChange
	}
}

// Delete parses one complete JSON value, removes the field or array element
// at path, and returns compact JSON or an empty string on error. A missing
// path succeeds; an empty path is invalid. For multiple edits or to check
// whether a value was removed, call [Parse] once and use [Value.Delete].
func Delete(text, path string) (string, error) {
	out, err := editJSON(text, path, editDelete)
	return string(out), err
}

// DeleteBytes is like [Delete] for byte slices. It leaves data unchanged and
// returns an independent slice on success or nil on error.
func DeleteBytes(data []byte, path string) ([]byte, error) {
	return editJSON(readOnlyString(data), path, editDelete)
}

type editScanner struct {
	jsonParser
	rescanned     int
	start, end    int
	op            editOp
	spaced, comma bool
	addKey        bool
	key           string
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
	// A terminal [-1] only needs the most recent span.
	last := !object && len(parts) == 1 && parts[0].index == -1
	if !object && len(parts) > 0 && parts[0].index < 0 && !last {
		return s.relativeArray(parts, depth)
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
		match := last || len(parts) > 0 && !parts[0].appendAtEnd && parts[0].index == count
		if object {
			if c != '"' {
				return false
			}
			key, ok := s.stringToken()
			if !ok {
				return false
			}
			match = len(parts) > 0 && parts[0].key == key
			if s.op == editRename && len(parts) == 1 {
				if match {
					s.start, s.end = member, s.pos
				} else if key == s.key {
					// Resolve conflicts and missing sources using tree rules.
					return false
				}
			}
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
		if match && len(child) == 0 && s.op != editRename {
			s.start, s.end = start, s.pos
			if s.op == editDelete {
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
	if !found && len(parts) > 0 && s.op != editDelete && s.op != editRename {
		if len(parts) != 1 || !object && !parts[0].appendAtEnd && parts[0].index != count {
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

// relativeArray remembers the last few element boundaries without allocating
// from an untrusted index. Larger distances fall back to the tree.
func (s *editScanner) relativeArray(parts []pathPart, depth int) bool {
	var tail [16]struct{ comma, start, end int }
	if parts[0].index < -len(tail) {
		return false
	}
	distance := -parts[0].index
	count := 0
	for c := s.nextToken(); c != ']'; c = s.nextToken() {
		span := &tail[count%distance]
		span.comma = s.pos
		if count > 0 {
			if c != ',' {
				return false
			}
			s.pos++
			s.nextToken()
		}
		span.start = s.pos
		if !s.scan(nil, depth) {
			return false
		}
		span.end = s.pos
		count++
	}
	s.pos++
	if count < distance {
		return s.op == editDelete || s.op == editRename
	}
	span := tail[count%distance]
	if len(parts) == 1 {
		s.start, s.end = span.start, span.end
		if s.op == editDelete {
			s.start = span.comma
			if count == distance && count > 1 {
				s.end = tail[1].comma + 1
			}
		}
		return true
	}
	// Bound repeated work for deeply nested relative paths.
	s.rescanned += span.end - span.start
	if s.rescanned > len(s.data) {
		return false
	}
	end := s.pos
	s.pos = span.start
	ok := s.scan(parts[1:], depth)
	s.pos = end
	return ok
}

func (s *editScanner) splice(values []any, before bool) ([]byte, error) {
	size := len(s.data) - (s.end - s.start)
	if s.op == editRename {
		if s.end > s.start {
			size += len(s.key) + 2
		}
	} else if s.op != editDelete {
		size += 24
		if s.addKey {
			size += len(s.key) + 3
		}
	}
	out := make([]byte, 0, size)
	out = append(out, s.data[:s.start]...)
	if s.comma && len(values) > 0 {
		out = append(out, ',')
	}
	if s.op == editRename && s.end > s.start {
		out = appendJSONString(out, s.key)
	} else if s.addKey {
		out = appendJSONString(out, s.key)
		out = append(out, ':')
	}
	for i, item := range values {
		if i > 0 {
			out = append(out, ',')
		}
		switch v := item.(type) {
		case int:
			out = strconv.AppendInt(out, int64(v), 10)
		case bool:
			out = strconv.AppendBool(out, v)
		case string:
			out = appendJSONString(out, v)
		case nil:
			out = append(out, "null"...)
		default:
			node, err := New(item)
			if err != nil {
				return nil, err
			}
			out, err = node.MarshalTo(out)
			if err != nil {
				return nil, err
			}
		}
	}
	if before && len(values) > 0 {
		out = append(out, ',')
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
