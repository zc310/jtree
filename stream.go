package jtree

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// DecodeArray visits each element of a single top-level JSON array in order.
// Indexes start at zero. Each value may be retained after the callback.
// Returning an error stops decoding and returns that error unchanged.
// Earlier visits are not rolled back if a later element or suffix is invalid.
// The decoder may read ahead.
func DecodeArray(r io.Reader, visit func(index int, value *Value) error) error {
	return decodeStream(nil, r, true, visit)
}

// DecodeEach visits successive JSON values as framed by encoding/json.Decoder.
// It accepts JSON Lines, multiline values and an empty stream. Line boundaries
// are not enforced. Indexes, ownership and errors follow [DecodeArray].
func DecodeEach(r io.Reader, visit func(index int, value *Value) error) error {
	return decodeStream(nil, r, false, visit)
}

// DecodeArray is like [DecodeArray] but reuses p for each element. Clone
// values before retaining them. Do not reuse p from inside visit.
func (p *Parser) DecodeArray(r io.Reader, visit func(int, *Value) error) error {
	return decodeStream(p, r, true, visit)
}

// DecodeEach is like [DecodeEach] but reuses p for each value. Clone values
// before retaining them. Do not reuse p from inside visit.
func (p *Parser) DecodeEach(r io.Reader, visit func(int, *Value) error) error {
	return decodeStream(p, r, false, visit)
}

// Let encoding/json frame the next value without an intermediate RawMessage.
// The decoder owns data until UnmarshalJSON returns. Run the visitor inside
// that window so a reusable parser needs no second copy of the element.
type streamValue struct {
	parser   *Parser
	depth    int
	index    int
	visit    func(int, *Value) error
	visitErr error
}

func (s *streamValue) UnmarshalJSON(data []byte) error {
	j := jsonParser{reuse: s.parser}
	if p := s.parser; p != nil {
		defer p.Reset()
		j.data, j.borrowed = readOnlyString(data), true
	} else {
		j.data = string(data)
	}
	v, err := j.parseAtDepth(s.depth)
	if err != nil {
		return err
	}
	s.visitErr = s.visit(s.index, v)
	return nil
}

func decodeStream(p *Parser, r io.Reader, array bool, visit func(int, *Value) error) error {
	if p != nil {
		p.Reset()
	}
	if r == nil {
		return errors.New("jtree: nil reader")
	}
	if visit == nil {
		return errors.New("jtree: nil stream callback")
	}
	dec := json.NewDecoder(r)
	dec.UseNumber()
	item := streamValue{parser: p, visit: visit}
	if array {
		first, err := dec.Token()
		if err != nil {
			return streamError(0, err)
		}
		if first != json.Delim('[') {
			return fmt.Errorf("%w: expected top-level array", ErrTypeMismatch)
		}
		item.depth = 1
	}
	for !array || dec.More() {
		if err := dec.Decode(&item); err != nil {
			if !array && err == io.EOF {
				return nil
			}
			return streamError(item.index, err)
		}
		if item.visitErr != nil {
			return item.visitErr
		}
		item.index++
	}
	end, err := dec.Token()
	if err != nil {
		return streamError(item.index, err)
	}
	if end != json.Delim(']') {
		return errors.New("jtree: expected end of JSON array")
	}
	if _, err := dec.Token(); err != io.EOF {
		if err != nil {
			return fmt.Errorf("jtree: after JSON array: %w", err)
		}
		return errors.New("jtree: unexpected data after JSON array")
	}
	return nil
}

func streamError(index int, err error) error {
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return fmt.Errorf("jtree: stream index %d: %w", index, err)
}
