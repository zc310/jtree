//go:build (amd64 || arm64) && !purego

package jtree

import (
	"encoding/json"
	"strings"
	"testing"
)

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

func FuzzBlockScanner(f *testing.F) {
	f.Add(`"}][{`, uint8(31))
	f.Add(`\\\"[]`, uint8(0))
	f.Add("中文\n\t", uint8(63))
	f.Fuzz(func(t *testing.T, text string, offset uint8) {
		quoted, err := json.Marshal(text)
		if err != nil {
			t.Fatal(err)
		}
		// Move escaped quotes and brackets across vector boundaries. The
		// suffix belongs to the enclosing array and must not be consumed.
		prefix := strings.Repeat(" ", int(offset)%64)
		value := `[` + prefix + `{"s":` + string(quoted) + `},` + strings.Repeat(`[{"k":"}["}],`, 12) + `0]`
		data := []byte(value + `,42]`)
		vector := quickScanner{data: data}
		scalar := quickScanner{data: data}
		if !vector.skipBlocks(1) || !scalar.skipScalar(1, 1, 2) ||
			vector.pos != len(value) || scalar.pos != vector.pos {
			t.Fatalf("offset %d: vector=%d scalar=%d want=%d", offset, vector.pos, scalar.pos, len(value))
		}
	})
}
