package jtree

import (
	"errors"
	"fmt"
)

// ErrUnrepresentablePatch means an RFC 7396 patch would need to create
// an explicit null object member. Use [Diff] and [Edit] for that change.
var ErrUnrepresentablePatch = errors.New("jtree: merge patch cannot set an object member to null")

// CreateMergePatch returns a compact RFC 7396 patch transforming before into
// after, or "" on error. Arrays and non-object roots are replaced in full.
// As in [Diff], number spelling is significant.
func CreateMergePatch(before, after string) (string, error) {
	out, err := createPatchJSON(before, after)
	return string(out), err
}

// CreateMergePatchBytes is like [CreateMergePatch] but returns an independent
// byte slice or nil on error. Neither input is modified.
func CreateMergePatchBytes(before, after []byte) ([]byte, error) {
	return createPatchJSON(string(before), string(after))
}

func createPatchJSON(before, after string) ([]byte, error) {
	left, right, err := parseDiffInputs(before, after)
	if err != nil {
		return nil, err
	}
	patch, err := buildMergePatch(left, right)
	if err != nil {
		return nil, err
	}
	return patch.MarshalTo(nil)
}

// CreateMergePatch returns an independent patch for [Value.MergePatch].
// It returns [ErrUnrepresentablePatch] wrapped with the offending path if
// an object member would need to be added or changed to null.
func (v *Value) CreateMergePatch(target *Value) (*Value, error) {
	if err := validateDiffInputs(v, target); err != nil {
		return nil, err
	}
	patch, err := buildMergePatch(v, target)
	if err != nil {
		return nil, err
	}
	return patch.Clone(), nil
}

// The internal patch may reference unchanged storage in the target.
func buildMergePatch(left, right *Value) (*Value, error) {
	if right.kind != KindObject {
		// Even for identical scalars or arrays, {} would change the type.
		return right, nil
	}
	var buf [128]byte
	patch, err := objectPatch(buf[:0], left, right)
	if err == nil && patch == nil {
		return NewObject(), nil
	}
	return patch, err
}

// A nil patch means the member can be omitted. An empty object patch is
// required when creating an object or replacing a non-object with one.
func objectPatch(path []byte, left, right *Value) (*Value, error) {
	var changes map[string]*Value
	if left == nil || left.kind != KindObject {
		left = nil
		changes = make(map[string]*Value)
	} else {
		keys, _ := left.Keys()
		for _, key := range keys {
			if _, found := right.lookup(key); !found {
				if changes == nil {
					changes = make(map[string]*Value)
				}
				changes[key] = &Value{}
			}
		}
	}
	keys, _ := right.Keys()
	for _, key := range keys {
		next, _ := right.lookup(key)
		var old *Value
		if left != nil {
			old, _ = left.lookup(key)
		}
		if next.kind == KindObject {
			child, err := objectPatch(appendPathKey(path, key), old, next)
			if err != nil {
				return nil, err
			}
			if child == nil {
				continue
			}
			next = child
		} else if equalJSON(old, next) {
			continue
		} else if next.kind == KindNull {
			return nil, fmt.Errorf("%w at %s", ErrUnrepresentablePatch, appendPathKey(path, key))
		}
		if changes == nil {
			changes = make(map[string]*Value)
		}
		changes[key] = next
	}
	if changes == nil {
		return nil, nil
	}
	return &Value{kind: KindObject, data: changes}, nil
}

// Compare JSON values without normalizing number spelling.
func equalJSON(a, b *Value) bool {
	return compareJSON(a, b, false)
}

func compareJSON(a, b *Value, numeric bool) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.kind != b.kind {
		return false
	}
	switch a.kind {
	case KindArray:
		x, y := a.data.([]*Value), b.data.([]*Value)
		if len(x) != len(y) {
			return false
		}
		for i, child := range x {
			if !compareJSON(child, y[i], numeric) {
				return false
			}
		}
	case KindObject:
		na, _ := a.Len()
		nb, _ := b.Len()
		if na != nb {
			return false
		}
		// Compact fields are already sorted. If either side is a map,
		// iterate the other side and look up each key without sorting.
		am, aMap := a.data.(map[string]*Value)
		bm, bMap := b.data.(map[string]*Value)
		if aMap && bMap {
			for key, child := range am {
				if other, ok := bm[key]; !ok || !compareJSON(child, other, numeric) {
					return false
				}
			}
			return true
		}
		if aMap {
			a, b = b, a
			bm, bMap = am, true
		}
		x := *a.data.(*fields)
		if bMap {
			for _, entry := range x {
				if other, ok := bm[entry.key]; !ok || !compareJSON(entry.value, other, numeric) {
					return false
				}
			}
			return true
		}
		y := *b.data.(*fields)
		for i, entry := range x {
			if entry.key != y[i].key || !compareJSON(entry.value, y[i].value, numeric) {
				return false
			}
		}
	default:
		if numeric && a.kind == KindNumber {
			return equalNumbers(a.text, b.text)
		}
		return a.text == b.text && a.boolean == b.boolean
	}
	return true
}
