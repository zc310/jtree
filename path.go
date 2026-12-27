package jtree

import (
	"fmt"
	"strconv"
	"unicode/utf8"
)

type pathPart struct {
	key         string
	index       int
	isIndex     bool
	appendAtEnd bool
}

func appendPathIndex(path []byte, index int) []byte {
	path = strconv.AppendInt(append(path, '['), int64(index), 10)
	return append(path, ']')
}

// Path is an immutable, reusable JSON path. Its zero value selects the root.
// A Path can be shared by goroutines; concurrent mutation of a Value still
// requires synchronization.
type Path struct {
	parts []pathPart
}

// CompilePath parses a path once for repeated use with different values.
// Negative indexes are resolved against the current array on each use.
func CompilePath(path string) (Path, error) {
	var inline [8]pathPart
	parts, err := parsePath(path, inline[:0])
	if err != nil {
		return Path{}, err
	}
	return Path{parts: append([]pathPart(nil), parts...)}, nil
}

// MustCompilePath is like [CompilePath] but panics on invalid syntax.
// It is intended for initializing fixed paths.
func MustCompilePath(path string) Path {
	p, err := CompilePath(path)
	if err != nil {
		panic(err)
	}
	return p
}

// Get looks up p in v using [Value.Get] semantics.
func (p Path) Get(v *Value) (*Value, bool, error) {
	if v == nil {
		return nil, false, ErrNilValue
	}
	return resolveParts(v, p.parts)
}

// Append adds values to the array at p, creating it if missing. All values
// are converted before modifying the array.
func (p Path) Append(v *Value, values ...any) error {
	return p.insertAt(v, pathPart{isIndex: true, appendAtEnd: true}, values)
}

// Insert inserts values before the array element selected by path, shifting
// later elements right. An index equal to the array length appends. Negative
// indexes count from the end. Missing arrays can be created at index zero.
func (v *Value) Insert(path string, values ...any) error {
	if v == nil {
		return ErrNilValue
	}
	var inline [8]pathPart
	parts, err := parsePath(path, inline[:0])
	if err != nil {
		return err
	}
	return Path{parts: parts}.Insert(v, values...)
}

func (p Path) checkInsert() error {
	if len(p.parts) == 0 || !p.parts[len(p.parts)-1].isIndex {
		return fmt.Errorf("%w: insert path must end with an array index", ErrInvalidPath)
	}
	return nil
}

// Insert applies [Value.Insert] using a compiled path.
func (p Path) Insert(v *Value, values ...any) error {
	if v == nil {
		return ErrNilValue
	}
	if err := p.checkInsert(); err != nil {
		return err
	}
	last := len(p.parts) - 1
	parent := Path{parts: p.parts[:last]}
	return parent.insertAt(v, p.parts[last], values)
}

func (p Path) insertAt(v *Value, position pathPart, values []any) error {
	// Reject an incompatible target before invoking user marshalers.
	if arr, found, err := p.Get(v); err != nil {
		return err
	} else if found && arr.kind != KindArray {
		return arr.require(KindArray)
	}
	var inline [4]*Value
	items := inline[:0]
	for _, value := range values {
		item, err := New(value)
		if err != nil {
			return err
		}
		items = append(items, item)
	}
	// A marshaler may have replaced the target or changed an array length.
	arr, found, err := p.Get(v)
	if err != nil {
		return err
	}
	if !found {
		if position.index != 0 {
			return fmt.Errorf("%w: index %d, length 0", ErrIndexOutOfRange, position.index)
		}
		arr = NewArray()
		arr.data = items
		return p.setItem(v, arr)
	}
	if err := arr.require(KindArray); err != nil {
		return err
	}
	data := arr.data.([]*Value)
	index := len(data)
	if !position.appendAtEnd {
		index = pathIndex(position.index, len(data))
		if index < 0 || index > len(data) {
			return fmt.Errorf("%w: index %d, length %d", ErrIndexOutOfRange, position.index, len(data))
		}
	}
	arr.insertItems(index, items)
	return nil
}

func (arr *Value) insertItems(index int, items []*Value) {
	data := arr.data.([]*Value)
	if len(items) > 0 {
		expanded := append(data, items...)
		if index < len(data) {
			copy(expanded[index+len(items):], expanded[index:len(data)])
			copy(expanded[index:], items)
		}
		arr.data = expanded
	}
}

func pathIndex(index, length int) int {
	if index < 0 {
		return length + index
	}
	return index
}

// Get looks up a path. Missing fields or array elements return
// (nil, false, nil), while JSON null returns a Value and true.
// The empty path refers to v itself. Negative array indexes count from the
// end, so [-1] selects the last element.
func (v *Value) Get(path string) (*Value, bool, error) {
	if v == nil {
		return nil, false, ErrNilValue
	}
	cursor := pathCursor{node: v}
	_, err := scanPath(path, nil, &cursor)
	if err != nil {
		return nil, false, err
	}
	return cursor.node, cursor.node != nil, cursor.err
}

type pathCursor struct {
	node    *Value
	segment int
	err     error
}

func (c *pathCursor) advance(part pathPart) {
	c.segment++
	if !part.isIndex && c.node.kind == KindObject {
		c.node, _ = c.node.lookup(part.key)
		return
	}
	if part.isIndex {
		if part.index < 0 && c.node.kind == KindArray {
			part.index = pathIndex(part.index, len(c.node.data.([]*Value)))
		}
		c.node, _, c.err = c.node.At(part.index)
	} else {
		c.node, _, c.err = c.node.Lookup(part.key)
	}
	if c.err != nil {
		c.err = fmt.Errorf("jtree: path segment %d: %w", c.segment, c.err)
	}
}

func resolveParts(v *Value, parts []pathPart) (*Value, bool, error) {
	cursor := pathCursor{node: v}
	for _, part := range parts {
		cursor.advance(part)
		if cursor.node == nil {
			return nil, false, cursor.err
		}
	}
	return cursor.node, true, nil
}

// GetOrSet returns the existing node, including JSON null, or stores a copy
// of value using [Value.Set] rules and returns the newly stored node.
func (v *Value) GetOrSet(path string, value any) (*Value, error) {
	if v == nil {
		return nil, ErrNilValue
	}
	var inline [8]pathPart
	parts, err := parsePath(path, inline[:0])
	if err != nil {
		return nil, err
	}
	p := Path{parts: parts}
	if node, ok, err := p.Get(v); err != nil || ok {
		return node, err
	}
	item, err := New(value)
	if err != nil {
		return nil, err
	}
	// A custom marshaler may have populated the path during conversion.
	if node, ok, err := p.Get(v); err != nil || ok {
		return node, err
	}
	if err := p.setItem(v, item); err != nil {
		return nil, err
	}
	return item, nil
}

// Increment adds delta to an integer and returns the new value. Missing
// paths start at zero and follow [Value.Set] rules. Invalid operands and
// int64 overflow leave the tree unchanged.
func (v *Value) Increment(path string, delta int64) (int64, error) {
	node, found, err := v.Get(path)
	if err != nil {
		return 0, err
	}
	if !found {
		if err := v.Set(path, delta); err != nil {
			return 0, err
		}
		return delta, nil
	}
	old, err := node.Int64()
	if err != nil {
		return 0, err
	}
	next := old + delta
	if (delta > 0 && next < old) || (delta < 0 && next > old) {
		return 0, fmt.Errorf("jtree: increment %q: %w", path, strconv.ErrRange)
	}
	node.text = strconv.FormatInt(next, 10)
	node.borrowed = false
	return next, nil
}

// Set assigns a JSON-convertible value at path. Missing intermediate objects
// and arrays are created. An array index can address an existing element or
// equal its length to append; gaps are not permitted. Negative indexes
// count from the end and must select an existing element.
//
// The empty path replaces v itself. The supplied value is copied, and errors
// leave the tree unchanged.
func (v *Value) Set(path string, value any) error {
	if v == nil {
		return ErrNilValue
	}
	var inline [8]pathPart
	parts, err := parsePath(path, inline[:0])
	if err != nil {
		return err
	}
	return Path{parts: parts}.Set(v, value)
}

// Set assigns value at p using [Value.Set] semantics.
func (p Path) Set(v *Value, value any) error {
	if v == nil {
		return ErrNilValue
	}
	item, err := New(value)
	if err != nil {
		return err
	}
	return p.setItem(v, item)
}

func (p Path) setItem(v, item *Value) error {
	parts := p.parts
	// A custom json.Marshaler can have side effects, so validate against the
	// current tree after conversion and immediately before applying changes.
	if err := validateSet(v, parts); err != nil {
		return err
	}
	if len(parts) == 0 {
		*v = *item
		return nil
	}

	current := v
	for i, part := range parts {
		last := i == len(parts)-1
		if part.isIndex {
			arr := current.data.([]*Value)
			part.index = pathIndex(part.index, len(arr))
			if last {
				if part.index == len(arr) {
					current.data = append(arr, item)
				} else {
					arr[part.index] = item
				}
				return nil
			}
			if part.index == len(arr) {
				child := containerFor(parts[i+1])
				current.data = append(arr, child)
				current = child
			} else {
				current = arr[part.index]
			}
			continue
		}

		if last {
			current.mutableObject()[part.key] = item
			return nil
		}
		child, found := current.lookup(part.key)
		if !found {
			child = containerFor(parts[i+1])
			current.mutableObject()[part.key] = child
		}
		current = child
	}
	return nil
}

// validateSet checks the full path before any intermediate nodes are created.
// A nil current node represents a container that will be created during Set.
func validateSet(v *Value, parts []pathPart) error {
	current := v
	for i, part := range parts {
		if current == nil {
			if part.isIndex && part.index != 0 {
				return fmt.Errorf("%w at path segment %d: index %d, length 0", ErrIndexOutOfRange, i+1, part.index)
			}
			continue
		}
		if part.isIndex {
			if err := current.require(KindArray); err != nil {
				return fmt.Errorf("jtree: path segment %d: %w", i+1, err)
			}
			arr := current.data.([]*Value)
			index := pathIndex(part.index, len(arr))
			if index < 0 || index > len(arr) {
				return fmt.Errorf("%w at path segment %d: index %d, length %d", ErrIndexOutOfRange, i+1, part.index, len(arr))
			}
			if index == len(arr) {
				current = nil
			} else {
				current = arr[index]
			}
		} else {
			if err := current.require(KindObject); err != nil {
				return fmt.Errorf("jtree: path segment %d: %w", i+1, err)
			}
			current, _ = current.lookup(part.key)
		}
	}
	return nil
}

func containerFor(part pathPart) *Value {
	if part.isIndex {
		return NewArray()
	}
	return NewObject()
}

// Delete removes a field or array element and reports whether it existed.
// Negative array indexes count from the end, starting at [-1].
// Removing an array element shifts later elements to the left. The empty path
// cannot be deleted; use Set("", nil) to replace the root with JSON null.
func (v *Value) Delete(path string) (bool, error) {
	if v == nil {
		return false, ErrNilValue
	}
	var inline [8]pathPart
	parts, err := parsePath(path, inline[:0])
	if err != nil {
		return false, err
	}
	return Path{parts: parts}.Delete(v)
}

// Delete removes p from v and reports whether it existed, like [Value.Delete].
func (p Path) Delete(v *Value) (bool, error) {
	if v == nil {
		return false, ErrNilValue
	}
	parts := p.parts
	if len(parts) == 0 {
		return false, fmt.Errorf("%w: cannot delete the root", ErrInvalidPath)
	}
	parent, found, err := resolveParts(v, parts[:len(parts)-1])
	if err != nil || !found {
		return false, err
	}
	last := parts[len(parts)-1]
	if last.isIndex {
		if err := parent.require(KindArray); err != nil {
			return false, err
		}
		arr := parent.data.([]*Value)
		last.index = pathIndex(last.index, len(arr))
		if last.index < 0 || last.index >= len(arr) {
			return false, nil
		}
		copy(arr[last.index:], arr[last.index+1:])
		arr[len(arr)-1] = nil
		parent.data = arr[:len(arr)-1]
		return true, nil
	}
	if err := parent.require(KindObject); err != nil {
		return false, err
	}
	if _, found := parent.lookup(last.key); !found {
		return false, nil
	}
	delete(parent.mutableObject(), last.key)
	return true, nil
}

// Paths contain bare keys separated by dots, signed array indexes in
// brackets, and JSON-quoted keys in brackets, e.g. a[0]["key.with.dots"].
func parsePath(path string, parts []pathPart) ([]pathPart, error) {
	return scanPath(path, parts, nil)
}

// Collect parts for reuse or resolve them immediately. Keep scanning after
// a missing node or type mismatch so syntax errors always take precedence.
func scanPath(path string, parts []pathPart, cursor *pathCursor) ([]pathPart, error) {
	if !utf8.ValidString(path) {
		return nil, fmt.Errorf("%w: path is not valid UTF-8", ErrInvalidPath)
	}
	if path == "" {
		return parts, nil
	}
	i := 0
	for {
		var part pathPart
		if path[i] == '[' {
			var err error
			part, i, err = parseBracket(path, i)
			if err != nil {
				return nil, err
			}
		} else {
			start := i
			for i < len(path) && path[i] != '.' && path[i] != '[' && path[i] != ']' {
				i++
			}
			if i == start {
				return nil, pathError(path, i)
			}
			part.key = path[start:i]
		}
		if cursor == nil {
			parts = append(parts, part)
		} else if cursor.node != nil {
			cursor.advance(part)
		}
		if i == len(path) {
			return parts, nil
		}
		switch path[i] {
		case '[':
			// A bracket can follow either a key or another bracket.
		case '.':
			i++
			if i == len(path) || path[i] == '.' || path[i] == '[' || path[i] == ']' {
				return nil, pathError(path, i)
			}
		default:
			return nil, pathError(path, i)
		}
	}
}

func parseBracket(path string, start int) (pathPart, int, error) {
	i := start + 1
	if i >= len(path) {
		return pathPart{}, 0, pathError(path, start)
	}
	if isJSONDigit(path[i]) && i+1 < len(path) && path[i+1] == ']' {
		return pathPart{index: int(path[i] - '0'), isIndex: true}, i + 2, nil
	}
	if path[i] == '"' {
		p := jsonParser{data: path, pos: i}
		key, err := p.parseString()
		if err != nil {
			return pathPart{}, 0, fmt.Errorf("%w at byte %d: %v", ErrInvalidPath, start, err)
		}
		i = p.pos
		if i >= len(path) || path[i] != ']' {
			return pathPart{}, 0, pathError(path, i)
		}
		return pathPart{key: key}, i + 1, nil
	}
	numberStart := i
	if path[i] == '-' {
		i++
	}
	digits := i
	for i < len(path) && path[i] >= '0' && path[i] <= '9' {
		i++
	}
	if i == digits || i >= len(path) || path[i] != ']' {
		return pathPart{}, 0, pathError(path, i)
	}
	index, err := strconv.Atoi(path[numberStart:i])
	if index == 0 && path[numberStart] == '-' {
		return pathPart{}, 0, pathError(path, start)
	}
	if err != nil {
		return pathPart{}, 0, fmt.Errorf("%w at byte %d: array index is too large", ErrInvalidPath, numberStart)
	}
	return pathPart{index: index, isIndex: true}, i + 1, nil
}

func pathError(path string, offset int) error {
	return fmt.Errorf("%w at byte %d in %q", ErrInvalidPath, offset, path)
}
