package jtree

import "fmt"

type mergeMode uint8

const (
	mergeValues mergeMode = iota
	mergePatch
)

// MergePatch applies an RFC 7396 JSON Merge Patch to text. Both arguments
// must be complete JSON documents. It returns compact JSON or "" on error.
func MergePatch(text, patch string) (string, error) {
	out, err := applyMergePatch(text, patch)
	return string(out), err
}

// MergePatchBytes is like [MergePatch] but returns an independent slice
// or nil on error. Neither input is modified.
func MergePatchBytes(data, patch []byte) ([]byte, error) {
	return applyMergePatch(string(data), string(patch))
}

func applyMergePatch(text, patch string) ([]byte, error) {
	return marshalMergePatch(nil, nil, text, patch)
}

// MergePatchBytesInto applies an RFC 7396 patch, reusing p's storage and
// replacing dst's contents. Use the returned slice; it may have grown.
// Both inputs are copied before writing, so dst may overlap either input.
// The depth limit applies to each input. A parse error returns nil without
// writing to dst. The result survives parser reuse.
func (p *Parser) MergePatchBytesInto(dst, data, patch []byte) ([]byte, error) {
	p.Reset()
	p.input.Write(data)
	p.input.Write(patch)
	// Borrow only after both writes: either write can grow the buffer.
	text := readOnlyString(p.input.Bytes())
	return marshalMergePatch(p, dst[:0], text[:len(data)], text[len(data):])
}

func marshalMergePatch(p *Parser, out []byte, text, patch string) ([]byte, error) {
	// Separate cursors share the parser's storage without resetting the
	// target's nodes while reading the patch.
	dst, err := (&jsonParser{data: text, reuse: p, borrowed: p != nil}).parse()
	if err != nil {
		return nil, fmt.Errorf("jtree: merge target: %w", err)
	}
	source, err := (&jsonParser{data: patch, reuse: p, borrowed: p != nil}).parse()
	if err != nil {
		return nil, fmt.Errorf("jtree: merge patch: %w", err)
	}
	// Both trees are private and acyclic, so replacement nodes can move
	// directly into the result.
	mergePatch.apply(dst, source)
	return dst.MarshalTo(out)
}

// Merge combines value with v. Objects are merged recursively; all other
// values, including arrays and null, replace the corresponding destination.
// The supplied value is copied, so subsequent changes to it do not affect v.
//
// A conversion error or a cycle in value leaves v unchanged. As with Set,
// side effects of a custom json.Marshaler are the caller's responsibility.
func (v *Value) Merge(value any) error {
	return v.merge(value, mergeValues)
}

// MergePatch applies an RFC 7396 patch converted from a Go value as by [New].
// Null object members remove fields. A non-object patch, including null,
// replaces the entire value. Use json.RawMessage for encoded JSON.
// Conversion errors and cycles in the patch leave v unchanged.
func (v *Value) MergePatch(value any) error {
	return v.merge(value, mergePatch)
}

func (v *Value) merge(value any, mode mergeMode) error {
	if v == nil {
		return ErrNilValue
	}
	source, err := New(value)
	if err != nil {
		return err
	}
	if err := validateAcyclic(source, make(map[*Value]bool)); err != nil {
		return err
	}
	mode.apply(v, source)
	return nil
}

// validateAcyclic detects cycles in a value graph. A
// completed node remains in the map so shared subtrees are visited only once.
func validateAcyclic(v *Value, visited map[*Value]bool) error {
	if v == nil || (v.kind != KindObject && v.kind != KindArray) {
		return nil
	}
	if active, ok := visited[v]; ok {
		if active {
			return ErrCycle
		}
		return nil
	}
	visited[v] = true
	if v.kind == KindArray {
		for _, child := range v.data.([]*Value) {
			if err := validateAcyclic(child, visited); err != nil {
				return err
			}
		}
	} else if f, ok := v.data.(*fields); ok {
		for _, entry := range *f {
			if err := validateAcyclic(entry.value, visited); err != nil {
				return err
			}
		}
	} else {
		for _, child := range v.data.(map[string]*Value) {
			if err := validateAcyclic(child, visited); err != nil {
				return err
			}
		}
	}
	visited[v] = false
	return nil
}

func (mode mergeMode) apply(dst, source *Value) {
	if source.kind != KindObject || dst.kind != KindObject && mode == mergeValues {
		*dst = *source
		return
	}
	if dst.kind != KindObject {
		*dst = *NewObject()
	}
	if f, ok := source.data.(*fields); ok {
		for _, entry := range *f {
			mode.field(dst, entry.key, entry.value)
		}
		return
	}
	for key, child := range source.data.(map[string]*Value) {
		mode.field(dst, key, child)
	}
}

func (mode mergeMode) field(dst *Value, key string, source *Value) {
	current, found := dst.lookup(key)
	if mode == mergePatch && (source == nil || source.kind == KindNull) {
		if found {
			delete(dst.mutableObject(), key)
		}
		return
	}
	if source != nil && source.kind == KindObject {
		if found && current != nil && current.kind == KindObject {
			mode.apply(current, source)
			return
		}
		if mode == mergePatch {
			// A newly created object must also process nested deletions.
			child := NewObject()
			mode.apply(child, source)
			dst.mutableObject()[key] = child
			return
		}
	}
	dst.mutableObject()[key] = source
}
