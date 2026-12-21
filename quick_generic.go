//go:build (!amd64 && !arm64) || purego

package jtree

func (s *quickScanner) skipBlocks(depth int) bool {
	return s.skipScalar(s.pos+1, depth, depth+1)
}
