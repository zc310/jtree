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
			return nil, changeError(i, change, err)
		}
	}
	return v.MarshalTo(dst)
}

func changeError(i int, c Change, err error) error {
	return fmt.Errorf("jtree: change %d at %q: %w", i+1, c.path, err)
}

// ChangeSet holds ordered edits with precompiled paths. Its zero value
// performs no edits. Concurrent use requires concurrency-safe change values.
type ChangeSet struct {
	steps []compiledChange
}

type compiledChange struct {
	Change
	target Path
}

// CompileChanges checks operations and path syntax once. Like [Edit], it
// converts values at execution time; referenced values are not deep copied.
func CompileChanges(changes ...Change) (ChangeSet, error) {
	steps := make([]compiledChange, len(changes))
	for i, c := range changes {
		if c.Operation() == "" {
			return ChangeSet{}, changeError(i, c, errInvalidChange)
		}
		path, err := CompilePath(c.path)
		if err != nil {
			return ChangeSet{}, changeError(i, c, err)
		}
		steps[i] = compiledChange{Change: c, target: path}
	}
	return ChangeSet{steps: steps}, nil
}

// Edit applies the compiled changes using [Edit] rules.
func (s ChangeSet) Edit(text string) (string, error) {
	out, err := s.edit(text)
	return string(out), err
}

// EditBytes is like [EditBytes] with precompiled paths.
func (s ChangeSet) EditBytes(data []byte) ([]byte, error) {
	return s.edit(string(data))
}

func (s ChangeSet) edit(text string) ([]byte, error) {
	v, err := Parse(text)
	if err != nil {
		return nil, err
	}
	return s.marshal(nil, v)
}

// EditCompiledBytesInto is like [Parser.EditBytesInto] with precompiled
// paths. The input and destination may overlap.
func (p *Parser) EditCompiledBytesInto(dst, data []byte, changes ChangeSet) ([]byte, error) {
	v, err := p.ParseBytes(data)
	if err != nil {
		return nil, err
	}
	return changes.marshal(dst[:0], v)
}

func (s ChangeSet) marshal(dst []byte, v *Value) ([]byte, error) {
	for i, c := range s.steps {
		if err := applyEdit(v, c.target, c.op, c.newKey, c.values); err != nil {
			return nil, changeError(i, c.Change, err)
		}
	}
	return v.MarshalTo(dst)
}
