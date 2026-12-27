// Package jtree provides a mutable JSON value with path-based access.
package jtree

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Kind identifies the JSON type of a Value.
type Kind uint8

const (
	KindNull Kind = iota
	KindBool
	KindNumber
	KindString
	KindObject
	KindArray
)

// String returns the name of the JSON type.
func (k Kind) String() string {
	switch k {
	case KindNull:
		return "null"
	case KindBool:
		return "boolean"
	case KindNumber:
		return "number"
	case KindString:
		return "string"
	case KindObject:
		return "object"
	case KindArray:
		return "array"
	default:
		return "unknown"
	}
}

var (
	// ErrTypeMismatch indicates that an operation requires another JSON type.
	ErrTypeMismatch = errors.New("jtree: type mismatch")
	// ErrInvalidPath indicates that a path is syntactically invalid.
	ErrInvalidPath = errors.New("jtree: invalid path")
	// ErrIndexOutOfRange indicates an invalid array position for a mutation.
	ErrIndexOutOfRange = errors.New("jtree: array index out of range")
	// ErrNilValue indicates that an operation was called on a nil *Value.
	ErrNilValue = errors.New("jtree: nil value")
	// ErrCycle indicates that a Value contains a cycle and cannot be JSON.
	ErrCycle = errors.New("jtree: cyclic value")
)

// Value is a mutable JSON value. Its zero value is JSON null.
//
// Values obtained from Get, Lookup and At refer to the original tree.
// Use Clone for an independent copy. Do not copy Value structs by assignment;
// pass *Value instead. Values are not safe for concurrent mutation.
type Value struct {
	kind     Kind
	boolean  bool
	borrowed bool // text and field keys may reference Parser's reusable input
	sizeHint uint32
	text     string
	data     any
}

// Parsed small objects keep fields in key order. Wider objects and objects
// edited through Set or Delete use a map for efficient arbitrary updates.
type field struct {
	key   string
	value *Value
}

type fields []field

func (f fields) asMap() map[string]*Value {
	m := make(map[string]*Value, len(f)+1)
	for _, entry := range f {
		m[entry.key] = entry.value
	}
	return m
}

func (v *Value) mutableObject() map[string]*Value {
	if f, ok := v.data.(*fields); ok {
		v.data = f.asMap()
	}
	return v.data.(map[string]*Value)
}

func (v *Value) lookup(key string) (*Value, bool) {
	if f, ok := v.data.(*fields); ok {
		for _, entry := range *f {
			if entry.key == key {
				return entry.value, true
			}
		}
		return nil, false
	}
	item, ok := v.data.(map[string]*Value)[key]
	return item, ok
}

// NewObject returns an empty JSON object.
func NewObject() *Value {
	return &Value{kind: KindObject, data: make(map[string]*Value)}
}

// NewArray returns an empty JSON array.
func NewArray() *Value {
	return &Value{kind: KindArray, data: make([]*Value, 0)}
}

// New converts a Go value to JSON using encoding/json. A *Value or Value is
// cloned, so subsequent changes to it do not affect the result.
func New(value any) (*Value, error) {
	switch v := value.(type) {
	case *Value:
		if v == nil {
			return &Value{}, nil
		}
		return v.Clone(), nil
	case Value:
		return v.Clone(), nil
	case nil:
		return &Value{}, nil
	case bool:
		return &Value{kind: KindBool, boolean: v}, nil
	case string:
		if utf8.ValidString(v) {
			return &Value{kind: KindString, text: v}, nil
		}
	case int:
		return &Value{kind: KindNumber, text: strconv.Itoa(v)}, nil
	case int8:
		return newInt(int64(v)), nil
	case int16:
		return newInt(int64(v)), nil
	case int32:
		return newInt(int64(v)), nil
	case int64:
		return newInt(v), nil
	case uint:
		return newUint(uint64(v)), nil
	case uint8:
		return newUint(uint64(v)), nil
	case uint16:
		return newUint(uint64(v)), nil
	case uint32:
		return newUint(uint64(v)), nil
	case uint64:
		return newUint(v), nil
	case uintptr:
		return newUint(uint64(v)), nil
	case float32:
		if f := float64(v); !math.IsInf(f, 0) && !math.IsNaN(f) {
			return newFloat(f, 32), nil
		}
	case float64:
		if !math.IsInf(v, 0) && !math.IsNaN(v) {
			return newFloat(v, 64), nil
		}
	case json.Number:
		if v == "" {
			v = "0"
		}
		s := string(v)
		if (s[0] == '-' || isJSONDigit(s[0])) && isJSONDigit(s[len(s)-1]) && json.Valid([]byte(s)) {
			return &Value{kind: KindNumber, text: s}, nil
		}
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("jtree: convert value: %w", err)
	}
	return ParseBytes(data)
}

func newInt(v int64) *Value {
	return &Value{kind: KindNumber, text: strconv.FormatInt(v, 10)}
}

func newUint(v uint64) *Value {
	return &Value{kind: KindNumber, text: strconv.FormatUint(v, 10)}
}

func newFloat(v float64, bits int) *Value {
	// Use encoding/json's thresholds and exponent spelling.
	abs := math.Abs(v)
	if bits == 32 {
		if abs != 0 && (float32(abs) < 1e-6 || float32(abs) >= 1e21) {
			return scientificFloat(v, bits)
		}
	} else if abs != 0 && (abs < 1e-6 || abs >= 1e21) {
		return scientificFloat(v, bits)
	}
	return &Value{kind: KindNumber, text: strconv.FormatFloat(v, 'f', -1, bits)}
}

func scientificFloat(v float64, bits int) *Value {
	var buf [32]byte
	text := strconv.AppendFloat(buf[:0], v, 'e', -1, bits)
	if n := len(text); text[n-3] == '-' && text[n-2] == '0' {
		text[n-2] = text[n-1]
		text = text[:n-1]
	}
	return &Value{kind: KindNumber, text: string(text)}
}

// Kind returns the JSON type. A nil *Value is treated as null by this method;
// most methods that return an error report ErrNilValue instead.
func (v *Value) Kind() Kind {
	if v == nil {
		return KindNull
	}
	return v.kind
}

// IsNull reports whether v is nil or represents JSON null.
func (v *Value) IsNull() bool {
	return v == nil || v.kind == KindNull
}

// Bool returns the value of a JSON boolean.
func (v *Value) Bool() (bool, error) {
	if err := v.require(KindBool); err != nil {
		return false, err
	}
	return v.boolean, nil
}

// String returns the value of a JSON string without coercing other types.
// Its error return means *Value does not implement fmt.Stringer.
func (v *Value) String() (string, error) {
	if err := v.require(KindString); err != nil {
		return "", err
	}
	return v.ownedString(v.text), nil
}

// Only strings escaping the tree need to outlive the parser's input.
func (v *Value) ownedString(s string) string {
	if v.borrowed {
		return strings.Clone(s)
	}
	return s
}

// Number returns the original JSON number as a json.Number.
func (v *Value) Number() (json.Number, error) {
	if err := v.require(KindNumber); err != nil {
		return "", err
	}
	return json.Number(v.ownedString(v.text)), nil
}

// Int64 converts an integer-form JSON number to int64. Numbers with a
// fractional or exponent part, and integers outside the int64 range, fail.
func (v *Value) Int64() (int64, error) {
	if err := v.require(KindNumber); err != nil {
		return 0, err
	}
	n := json.Number(v.text)
	i, err := n.Int64()
	if err != nil {
		return 0, fmt.Errorf("jtree: convert %q to int64: %w", n, err)
	}
	return i, nil
}

// Float64 converts a JSON number to float64 using strconv's rounding and
// overflow behavior. Very small numbers can underflow to zero.
func (v *Value) Float64() (float64, error) {
	if err := v.require(KindNumber); err != nil {
		return 0, err
	}
	n := json.Number(v.text)
	f, err := n.Float64()
	if err != nil {
		return 0, fmt.Errorf("jtree: convert %q to float64: %w", n, err)
	}
	return f, nil
}

func (v *Value) require(kind Kind) error {
	if v == nil {
		return ErrNilValue
	}
	if v.kind != kind {
		return fmt.Errorf("%w: expected %s, got %s", ErrTypeMismatch, kind, v.kind)
	}
	return nil
}

// Len returns the number of elements in an array or fields in an object.
func (v *Value) Len() (int, error) {
	if v == nil {
		return 0, ErrNilValue
	}
	switch v.kind {
	case KindArray:
		return len(v.data.([]*Value)), nil
	case KindObject:
		if f, ok := v.data.(*fields); ok {
			return len(*f), nil
		}
		return len(v.data.(map[string]*Value)), nil
	default:
		return 0, fmt.Errorf("%w: expected object or array, got %s", ErrTypeMismatch, v.kind)
	}
}

// Keys returns an object's keys in sorted order.
func (v *Value) Keys() ([]string, error) {
	if err := v.require(KindObject); err != nil {
		return nil, err
	}
	if f, ok := v.data.(*fields); ok {
		keys := make([]string, len(*f))
		for i, entry := range *f {
			keys[i] = v.ownedString(entry.key)
		}
		return keys, nil
	}
	keys := make([]string, 0, len(v.data.(map[string]*Value)))
	for key := range v.data.(map[string]*Value) {
		keys = append(keys, v.ownedString(key))
	}
	sort.Strings(keys)
	return keys, nil
}

// Lookup returns an object's field by its exact key, without interpreting it
// as a path. A missing key returns (nil, false, nil).
func (v *Value) Lookup(key string) (*Value, bool, error) {
	if err := v.require(KindObject); err != nil {
		return nil, false, err
	}
	item, ok := v.lookup(key)
	return item, ok, nil
}

// At returns an array element. An out-of-range index returns (nil, false, nil).
func (v *Value) At(index int) (*Value, bool, error) {
	if err := v.require(KindArray); err != nil {
		return nil, false, err
	}
	items := v.data.([]*Value)
	if index < 0 || index >= len(items) {
		return nil, false, nil
	}
	return items[index], true, nil
}

// Append adds a JSON-convertible value to an array. Values are copied.
func (v *Value) Append(value any) error {
	if err := v.require(KindArray); err != nil {
		return err
	}
	item, err := New(value)
	if err != nil {
		return err
	}
	// A custom marshaler may have replaced the receiver during New.
	if err := v.require(KindArray); err != nil {
		return err
	}
	v.data = append(v.data.([]*Value), item)
	return nil
}

// Clone returns an independent copy of v. Cloning a nil *Value returns nil.
func (v *Value) Clone() *Value {
	if v == nil {
		return nil
	}
	if v.kind != KindObject && v.kind != KindArray {
		out := *v
		out.text = v.ownedString(v.text)
		out.borrowed = false
		return &out
	}
	width, _ := v.Len()
	c := treeCloner{seen: make(map[*Value]*Value, minInt(width, 1024))}
	return c.copy(v)
}

const (
	packedTextLimit = 1024
	textBlockLimit  = 4096
)

// Pack short borrowed strings together. Limit the backing storage retained
// by any single extracted string, and copy long strings separately.
func cloneText(v *Value, s string, buf *strings.Builder) string {
	if !v.borrowed {
		return s
	}
	if len(s) == 0 {
		return ""
	}
	if len(s) > packedTextLimit {
		return strings.Clone(s)
	}
	if buf.Cap()-buf.Len() < len(s) {
		size := minInt(textBlockLimit, maxInt(16, 2*buf.Cap()))
		buf.Reset()
		buf.Grow(maxInt(size, len(s)))
	}
	start := buf.Len()
	buf.WriteString(s)
	return buf.String()[start:]
}

type treeCloner struct {
	seen map[*Value]*Value
	text strings.Builder
	free []Value
}

func (c *treeCloner) copy(v *Value) *Value {
	if v == nil {
		return nil
	}
	if cloned, ok := c.seen[v]; ok {
		return cloned
	}
	// Pack leaves only, so retaining a leaf cannot pin sibling subtrees.
	// Start with individual allocations for small documents.
	var cloned *Value
	if v.kind == KindObject || v.kind == KindArray || len(c.seen) < 8 {
		cloned = new(Value)
	} else {
		if len(c.free) == 0 {
			c.free = make([]Value, minInt(32, len(c.seen)))
		}
		cloned, c.free = &c.free[0], c.free[1:]
	}
	cloned.kind, cloned.boolean, cloned.sizeHint = v.kind, v.boolean, v.sizeHint
	c.seen[v] = cloned
	text := &c.text
	switch v.kind {
	case KindObject:
		if f, ok := v.data.(*fields); ok {
			out := make(fields, len(*f))
			cloned.data = &out
			for i, entry := range *f {
				out[i] = field{cloneText(v, entry.key, text), c.copy(entry.value)}
			}
			break
		}
		obj := v.data.(map[string]*Value)
		out := make(map[string]*Value, len(obj))
		cloned.data = out
		for key, child := range obj {
			out[cloneText(v, key, text)] = c.copy(child)
		}
	case KindArray:
		arr := v.data.([]*Value)
		values := make([]*Value, len(arr))
		cloned.data = values
		for i, child := range arr {
			values[i] = c.copy(child)
		}
	default:
		cloned.text = cloneText(v, v.text, text)
		cloned.data = v.data
	}
	return cloned
}

// Interface returns an independent tree of ordinary Go values. JSON numbers
// are represented by json.Number rather than float64.
func (v *Value) Interface() (any, error) {
	if v == nil {
		return nil, ErrNilValue
	}
	return interfaceValue(v, nil)
}

func interfaceValue(v *Value, active map[*Value]bool) (any, error) {
	if v == nil {
		return nil, nil
	}
	switch v.kind {
	case KindString:
		return v.ownedString(v.text), nil
	case KindNumber:
		return json.Number(v.ownedString(v.text)), nil
	case KindBool:
		return v.boolean, nil
	case KindNull:
		return nil, nil
	}
	if active == nil {
		active = make(map[*Value]bool)
	}
	if active[v] {
		return nil, ErrCycle
	}
	active[v] = true
	defer delete(active, v)

	switch v.kind {
	case KindObject:
		if f, ok := v.data.(*fields); ok {
			result := make(map[string]any, len(*f))
			for _, entry := range *f {
				item, err := interfaceValue(entry.value, active)
				if err != nil {
					return nil, err
				}
				result[v.ownedString(entry.key)] = item
			}
			return result, nil
		}
		obj := v.data.(map[string]*Value)
		result := make(map[string]any, len(obj))
		for key, child := range obj {
			item, err := interfaceValue(child, active)
			if err != nil {
				return nil, err
			}
			result[v.ownedString(key)] = item
		}
		return result, nil
	default:
		arr := v.data.([]*Value)
		result := make([]any, len(arr))
		for i, child := range arr {
			item, err := interfaceValue(child, active)
			if err != nil {
				return nil, err
			}
			result[i] = item
		}
		return result, nil
	}
}
