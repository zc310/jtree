package jtree

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strings"
)

var (
	// ErrPatchTest indicates that a JSON Patch test operation failed.
	ErrPatchTest = errors.New("jtree: JSON patch test failed")
	// ErrPatchMissing indicates that a required JSON Pointer did not resolve.
	ErrPatchMissing = errors.New("jtree: JSON patch location not found")
	// ErrPatchLimit protects against excessive expansion by copy operations.
	ErrPatchLimit = errors.New("jtree: JSON patch copy limit exceeded")
)

// ApplyPatch applies a JSON Patch operation array (RFC 6902) in order.
// It returns compact JSON or an empty string on error. Removing the root
// is unsupported. Copy operations may copy up to 16 MiB of compact JSON
// in total per call.
func ApplyPatch(text, patch string) (string, error) {
	out, err := applyPatchJSON(text, patch)
	return string(out), err
}

// ApplyPatchBytes is like [ApplyPatch] but returns independent bytes or nil
// on error. Neither input is modified.
func ApplyPatchBytes(data, patch []byte) ([]byte, error) {
	return applyPatchJSON(string(data), string(patch))
}

func applyPatchJSON(text, patch string) ([]byte, error) {
	v, err := Parse(text)
	if err != nil {
		return nil, err
	}
	if err := runPatch(v, patch); err != nil {
		return nil, err
	}
	return v.MarshalTo(nil)
}

// ApplyPatch applies an encoded JSON Patch to a private copy of v. On error
// v is unchanged. On success reacquire any previously held child pointers.
func (v *Value) ApplyPatch(patch string) error {
	return applyPatchTree(v, func(work *Value) error {
		return runPatch(work, patch)
	})
}

func applyPatchTree(v *Value, apply func(*Value) error) error {
	if v == nil {
		return ErrNilValue
	}
	if err := validateAcyclic(v, make(map[*Value]bool)); err != nil {
		return err
	}
	work := v.Clone()
	if err := apply(work); err != nil {
		return err
	}
	*v = *work
	return nil
}

type patchOperation struct {
	op, path, from string
	value          *Value
	dst, src       Pointer
}

const patchCopyBudget = 16 << 20

// Decode operation members explicitly: names are case-sensitive, an absent
// value differs from null, and duplicate control members are ambiguous.
func readOperation(dec *json.Decoder) (patchOperation, error) {
	var op patchOperation
	first, err := dec.Token()
	if err != nil {
		return op, err
	}
	if first != json.Delim('{') {
		return op, errors.New("expected operation object")
	}
	fields := make(map[string]json.RawMessage, 4)
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return op, err
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return op, err
		}
		switch key {
		case "op", "path", "from", "value":
		default:
			continue
		}
		name := key.(string)
		if fields[name] != nil {
			return op, fmt.Errorf("duplicate %q", key)
		}
		fields[name] = raw
	}
	if _, err := dec.Token(); err != nil {
		return op, err
	}
	readString := func(name string, dst *string) error {
		raw := fields[name]
		if len(raw) == 0 || raw[0] != '"' {
			return fmt.Errorf("expected string member %q", name)
		}
		return json.Unmarshal(raw, dst)
	}
	if err := readString("op", &op.op); err != nil {
		return op, err
	}
	if err := readString("path", &op.path); err != nil {
		return op, err
	}
	switch op.op {
	case "add", "replace", "test":
		if fields["value"] == nil {
			return op, errors.New("missing value")
		}
		op.value, err = ParseBytes(fields["value"])
	case "copy", "move":
		err = readString("from", &op.from)
	case "remove":
	default:
		return op, fmt.Errorf("unknown operation %q", op.op)
	}
	return op, err
}

func runPatch(root *Value, patch string) error {
	budget := patchCopyBudget
	return decodePatch(patch, func(op patchOperation) error {
		return op.apply(root, &budget)
	})
}

func decodePatch(patch string, visit func(patchOperation) error) error {
	dec := json.NewDecoder(strings.NewReader(patch))
	dec.UseNumber()
	first, err := dec.Token()
	if err != nil {
		return fmt.Errorf("jtree: JSON patch: %w", err)
	}
	if first != json.Delim('[') {
		return fmt.Errorf("%w: expected JSON patch array", ErrTypeMismatch)
	}
	for i := 0; dec.More(); i++ {
		op, err := readOperation(dec)
		if err == nil {
			err = op.compile()
		}
		if err == nil {
			err = visit(op)
		}
		if err != nil {
			return op.wrapError(i, err)
		}
	}
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("jtree: incomplete JSON patch: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("jtree: unexpected data after JSON patch")
	}
	return nil
}

func (op patchOperation) wrapError(i int, err error) error {
	return fmt.Errorf("jtree: patch operation %d (%s %q): %w", i+1, op.op, op.path, err)
}

func (op *patchOperation) compile() error {
	dst, err := CompilePointer(op.path)
	if err != nil {
		return err
	}
	op.dst = dst
	if op.op == "remove" && op.path == "" {
		return fmt.Errorf("%w: cannot remove document root", ErrInvalidPath)
	}
	if op.op == "copy" || op.op == "move" {
		op.src, err = CompilePointer(op.from)
		if err != nil {
			return fmt.Errorf("from: %w", err)
		}
		if op.op == "move" && strings.HasPrefix(op.path, op.from+"/") {
			return fmt.Errorf("%w: cannot move into a descendant", ErrInvalidPath)
		}
	}
	return nil
}

func (op patchOperation) apply(root *Value, budget *int) error {
	switch op.op {
	case "test":
		got, found, err := op.dst.Get(root)
		if err != nil {
			return err
		}
		if !found || !compareJSON(got, op.value, true) {
			return ErrPatchTest
		}
		return nil
	case "move", "copy":
		item, found, err := op.src.Get(root)
		if err != nil {
			return err
		}
		if !found {
			return ErrPatchMissing
		}
		if op.op == "move" {
			if op.path == op.from {
				return nil
			}
			if err := op.src.patchWrite(root, "remove", nil); err != nil {
				return err
			}
		} else {
			encoded, err := item.MarshalTo(nil)
			if err != nil {
				return err
			}
			if len(encoded) > *budget {
				return ErrPatchLimit
			}
			*budget -= len(encoded)
			item = item.Clone()
		}
		return op.dst.patchWrite(root, "add", item)
	}
	return op.dst.patchWrite(root, op.op, op.value)
}

func (p Pointer) patchWrite(root *Value, op string, item *Value) error {
	n := len(p.tokens)
	if n == 0 {
		if op == "remove" {
			return fmt.Errorf("%w: cannot remove document root", ErrInvalidPath)
		}
		*root = *item
		return nil
	}
	parent, found, err := (Pointer{tokens: p.tokens[:n-1]}).Get(root)
	if err != nil {
		return err
	}
	if !found {
		return ErrPatchMissing
	}
	// A shallow patch can place an already deep subtree below another
	// container. Check the combined depth before attaching it.
	if item != nil && !fitsPatchDepth(item, n) {
		return fmt.Errorf("jtree: patch result exceeds nesting depth %d", jsonMaxNestingDepth)
	}
	key := p.tokens[n-1]
	switch parent.kind {
	case KindObject:
		if _, ok := parent.lookup(key); !ok && op != "add" {
			return ErrPatchMissing
		}
		if op == "remove" {
			delete(parent.mutableObject(), key)
		} else {
			parent.mutableObject()[key] = item
		}
	case KindArray:
		items := parent.data.([]*Value)
		index := len(items)
		if key != "-" {
			index, err = pointerIndex(key)
			if err != nil {
				return err
			}
		}
		if index < 0 || index > len(items) || index == len(items) && op != "add" {
			return ErrIndexOutOfRange
		}
		switch op {
		case "add":
			parent.insertItems(index, []*Value{item})
		case "remove":
			copy(items[index:], items[index+1:])
			items[len(items)-1] = nil
			parent.data = items[:len(items)-1]
		case "replace":
			items[index] = item
		}
	default:
		return ErrTypeMismatch
	}
	return nil
}

func fitsPatchDepth(v *Value, depth int) bool {
	if v.kind != KindArray && v.kind != KindObject {
		return true
	}
	if depth >= jsonMaxNestingDepth {
		return false
	}
	switch data := v.data.(type) {
	case []*Value:
		for _, child := range data {
			if !fitsPatchDepth(child, depth+1) {
				return false
			}
		}
	case *fields:
		for _, f := range *data {
			if !fitsPatchDepth(f.value, depth+1) {
				return false
			}
		}
	case map[string]*Value:
		for _, child := range data {
			if !fitsPatchDepth(child, depth+1) {
				return false
			}
		}
	}
	return true
}

// Compare decimal coefficients and exponents without rounding to float64
// or allocating a power of ten proportional to the exponent's value.
func equalNumbers(a, b string) bool {
	if a == b {
		return true
	}
	x, xe := decimalParts(a)
	y, ye := decimalParts(b)
	return x == y && xe.Cmp(ye) == 0
}

func decimalParts(s string) (string, *big.Int) {
	exp := new(big.Int)
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		exp.SetString(s[i+1:], 10)
		s = s[:i]
	}
	negative := s[0] == '-'
	if negative {
		s = s[1:]
	}
	scale := 0
	if i := strings.IndexByte(s, '.'); i >= 0 {
		scale = i + 1 - len(s)
		s = s[:i] + s[i+1:]
	}
	s = strings.TrimLeft(s, "0")
	if s == "" {
		return "0", exp.SetInt64(0)
	}
	digits := strings.TrimRight(s, "0")
	scale += len(s) - len(digits)
	if negative {
		digits = "-" + digits
	}
	return digits, exp.Add(exp, big.NewInt(int64(scale)))
}
