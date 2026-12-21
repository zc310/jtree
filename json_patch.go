package jtree

import (
	"errors"
	"fmt"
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

// Operations share one parser and its value arena. Control strings can
// reference the input directly; only "value" needs a subtree.
type patchReader struct{ jsonParser }

func (r *patchReader) take(c byte) bool {
	r.skipSpace()
	if r.pos == len(r.data) || r.data[r.pos] != c {
		return false
	}
	r.pos++
	return true
}

func (r *patchReader) skipMember() error {
	scan := editScanner{jsonParser: jsonParser{data: r.data, pos: r.pos}}
	if scan.scan(nil, 2) {
		r.pos = scan.pos
		return nil
	}
	// Preserve the parser's Unicode handling and syntax diagnostics.
	_, err := r.parseValue(2)
	return err
}

func (r *patchReader) readControl(key string, dst *string, seen *bool) error {
	if *seen {
		return fmt.Errorf("duplicate %q", key)
	}
	if r.pos == len(r.data) || r.data[r.pos] != '"' {
		return fmt.Errorf("expected string member %q", key)
	}
	*seen = true
	text, err := r.parseString()
	*dst = text
	return err
}

func (r *patchReader) readOperation() (patchOperation, error) {
	var op patchOperation
	if !r.take('{') {
		return op, r.errorf("expected operation object")
	}
	var seenOp, seenPath, seenFrom, ignoredFrom, seenValue bool
	for {
		r.skipSpace()
		if r.pos == len(r.data) || r.data[r.pos] != '"' {
			return op, r.errorf("expected operation member name")
		}
		key, err := r.parseString()
		if err != nil {
			return op, err
		}
		if !r.take(':') {
			return op, r.errorf("expected colon after %q", key)
		}
		r.skipSpace()
		switch key {
		case "op":
			err = r.readControl(key, &op.op, &seenOp)
		case "path":
			err = r.readControl(key, &op.path, &seenPath)
		case "from":
			// Only copy and move require a string here. The operation
			// name can appear later, so defer that check until then.
			if !seenFrom && r.pos < len(r.data) && r.data[r.pos] != '"' {
				seenFrom, ignoredFrom = true, true
				err = r.skipMember()
			} else {
				err = r.readControl(key, &op.from, &seenFrom)
			}
		case "value":
			if seenValue {
				return op, errors.New(`duplicate "value"`)
			}
			seenValue = true
			if op.op == "remove" || op.op == "move" || op.op == "copy" {
				err = r.skipMember()
			} else {
				// Most patch bytes describe control members, not values.
				// Start with a small arena, growing normally for large trees.
				if r.free == nil {
					r.free = make([]Value, minInt(8, 1+len(r.data)/64))
				}
				op.value, err = r.parseValue(2)
			}
		default:
			err = r.skipMember()
		}
		if err != nil {
			return op, err
		}
		if r.take('}') {
			break
		}
		if !r.take(',') {
			return op, r.errorf("expected comma or end of operation")
		}
	}
	if !seenOp || !seenPath {
		return op, errors.New("operation requires op and path")
	}
	switch op.op {
	case "add", "replace", "test":
		if op.value == nil {
			return op, errors.New("missing value")
		}
	case "copy", "move":
		if !seenFrom || ignoredFrom {
			return op, errors.New(`expected string member "from"`)
		}
		op.value = nil
	case "remove":
		op.value = nil
	default:
		return op, fmt.Errorf("unknown operation %q", op.op)
	}
	return op, nil
}

func runPatch(root *Value, patch string) error {
	budget := patchCopyBudget
	return decodePatch(patch, func(op patchOperation) error {
		return op.apply(root, &budget)
	})
}

func decodePatch(patch string, visit func(patchOperation) error) error {
	r := patchReader{jsonParser{data: patch}}
	if !r.take('[') {
		return fmt.Errorf("%w: expected JSON patch array", ErrTypeMismatch)
	}
	for i := 0; !r.take(']'); i++ {
		if i > 0 && !r.take(',') {
			return r.errorf("expected comma or end of patch")
		}
		op, err := r.readOperation()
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
	r.skipSpace()
	if r.pos != len(r.data) {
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
