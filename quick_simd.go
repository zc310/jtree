//go:build (amd64 || arm64) && !purego

package jtree

import "math/bits"

// structuralMasks returns masks for quotes, backslashes and brackets in 32 bytes.
//
//go:noescape
func structuralMasks(p *byte) (quotes, escapes, brackets uint32)

func (s *quickScanner) skipBlocks(depth int) bool {
	data := s.data
	level := depth + 1
	i := s.pos + 1
	var inside uint32
	for i <= len(data)-32 {
		q, esc, br := structuralMasks(&data[i])
		if esc != 0 || (inside != 0 && q == 0) {
			// Finish any open string before reverting to scalar scanning.
			if inside != 0 {
				end := quickQuoteEnd(data, i)
				if end < 0 {
					return false
				}
				i = end + 1
				inside = 0
				continue
			}
			break
		}
		// Prefix XOR: set bits from each opening quote to its closing quote.
		q ^= q << 1
		q ^= q << 2
		q ^= q << 4
		q ^= q << 8
		q ^= q << 16
		q ^= inside
		inside = uint32(int32(q) >> 31)
		for br &^= q; br != 0; br &= br - 1 {
			j := i + bits.TrailingZeros32(br)
			if data[j]|0x20 == '{' {
				level++
				if level > jsonMaxNestingDepth {
					return false
				}
			} else {
				level--
				if level == depth {
					s.pos = j + 1
					return true
				}
			}
		}
		i += 32
	}
	if inside != 0 {
		end := quickQuoteEnd(data, i)
		if end < 0 {
			return false
		}
		i = end + 1
	}
	return s.skipScalar(i, depth, level)
}
