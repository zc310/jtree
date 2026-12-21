package jtree

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
)

// Valid reports whether text contains exactly one complete JSON value.
func Valid(text string) bool {
	return json.Valid([]byte(text))
}

// ValidBytes is like [Valid] for byte slices. It does not retain data.
func ValidBytes(data []byte) bool {
	return json.Valid(data)
}

// Parse parses exactly one JSON value from text. Strings and numbers may
// share memory with text; treat text as immutable (Go strings already are).
func Parse(text string) (*Value, error) {
	return parseJSON(text)
}

// ParseBytes parses exactly one JSON value from data. The resulting tree does
// not retain data, so the caller may reuse or modify data afterwards.
func ParseBytes(data []byte) (*Value, error) {
	return parseJSON(string(data))
}

var decodeBuffers = sync.Pool{
	New: func() any { return new([32 * 1024]byte) },
}

// Decode reads reader to EOF and parses exactly one JSON value, allowing
// only whitespace after it. The entire document is held in memory.
// Its JSON syntax and Unicode behavior follow encoding/json.
func Decode(reader io.Reader) (*Value, error) {
	if reader == nil {
		return nil, fmt.Errorf("jtree: nil reader")
	}
	var data strings.Builder
	var err error
	if src, ok := reader.(io.WriterTo); ok {
		_, err = src.WriteTo(&data)
	} else {
		buf := decodeBuffers.Get().(*[32 * 1024]byte)
		_, err = io.CopyBuffer(&data, reader, buf[:])
		decodeBuffers.Put(buf)
	}
	if err != nil {
		return nil, fmt.Errorf("jtree: read JSON: %w", err)
	}
	return Parse(data.String())
}

// Decode reads reader to EOF and parses one complete document, like [Decode].
// It reuses p's input buffer and tree storage. Clone the result before the
// next parsing call. For incremental processing use DecodeArray or DecodeEach.
func (p *Parser) Decode(reader io.Reader) (*Value, error) {
	p.reset()
	if reader == nil {
		return nil, fmt.Errorf("jtree: nil reader")
	}
	buf := bytes.NewBuffer(p.input[:0])
	_, err := io.Copy(buf, reader)
	p.input = buf.Bytes()
	if err != nil {
		return nil, fmt.Errorf("jtree: read JSON: %w", err)
	}
	return (&jsonParser{data: readOnlyString(p.input), borrowed: true, reuse: p}).parse()
}

// MarshalTo appends compact JSON to dst without a trailing newline.
// Pass dst[:0] to reuse a buffer. On error the original slice is returned,
// but bytes beyond its length may have been overwritten.
func (v *Value) MarshalTo(dst []byte) ([]byte, error) {
	if v == nil {
		return dst, ErrNilValue
	}
	out := dst
	if dst == nil && v.sizeHint != 0 {
		out = make([]byte, 0, v.sizeHint)
	}
	out, err := appendJSONValue(out, v, nil, 0)
	if err != nil {
		return dst, err
	}
	return out, nil
}

// MarshalJSON implements json.Marshaler for both Value and *Value.
func (v Value) MarshalJSON() ([]byte, error) {
	return v.MarshalTo(nil)
}

// UnmarshalJSON implements json.Unmarshaler. On error, v is unchanged.
func (v *Value) UnmarshalJSON(data []byte) error {
	if v == nil {
		return ErrNilValue
	}
	parsed, err := ParseBytes(data)
	if err != nil {
		return err
	}
	*v = *parsed
	return nil
}

// Encode writes one JSON value followed by a newline.
func (v *Value) Encode(writer io.Writer) error {
	if v == nil {
		return ErrNilValue
	}
	if writer == nil {
		return fmt.Errorf("jtree: nil writer")
	}
	data, err := v.MarshalTo(make([]byte, 0, v.sizeHint+1))
	if err != nil {
		return fmt.Errorf("jtree: encode JSON: %w", err)
	}
	data = append(data, '\n')
	n, err := writer.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return fmt.Errorf("jtree: encode JSON: %w", err)
	}
	return nil
}
