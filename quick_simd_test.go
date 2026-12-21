//go:build (amd64 || arm64) && !purego

package jtree

import "testing"

func TestStructuralMasks(t *testing.T) {
	var buf [64]byte
	for offset := 0; offset < 32; offset++ {
		block := buf[offset : offset+32]
		for start := 0; start < 256; start++ {
			var q, e, b uint32
			for i := range block {
				block[i] = byte(start + i*37)
				switch block[i] {
				case '"':
					q |= 1 << i
				case '\\':
					e |= 1 << i
				case '[', ']', '{', '}':
					b |= 1 << i
				}
			}
			x, y, z := structuralMasks(&block[0])
			if x != q || y != e || z != b {
				t.Fatalf("offset %d start %d: masks %x %x %x; want %x %x %x", offset, start, x, y, z, q, e, b)
			}
		}
	}
}
