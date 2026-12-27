package jtree

import "fmt"

// GetMany validates data and returns raw JSON views in path order. Paths
// follow [Value.Get], including negative indexes. As with [GetRaw], the
// first duplicate key wins. Missing or mismatched paths yield nil; JSON
// null yields the bytes "null". Do not modify data while using the views.
func GetMany(data []byte, paths ...string) ([][]byte, error) {
	set, err := CompilePaths(paths...)
	if err != nil {
		return nil, err
	}
	return set.GetMany(data)
}

// PathSet holds ordered paths for repeated batch reads. It is immutable
// and safe for concurrent use. The zero value selects no paths.
type PathSet struct {
	root *selection
	size int
}

// CompilePaths parses paths and shares common prefixes. Results retain
// the original order, including repeated paths.
func CompilePaths(paths ...string) (PathSet, error) {
	root := new(selection)
	for i, path := range paths {
		var inline [8]pathPart
		parts, err := parsePath(path, inline[:0])
		if err != nil {
			return PathSet{}, fmt.Errorf("jtree: path %d: %w", i+1, err)
		}
		node := root
		for _, part := range parts {
			if part.isIndex {
				if node.indexes == nil {
					node.indexes = make(map[int]*selection)
				}
				if node.indexes[part.index] == nil {
					node.indexes[part.index] = &selection{}
				}
				if part.index < node.lowest {
					node.lowest = part.index
				}
				if part.index > node.highest {
					node.highest = part.index
				}
				node = node.indexes[part.index]
			} else {
				if node.keys == nil {
					node.keys = make(map[string]*selection)
				}
				if node.keys[part.key] == nil {
					node.keys[part.key] = &selection{slot: len(node.keys)}
				}
				node = node.keys[part.key]
			}
		}
		node.results = append(node.results, i)
	}
	return PathSet{root: root, size: len(paths)}, nil
}

// GetMany returns raw JSON views using the same rules as [GetMany].
func (p PathSet) GetMany(data []byte) ([][]byte, error) {
	return p.GetManyInto(nil, data)
}

// GetManyInto is like [PathSet.GetMany] but reuses dst's backing array
// when possible. Results replace previous entries and reference data.
// Reuse clears unused entries through cap(dst), even for dst[:0].
// Invalid JSON returns nil and leaves dst unchanged.
func (p PathSet) GetManyInto(dst [][]byte, data []byte) ([][]byte, error) {
	if !ValidBytes(data) {
		return nil, fmt.Errorf("jtree: invalid JSON")
	}
	if cap(dst) < p.size || dst == nil {
		dst = make([][]byte, p.size)
	} else {
		dst = dst[:cap(dst)]
		for i := range dst {
			dst[i] = nil
		}
		dst = dst[:p.size]
	}
	if p.size > 0 {
		s := quickScanner{data: data}
		s.selectValues(p.root, dst, 0, true)
	}
	return dst, nil
}

type selection struct {
	keys    map[string]*selection
	indexes map[int]*selection
	results []int
	lowest  int
	highest int
	slot    int // ordinal among the parent object's selected keys
}

// Input has already been validated. Visit shared prefixes once, skipping
// entire unrelated subtrees with the same scanner as GetRaw.
// terminal means no caller needs the cursor to locate a sibling or finish
// an enclosing raw view.
func (s *quickScanner) selectValues(node *selection, out [][]byte, depth int, terminal bool) {
	c := s.next()
	start := s.pos
	if depth == 0 && len(node.keys) == 0 && len(node.indexes) == 0 {
		s.finishSelection(0)
		goto emit
	}
	if c != '[' && c != '{' {
		s.skipPrimitive(c)
	} else if c == '{' && len(node.keys) == 0 || c == '[' && len(node.indexes) == 0 {
		s.skipContainer(depth)
	} else {
		s.pos++
		close := byte(']')
		remaining := len(node.indexes)
		if c == '{' {
			close = '}'
			remaining = len(node.keys)
		}
		var inline [4]int
		offsets := inline[:0]
		lowest := node.lowest
		if c == '[' && lowest < 0 {
			// Even single-digit elements need a comma or closing bracket.
			// Ignore impossible distances without negating MinInt.
			limit := (len(s.data) - s.pos) / 2
			if lowest < -limit {
				lowest = 0
				for index := range node.indexes {
					if index >= -limit && index < lowest {
						lowest = index
					}
				}
			}
		}
		write := 0
		// Track first occurrences locally so concurrent reads never modify
		// the compiled paths. Most objects need only one word.
		var seen uint64
		var extra []uint64
		count := 0
		for ; s.next() != close; count++ {
			if count != 0 {
				s.pos++ // comma
				s.next()
			}
			var child *selection
			if c == '{' {
				child = s.selectKey(node.keys)
				if child != nil {
					word := &seen
					if child.slot >= 64 {
						if extra == nil {
							extra = make([]uint64, (len(node.keys)-1)/64)
						}
						word = &extra[child.slot/64-1]
					}
					mask := uint64(1) << (child.slot % 64)
					if *word&mask != 0 {
						child = nil
					} else {
						*word |= mask
					}
				}
				s.next()
				s.pos++ // colon
			} else {
				if count <= node.highest {
					child = node.indexes[count]
				}
				if -count > lowest {
					if len(offsets) == len(inline) {
						// Bound speculative allocation for short nested arrays.
						buf := make([]int, len(inline), minInt(-lowest, 512))
						copy(buf, offsets)
						offsets = buf
					}
					offsets = append(offsets, s.pos)
				} else if len(offsets) != 0 {
					offsets[write] = s.pos
					write++
					if write == len(offsets) {
						write = 0
					}
				}
			}
			if child == nil {
				token := s.next()
				if token == '[' || token == '{' {
					s.skipContainer(depth + 1)
				} else {
					s.skipPrimitive(token)
				}
				continue
			}
			last := terminal && remaining == 1 && len(node.results) == 0
			s.selectValues(child, out, depth+1, last)
			if last {
				return
			}
			// Duplicate keys have child == nil. Negative indexes stay
			// outstanding until we know the array's full length.
			remaining--
			if remaining == 0 && s.pos < len(s.data) && s.data[s.pos] != close {
				s.finishSelection(depth)
				goto emit
			}
		}
		s.pos++
		if len(offsets) != 0 {
			end := s.pos
			for index, child := range node.indexes {
				if index < 0 && index >= -count {
					s.pos = offsets[(count+index)%len(offsets)]
					s.selectValues(child, out, depth+1, false)
				}
			}
			s.pos = end
		}
	}
emit:
	for _, i := range node.results {
		out[i] = s.data[start:s.pos:s.pos]
	}
}

func (s *quickScanner) selectKey(keys map[string]*selection) *selection {
	start := s.pos + 1
	i := start
	for i < len(s.data) && plainStringByte[s.data[i]] {
		i++
	}
	if i < len(s.data) && s.data[i] == '"' {
		s.pos = i + 1
		return keys[string(s.data[start:i])]
	}
	return keys[string(quickUnquote(s.quoted()))]
}

// The document is validated. At the root only trailing whitespace can
// follow the closing delimiter. In nested containers keep the cursor at
// the next sibling, skipping the tail without decoding its keys.
func (s *quickScanner) finishSelection(depth int) {
	if depth == 0 {
		s.pos = len(s.data)
		for s.data[s.pos-1] <= ' ' {
			s.pos--
		}
		return
	}
	if s.next() == ',' {
		// Like an opening bracket, the comma precedes the remaining
		// contents at the current nesting level.
		s.skipContainer(depth)
	} else {
		s.pos++ // closing bracket or brace
	}
}
