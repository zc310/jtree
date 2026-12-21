package jtree

import (
	"errors"
	"strconv"
)

var (
	// SkipChildren tells [Value.Walk] to skip the current node's descendants.
	SkipChildren = errors.New("jtree: skip children")
	// StopWalk tells [Value.Walk] to finish successfully without further visits.
	StopWalk = errors.New("jtree: stop walk")
)

// Walk visits v and its descendants in depth-first pre-order. The root
// path is empty. Object keys are visited in lexical order and array indexes
// in ascending order. Each path can be retained and passed to [Value.Get].
//
// Return [SkipChildren] to prune a subtree, [StopWalk] to finish successfully,
// or any other error to abort and return that error. Do not mutate the tree
// or reuse its Parser during the walk.
func (v *Value) Walk(visit func(path string, node *Value) error) error {
	if v == nil {
		return ErrNilValue
	}
	if visit == nil {
		return errors.New("jtree: nil walk callback")
	}
	var buf [128]byte
	w := walker{visit: visit, path: buf[:0], active: make(map[*Value]bool)}
	err := w.walk(v)
	if err == StopWalk {
		return nil
	}
	return err
}

type walker struct {
	visit  func(string, *Value) error
	path   []byte
	active map[*Value]bool
}

func (w *walker) walk(v *Value) error {
	container := v.kind == KindObject || v.kind == KindArray
	if container && w.active[v] {
		return ErrCycle
	}
	if err := w.visit(string(w.path), v); err != nil {
		if err == SkipChildren {
			return nil
		}
		return err
	}
	if !container {
		return nil
	}
	w.active[v] = true
	defer delete(w.active, v)
	base := len(w.path)
	switch data := v.data.(type) {
	case []*Value:
		for i, child := range data {
			w.path = append(w.path[:base], '[')
			w.path = strconv.AppendInt(w.path, int64(i), 10)
			w.path = append(w.path, ']')
			if err := w.walk(child); err != nil {
				return err
			}
		}
	case *fields:
		// Compact objects already store entries in key order.
		for _, entry := range *data {
			w.path = appendPathKey(w.path[:base], entry.key)
			if err := w.walk(entry.value); err != nil {
				return err
			}
		}
	case map[string]*Value:
		keys, err := v.Keys()
		if err != nil {
			return err
		}
		for _, key := range keys {
			w.path = appendPathKey(w.path[:base], key)
			if err := w.walk(data[key]); err != nil {
				return err
			}
		}
	}
	return nil
}

func appendPathKey(dst []byte, key string) []byte {
	quoted := key == ""
	for i := 0; i < len(key); i++ {
		c := key[i]
		if c < ' ' || c == '.' || c == '[' || c == ']' || c == '"' || c == '\\' {
			quoted = true
			break
		}
	}
	if quoted {
		dst = append(dst, '[')
		dst = appendJSONString(dst, key)
		return append(dst, ']')
	}
	if len(dst) != 0 {
		dst = append(dst, '.')
	}
	return append(dst, key...)
}
