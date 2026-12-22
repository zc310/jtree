package jtree

import (
	"errors"
	"fmt"
)

var errInvalidChange = errors.New("jtree: invalid change")

// Change describes one operation for [Edit]. The zero value is invalid.
// Values are converted when the change runs.
type Change struct {
	op     editOp
	path   string
	newKey string
	values []any
}

// Path returns the path affected by the change. The empty path is the root.
func (c Change) Path() string { return c.path }

// Operation returns "set", "delete", "append", "insert", "rename", or
// the empty string for an invalid change.
func (c Change) Operation() string {
	switch c.op {
	case editSet:
		return "set"
	case editDelete:
		return "delete"
	case editAppend:
		return "append"
	case editInsert:
		return "insert"
	case editRename:
		return "rename"
	}
	return ""
}

// WithSet assigns value at path using [Value.Set] rules.
func WithSet(path string, value any) Change {
	return Change{op: editSet, path: path, values: []any{value}}
}

// WithDelete removes path if present.
func WithDelete(path string) Change {
	return Change{op: editDelete, path: path}
}

// WithAppend appends values to the array at path using [Append] rules.
func WithAppend(path string, values ...any) Change {
	return Change{op: editAppend, path: path, values: append([]any(nil), values...)}
}

// WithInsert inserts values before the array index selected by path.
func WithInsert(path string, values ...any) Change {
	return Change{op: editInsert, path: path, values: append([]any(nil), values...)}
}

// Edit parses text once, applies changes in order, and returns compact JSON.
// Each change sees all earlier changes. Errors return an empty string.
func Edit(text string, changes ...Change) (string, error) {
	out, err := editBatch(text, changes)
	return string(out), err
}

// EditBytes is like [Edit] but returns an independent slice or nil on error.
func EditBytes(data []byte, changes ...Change) ([]byte, error) {
	return editBatch(string(data), changes)
}

// EditBytesInto applies changes like [EditBytes], reusing p's parsing storage
// and replacing dst's contents. Use the returned slice; it may have grown.
// The input is copied before editing, so dst and data may overlap. The result
// survives parser reuse. On error the result is nil. As with [Value.MarshalTo],
// a serialization error may leave partial writes in the destination buffer.
// Do not reuse p from a custom marshaler invoked by a change.
func (p *Parser) EditBytesInto(dst, data []byte, changes ...Change) ([]byte, error) {
	v, err := p.ParseBytes(data)
	if err != nil {
		return nil, err
	}
	return marshalBatch(dst[:0], v, changes)
}

func editBatch(text string, changes []Change) ([]byte, error) {
	v, err := Parse(text)
	if err != nil {
		return nil, err
	}
	return marshalBatch(nil, v, changes)
}

func marshalBatch(dst []byte, v *Value, changes []Change) ([]byte, error) {
	for i, change := range changes {
		var inline [8]pathPart
		parts, err := parsePath(change.path, inline[:0])
		if err == nil {
			err = applyEdit(v, Path{parts: parts}, change.op, change.newKey, change.values)
		}
		if err != nil {
			return nil, fmt.Errorf("jtree: change %d at %q: %w", i+1, change.path, err)
		}
	}
	return v.MarshalTo(dst)
}
