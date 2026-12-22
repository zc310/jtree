package jtree

import (
	"errors"
	"io"
	"math"
	"strings"
	"testing"
	"testing/iotest"
)

func FuzzDecodeLimit(f *testing.F) {
	f.Add(`{"x":1}`, uint16(7))
	f.Add(`12`, uint16(1))
	f.Add(`"中文"`, uint16(5))
	f.Add(`[] []`, uint16(5))
	f.Fuzz(func(t *testing.T, text string, size uint16) {
		var p Parser
		want, wantErr := Decode(strings.NewReader(text))
		for _, decode := range []func(io.Reader, int64) (*Value, error){DecodeLimit, p.DecodeLimit} {
			r := strings.NewReader(text)
			got, err := decode(r, int64(size))
			if len(text) > int(size) {
				if got != nil || !errors.Is(err, ErrInputLimit) || r.Len() != len(text)-int(size)-1 {
					t.Fatalf("limit %d: remaining=%d err=%v", size, r.Len(), err)
				}
			} else if (wantErr == nil) != (err == nil) || err == nil && mustJSON(t, want) != mustJSON(t, got) {
				t.Fatalf("DecodeLimit disagrees with Decode: %v vs %v", err, wantErr)
			}
		}
	})
}

func TestDecodeLimit(t *testing.T) {
	var p Parser
	for _, decode := range []func(io.Reader, int64) (*Value, error){DecodeLimit, p.DecodeLimit} {
		const doc = " \n\"中文\" \t"
		for _, limit := range []int64{int64(len(doc)), math.MaxInt64} {
			v, err := decode(iotest.OneByteReader(strings.NewReader(doc)), limit)
			if err != nil || mustJSON(t, v) != `"中文"` {
				t.Fatalf("limit %d: %v", limit, err)
			}
		}
		for _, tc := range []struct {
			input string
			limit int64
		}{
			{doc, int64(len(doc) - 1)}, {"0", 0}, {"12", 1}, {"{} []", 2},
			{strings.Repeat(" ", 65536), 32768},
		} {
			r := strings.NewReader(tc.input)
			v, err := decode(r, tc.limit)
			if v != nil || !errors.Is(err, ErrInputLimit) || int64(len(tc.input)-r.Len()) != tc.limit+1 {
				t.Fatalf("limit %d: remaining=%d err=%v", tc.limit, r.Len(), err)
			}
		}
		for _, input := range []string{"", "[1", "{} []"} {
			if v, err := decode(strings.NewReader(input), int64(len(input))); v != nil || err == nil || errors.Is(err, ErrInputLimit) {
				t.Fatalf("expected syntax error for %q: %v", input, err)
			}
		}
		r := strings.NewReader("0")
		if _, err := decode(r, -1); err == nil || r.Len() != 1 {
			t.Fatal("negative limit must fail before reading")
		}
		if _, err := decode(nil, 10); err == nil {
			t.Fatal("accepted nil reader")
		}
		failure := errors.New("read failed")
		if _, err := decode(io.MultiReader(strings.NewReader("0"), iotest.ErrReader(failure)), 1); !errors.Is(err, failure) {
			t.Fatalf("lost reader error at boundary: %v", err)
		}
		if v, err := decode(iotest.DataErrReader(strings.NewReader("12")), 1); v != nil || !errors.Is(err, ErrInputLimit) {
			t.Fatalf("extra byte with EOF: %v", err)
		}
		if v, err := decode(iotest.DataErrReader(strings.NewReader("1")), 1); err != nil || v.GetInt("") != 1 {
			t.Fatalf("reuse at exact limit: %v", err)
		}
	}
}
