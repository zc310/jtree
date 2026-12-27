package jtree

import "sort"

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
	return diffTrees(nil, left, right, false), nil
}

func parseDiffInputs(before, after string) (*Value, *Value, error) {
	return parsePair(nil, before, after, "diff source", "diff target")
}

func (p *Parser) parseDiffBytes(before, after []byte) (*Value, *Value, error) {
	a, b := p.copyPair(before, after)
	return parsePair(p, a, b, "diff source", "diff target")
}

// DiffBytes is like [Diff]. The caller may reuse both inputs after it returns.
func DiffBytes(before, after []byte) ([]Change, error) {
	return Diff(string(before), string(after))
}

// DiffBytesInto compares two complete documents like [DiffBytes], reusing p
// and replacing dst's contents. Use the returned slice; it may have grown.
// Changes survive reuse of p and both input buffers. Copy the slice before
// reusing dst to retain an earlier result. Unused entries through cap(dst)
// are cleared on success. On error dst is unchanged.
func (p *Parser) DiffBytesInto(dst []Change, before, after []byte) ([]Change, error) {
	left, right, err := p.parseDiffBytes(before, after)
	if err != nil {
		return nil, err
	}
	changes := diffTrees(dst[:0], left, right, true)
	// A shorter result must not keep old replacement subtrees alive.
	dst = dst[:cap(dst)]
	for i := len(changes); i < len(dst); i++ {
		dst[i] = Change{}
	}
	return changes, nil
}

// Diff compares v with target using [Diff] rules. The changes are independent
// of both trees, including trees borrowed from a reusable [Parser].
func (v *Value) Diff(target *Value) ([]Change, error) {
	if err := validateDiffInputs(v, target); err != nil {
		return nil, err
	}
	return diffTrees(nil, v, target, true), nil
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

func diffTrees(dst []Change, left, right *Value, snapshot bool) []Change {
	d := differ{changes: dst, snapshot: snapshot}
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

// sortedMembers borrows compact fields directly. Map-backed objects only
// need a sorted key list. Keys may refer to a reusable parser's input.
type sortedMembers struct {
	compact fields
	keys    []string
	object  map[string]*Value
}

func membersOf(v *Value) sortedMembers {
	if v == nil {
		return sortedMembers{}
	}
	if f, ok := v.data.(*fields); ok {
		return sortedMembers{compact: *f}
	}
	obj := v.data.(map[string]*Value)
	keys := make([]string, 0, len(obj))
	for key := range obj {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return sortedMembers{keys: keys, object: obj}
}

func (m *sortedMembers) next() (field, bool) {
	if len(m.compact) != 0 {
		f := m.compact[0]
		m.compact = m.compact[1:]
		return f, true
	}
	if len(m.keys) != 0 {
		key := m.keys[0]
		m.keys = m.keys[1:]
		return field{key, m.object[key]}, true
	}
	return field{}, false
}

// Visit potentially different members in lexical order. A nil side denotes
// an absent member; explicit JSON null is a non-nil Value.
func compareMembers(left, right *Value, visit func(string, *Value, *Value) error) error {
	if left != nil && right != nil {
		a, aMap := left.data.(map[string]*Value)
		b, bMap := right.data.(map[string]*Value)
		if aMap && bMap {
			// Only sort candidates. Use the right key for shared members
			// because merge patches copy keys according to their owner.
			var inline [8]string
			keys := inline[:0]
			for key, next := range b {
				if !sameSmallValue(a[key], next, 2) {
					keys = append(keys, key)
				}
			}
			for key := range a {
				if _, ok := b[key]; !ok {
					keys = append(keys, key)
				}
			}
			sort.Strings(keys)
			for _, key := range keys {
				if err := visit(key, a[key], b[key]); err != nil {
					return err
				}
			}
			return nil
		}
	}
	a, b := membersOf(left), membersOf(right)
	x, hasX := a.next()
	y, hasY := b.next()
	for hasX || hasY {
		var err error
		switch {
		case !hasY || hasX && x.key < y.key:
			err = visit(x.key, x.value, nil)
			x, hasX = a.next()
		case !hasX || y.key < x.key:
			err = visit(y.key, nil, y.value)
			y, hasY = b.next()
		default:
			// Skip unchanged leaves before building paths. Matching keys
			// come from the right tree so patches can track their owner.
			l, r := x.value, y.value
			if l.kind == KindObject || l.kind == KindArray || l.kind != r.kind ||
				l.text != r.text || l.boolean != r.boolean {
				err = visit(y.key, l, r)
			}
			x, hasX = a.next()
			y, hasY = b.next()
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Bound the lookahead so a deep change doesn't trigger repeated full walks.
func sameSmallValue(a, b *Value, depth int) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.kind != b.kind || a.kind == KindArray {
		return false
	}
	if a.kind != KindObject {
		return a.text == b.text && a.boolean == b.boolean
	}
	x, _ := a.data.(*fields)
	y, _ := b.data.(*fields)
	if depth == 0 || x == nil || y == nil || len(*x) != len(*y) {
		return false
	}
	for i, f := range *x {
		g := (*y)[i]
		if f.key != g.key || !sameSmallValue(f.value, g.value, depth-1) {
			return false
		}
	}
	return true
}

func (d *differ) object(path []byte, left, right *Value) {
	compareMembers(left, right, func(key string, old, next *Value) error {
		child := d.key(path, key)
		switch {
		case next == nil:
			d.remove(child)
		case old == nil:
			d.set(child, next, true)
		default:
			d.compare(child, old, next)
		}
		return nil
	})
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
