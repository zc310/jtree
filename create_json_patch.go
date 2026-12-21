package jtree

import (
	"fmt"
	"strconv"
)

// CreatePatch generates a compact RFC 6902 operation array for [ApplyPatch].
// It uses add, remove and replace, preserving explicit nulls and number
// spelling. Equal documents produce []. The patch need not be minimal.
func CreatePatch(before, after string) (string, error) {
	out, err := createJSONPatch(before, after)
	return string(out), err
}

// CreatePatchBytes is like [CreatePatch] but returns independent bytes or
// nil on error. Neither input is modified.
func CreatePatchBytes(before, after []byte) ([]byte, error) {
	return createJSONPatch(string(before), string(after))
}

func createJSONPatch(before, after string) ([]byte, error) {
	left, right, err := parseDiffInputs(before, after)
	if err != nil {
		return nil, err
	}
	return encodePatch(left, right)
}

// CreatePatch returns the encoded JSON Patch transforming v into target.
// The result can be passed directly to [Value.ApplyPatch].
func (v *Value) CreatePatch(target *Value) (string, error) {
	if err := validateDiffInputs(v, target); err != nil {
		return "", err
	}
	out, err := encodePatch(v, target)
	return string(out), err
}

type patchWriter struct {
	out []byte
	err error
}

func encodePatch(left, right *Value) ([]byte, error) {
	w := patchWriter{out: []byte{'['}}
	d := differ{patch: &w}
	var buf [128]byte
	d.compare(buf[:0], left, right)
	if w.err != nil {
		return nil, w.err
	}
	return append(w.out, ']'), nil
}

func (w *patchWriter) write(op string, path []byte, value *Value) {
	if w.err != nil {
		return
	}
	if len(w.out) > 1 {
		w.out = append(w.out, ',')
	}
	w.out = append(w.out, `{"op":"`...)
	w.out = append(w.out, op...)
	w.out = append(w.out, `","path":`...)
	w.out = appendJSONString(w.out, string(path))
	if value != nil {
		// The operation array and operation object add two levels.
		if !fitsPatchDepth(value, 2) {
			w.err = fmt.Errorf("jtree: patch value at %q exceeds nesting depth %d", path, jsonMaxNestingDepth)
			return
		}
		w.out = append(w.out, `,"value":`...)
		w.out, w.err = appendJSONValue(w.out, value, nil, 2)
	}
	w.out = append(w.out, '}')
}

func pointerAt(path []byte, index int) []byte {
	return strconv.AppendInt(append(path, '/'), int64(index), 10)
}

func (d *differ) patchArray(path []byte, left, right []*Value) {
	// Trim a common suffix only when indexes shift. Compare the rest in
	// order so equal-length arrays never need a second traversal.
	a, b := len(left), len(right)
	if a != b {
		for a > 0 && b > 0 && equalJSON(left[a-1], right[b-1]) {
			a--
			b--
		}
	}
	for i := 0; i < minInt(a, b); i++ {
		d.compare(pointerAt(path, i), left[i], right[i])
	}
	for i := a - 1; i >= b; i-- {
		d.remove(pointerAt(path, i))
	}
	for i := a; i < b; i++ {
		var dst []byte
		if b == len(right) {
			dst = append(path, '/', '-')
		} else {
			dst = pointerAt(path, i)
		}
		d.set(dst, right[i], true)
	}
}
