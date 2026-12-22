package jtree

import (
	"errors"
	"fmt"
	"io"
)

// ErrInputLimit indicates that a JSON document exceeded its input byte limit.
var ErrInputLimit = errors.New("jtree: JSON input exceeds byte limit")

// DecodeLimit is like Decode but accepts at most maxBytes bytes, including
// whitespace. It reads at most one extra byte to detect overflow and returns
// nil and an error wrapping ErrInputLimit on overflow. A negative limit is
// invalid. The limit applies to input bytes, not total memory usage.
func DecodeLimit(r io.Reader, maxBytes int64) (*Value, error) {
	src, err := limitedInput(r, maxBytes)
	if err != nil {
		return nil, err
	}
	return Decode(src)
}

// DecodeLimit is like [DecodeLimit] but reuses p as in [Parser.Decode].
// The previous tree is invalidated even if the limit or input is invalid.
func (p *Parser) DecodeLimit(r io.Reader, maxBytes int64) (*Value, error) {
	src, err := limitedInput(r, maxBytes)
	if err != nil {
		p.Reset()
		return nil, err
	}
	return p.Decode(src)
}

func limitedInput(r io.Reader, maxBytes int64) (*boundedReader, error) {
	if r == nil {
		return nil, errors.New("jtree: nil reader")
	}
	if maxBytes < 0 {
		return nil, fmt.Errorf("jtree: negative JSON input limit: %d", maxBytes)
	}
	return &boundedReader{src: r, left: maxBytes}, nil
}

// Expose only Read so an underlying WriterTo cannot bypass the limit.
type boundedReader struct {
	src  io.Reader
	left int64
}

func (r *boundedReader) Read(buf []byte) (int, error) {
	// Only add one when left is smaller than a slice length, even for MaxInt64.
	if int64(len(buf)) > r.left {
		buf = buf[:r.left+1]
	}
	n, err := r.src.Read(buf)
	if int64(n) > r.left {
		return 0, ErrInputLimit
	}
	r.left -= int64(n)
	return n, err
}
