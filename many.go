package jtree

import "fmt"

// GetMany validates data and returns raw JSON views in path order. Paths
// follow [Value.Get], including negative indexes. As with [GetRaw], the
// first duplicate key wins. Missing or mismatched paths yield nil; JSON
// null yields the bytes "null". Do not modify data while using the views.
func GetMany(data []byte, paths ...string) ([][]byte, error) {
	var root selection
	for i, path := range paths {
		var inline [8]pathPart
		parts, err := parsePath(path, inline[:0])
		if err != nil {
			return nil, fmt.Errorf("jtree: path %d: %w", i+1, err)
		}
		node := &root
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
				node = node.indexes[part.index]
			} else {
				if node.keys == nil {
					node.keys = make(map[string]*selection)
				}
				if node.keys[part.key] == nil {
					node.keys[part.key] = &selection{}
				}
				node = node.keys[part.key]
			}
		}
		node.results = append(node.results, i)
	}
	if !ValidBytes(data) {
		return nil, fmt.Errorf("jtree: invalid JSON")
	}
	out := make([][]byte, len(paths))
	if len(paths) > 0 {
		s := quickScanner{data: data}
		s.selectValues(&root, out, 0)
	}
	return out, nil
}

type selection struct {
	keys    map[string]*selection
	indexes map[int]*selection
	results []int
	lowest  int
	seen    bool
}

// Input has already been validated. Visit shared prefixes once, skipping
// entire unrelated subtrees with the same scanner as GetRaw.
func (s *quickScanner) selectValues(node *selection, out [][]byte, depth int) {
	c := s.next()
	start := s.pos
	if c != '[' && c != '{' {
		s.skipPrimitive(c)
	} else if node == nil || c == '{' && len(node.keys) == 0 || c == '[' && len(node.indexes) == 0 {
		s.skipContainer(depth)
	} else {
		s.pos++
		close := byte(']')
		if c == '{' {
			close = '}'
		}
		var offsets []int
		count := 0
		for ; s.next() != close; count++ {
			if count != 0 {
				s.pos++ // comma
				s.next()
			}
			var child *selection
			if c == '{' {
				child = node.keys[string(quickUnquote(s.quoted()))]
				if child != nil {
					if child.seen {
						child = nil
					} else {
						child.seen = true
					}
				}
				s.next()
				s.pos++ // colon
			} else {
				child = node.indexes[count]
				// Grow only up to the requested distance or the actual
				// array length. Never negate a possible minimum int.
				if -count > node.lowest {
					offsets = append(offsets, s.pos)
				} else if len(offsets) != 0 {
					offsets[count%len(offsets)] = s.pos
				}
			}
			s.selectValues(child, out, depth+1)
		}
		s.pos++
		if len(offsets) != 0 {
			end := s.pos
			for index, child := range node.indexes {
				if index < 0 && index >= -count {
					s.pos = offsets[(count+index)%len(offsets)]
					s.selectValues(child, out, depth+1)
				}
			}
			s.pos = end
		}
	}
	if node != nil {
		for _, i := range node.results {
			out[i] = s.data[start:s.pos:s.pos]
		}
	}
}
