package jtree

import "fmt"

// Diff returns ordered changes that transform before into after using [Edit].
// It ignores whitespace, object order and string escape spelling. Number
// spelling is significant. Arrays with different lengths retain matching
// prefixes and suffixes. The changes need not be minimal.
func Diff(before, after string) ([]Change, error) {
	left, right, err := parseDiffInputs(before, after)
	if err != nil {
		return nil, err
	}
	// Parsed trees are acyclic and private to this call.
	return diffTrees(left, right, false), nil
}

func parseDiffInputs(before, after string) (*Value, *Value, error) {
	left, err := Parse(before)
	if err != nil {
		return nil, nil, fmt.Errorf("jtree: diff source: %w", err)
	}
	right, err := Parse(after)
	if err != nil {
		return nil, nil, fmt.Errorf("jtree: diff target: %w", err)
	}
	return left, right, nil
}

// DiffBytes is like [Diff]. The caller may reuse both inputs after it returns.
func DiffBytes(before, after []byte) ([]Change, error) {
	return Diff(string(before), string(after))
}

// Diff compares v with target using [Diff] rules. The changes are independent
// of both trees, including trees borrowed from a reusable [Parser].
func (v *Value) Diff(target *Value) ([]Change, error) {
	if err := validateDiffInputs(v, target); err != nil {
		return nil, err
	}
	return diffTrees(v, target, true), nil
}

func validateDiffInputs(v, target *Value) error {
	if v == nil || target == nil {
		return ErrNilValue
	}
	visited := make(map[*Value]bool)
	if err := validateAcyclic(v, visited); err != nil {
		return err
	}
	return validateAcyclic(target, visited)
}

type differ struct {
	changes  []Change
	snapshot bool
	patch    *patchWriter
}

func diffTrees(left, right *Value, snapshot bool) []Change {
	d := differ{snapshot: snapshot}
	var buf [128]byte
	d.compare(buf[:0], left, right)
	return d.changes
}

func (d *differ) value(v *Value) *Value {
	if d.snapshot {
		return v.Clone()
	}
	return v
}

func (d *differ) compare(path []byte, left, right *Value) {
	if left == right {
		return
	}
	if left.kind == right.kind {
		switch left.kind {
		case KindObject:
			d.object(path, left, right)
			return
		case KindArray:
			d.array(path, left.data.([]*Value), right.data.([]*Value))
			return
		default:
			if left.text == right.text && left.boolean == right.boolean {
				return
			}
		}
	}
	d.set(path, right, false)
}

func (d *differ) set(path []byte, value *Value, added bool) {
	if d.patch != nil {
		op := "replace"
		if added {
			op = "add"
		}
		d.patch.write(op, path, value)
		return
	}
	d.changes = append(d.changes, WithSet(string(path), d.value(value)))
}

func (d *differ) remove(path []byte) {
	if d.patch != nil {
		d.patch.write("remove", path, nil)
		return
	}
	d.changes = append(d.changes, WithDelete(string(path)))
}

func (d *differ) key(path []byte, key string) []byte {
	if d.patch != nil {
		return appendPointerKey(path, key)
	}
	return appendPathKey(path, key)
}

func (d *differ) object(path []byte, left, right *Value) {
	// Both values are objects. Merge their sorted keys in lexical order.
	a, _ := left.Keys()
	b, _ := right.Keys()
	for len(a) > 0 || len(b) > 0 {
		switch {
		case len(b) == 0 || len(a) > 0 && a[0] < b[0]:
			d.remove(d.key(path, a[0]))
			a = a[1:]
		case len(a) == 0 || b[0] < a[0]:
			child, _ := right.lookup(b[0])
			d.set(d.key(path, b[0]), child, true)
			b = b[1:]
		default:
			old, _ := left.lookup(a[0])
			next, _ := right.lookup(b[0])
			d.compare(d.key(path, a[0]), old, next)
			a, b = a[1:], b[1:]
		}
	}
}

func (d *differ) index(path []byte, i int) []byte {
	if d.patch != nil {
		return pointerAt(path, i)
	}
	return appendPathIndex(path, i)
}

func (d *differ) array(path []byte, left, right []*Value) {
	// Prefer a common prefix when repeated values make the insertion
	// ambiguous. Never let the suffix overlap that prefix.
	start, a, b := 0, len(left), len(right)
	if a != b {
		for start < minInt(a, b) && equalJSON(left[start], right[start]) {
			start++
		}
		for a > start && b > start && equalJSON(left[a-1], right[b-1]) {
			a--
			b--
		}
	}
	for i := start; i < minInt(a, b); i++ {
		if left[i].kind != KindObject && left[i].kind != KindArray && equalJSON(left[i], right[i]) {
			continue
		}
		d.compare(d.index(path, i), left[i], right[i])
	}
	// Delete from the end so earlier indexes stay valid.
	for i := a - 1; i >= b; i-- {
		d.remove(d.index(path, i))
	}
	if b <= a {
		return
	}
	// JSON Patch adds one value per operation. Edit can insert the entire
	// run at once, moving the unchanged suffix only once.
	if d.patch != nil {
		for i := a; i < b; i++ {
			if b == len(right) {
				d.set(append(path, '/', '-'), right[i], true)
			} else {
				d.set(pointerAt(path, i), right[i], true)
			}
		}
		return
	}
	extra := make([]any, b-a)
	for i, child := range right[a:b] {
		extra[i] = d.value(child)
	}
	op := editAppend
	if b < len(right) {
		op = editInsert
		path = appendPathIndex(path, a)
	}
	d.changes = append(d.changes, Change{op: op, path: string(path), values: extra})
}
