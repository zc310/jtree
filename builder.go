package jtree

import "encoding/json"

// Builder constructs trees without copying children. Its zero value reuses
// node storage; a nil *Builder allocates independent nodes instead.
// Do not copy a Builder after first use or use it concurrently.
// Transfer only non-nil, unshared children and never create cycles.
type Builder struct {
	values blocks[Value]
	free   []Value
}

// Reset invalidates all built nodes and retains storage for reuse.
func (b *Builder) Reset() {
	b.values.reset()
	b.free = nil
}

func (b *Builder) node(kind Kind) *Value {
	if b == nil {
		return &Value{kind: kind}
	}
	if len(b.free) == 0 {
		b.free = b.values.next(valueBlockSize)
	}
	v := &b.free[0]
	b.free = b.free[1:]
	v.kind = kind
	return v
}

// Object takes ownership of fields and its children.
func (b *Builder) Object(fields map[string]*Value) *Value {
	if fields == nil {
		fields = make(map[string]*Value)
	}
	v := b.node(KindObject)
	v.data = fields
	return v
}

// Array takes ownership of items and its children.
func (b *Builder) Array(items ...*Value) *Value {
	v := b.node(KindArray)
	v.data = items
	return v
}

// Append transfers child into an array. It panics if array is not an array.
func (b *Builder) Append(array, child *Value) {
	array.data = append(array.data.([]*Value), child)
}

// String builds a string.
func (b *Builder) String(s string) *Value {
	v := b.node(KindString)
	v.text = s
	return v
}

// Bool builds a boolean.
func (b *Builder) Bool(x bool) *Value {
	v := b.node(KindBool)
	v.boolean = x
	return v
}

// Number preserves a JSON number literal, returning nil, false for invalid input.
func (b *Builder) Number(s string) (*Value, bool) {
	if s == "" || (s[0] != '-' && !isJSONDigit(s[0])) || !isJSONDigit(s[len(s)-1]) || !json.Valid([]byte(s)) {
		return nil, false
	}
	v := b.node(KindNumber)
	v.text = s
	return v, true
}
