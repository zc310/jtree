package jtree

import (
	"errors"
	"fmt"
	"unicode/utf8"
)

// ErrKeyExists indicates that renaming a field would overwrite another field.
var ErrKeyExists = errors.New("jtree: key already exists")

// Rename renames the object field at path and returns compact JSON. newKey
// is a literal key in the same object. See [Value.Rename] for conflict rules.
func Rename(text, path, newKey string) (string, error) {
	out, err := editDocument(text, path, editRename, newKey, nil)
	return string(out), err
}

// RenameBytes is like [Rename] but returns an independent slice or nil on error.
func RenameBytes(data []byte, path, newKey string) ([]byte, error) {
	return editDocument(readOnlyString(data), path, editRename, newKey, nil)
}

// WithRename renames a field as part of an [Edit].
func WithRename(path, newKey string) Change {
	return Change{op: editRename, path: path, newKey: newKey}
}

// Rename changes the name of an object field without copying its value.
// It returns false and no error for a missing field or an unchanged name.
// A conflicting name returns [ErrKeyExists]. The new key must be valid UTF-8.
func (v *Value) Rename(path, newKey string) (bool, error) {
	if v == nil {
		return false, ErrNilValue
	}
	var inline [8]pathPart
	parts, err := parsePath(path, inline[:0])
	if err != nil {
		return false, err
	}
	return Path{parts: parts}.Rename(v, newKey)
}

func (p Path) checkRename(newKey string) error {
	if len(p.parts) == 0 || p.parts[len(p.parts)-1].isIndex {
		return fmt.Errorf("%w: rename path must end with an object key", ErrInvalidPath)
	}
	if !utf8.ValidString(newKey) {
		return fmt.Errorf("%w: new key is not valid UTF-8", ErrInvalidPath)
	}
	return nil
}

// Rename applies [Value.Rename] using a compiled path.
func (p Path) Rename(v *Value, newKey string) (bool, error) {
	if v == nil {
		return false, ErrNilValue
	}
	if err := p.checkRename(newKey); err != nil {
		return false, err
	}
	last := len(p.parts) - 1
	parent, found, err := resolveParts(v, p.parts[:last])
	if err != nil || !found {
		return false, err
	}
	oldKey := p.parts[last].key
	child, found, err := parent.Lookup(oldKey)
	if err != nil || !found || oldKey == newKey {
		return false, err
	}
	if _, exists := parent.lookup(newKey); exists {
		return false, fmt.Errorf("%w: %q", ErrKeyExists, newKey)
	}
	obj := parent.mutableObject()
	delete(obj, oldKey)
	obj[newKey] = child
	return true, nil
}
