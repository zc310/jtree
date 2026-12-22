package jtree

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

func FuzzParserDepth(f *testing.F) {
	f.Add(`{"a":[{"x":"[{"}]}`, uint8(2))
	f.Add(`[[null]]`, uint8(2))
	f.Add(`{"a":[[]],"a":0}`, uint8(1))
	f.Fuzz(func(t *testing.T, text string, limit uint8) {
		if !Valid(text) {
			return
		}
		dec := json.NewDecoder(strings.NewReader(text))
		dec.UseNumber()
		depth, peak := 0, 0
		for {
			token, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			switch token {
			case json.Delim('['), json.Delim('{'):
				depth++
				if depth > peak {
					peak = depth
				}
			case json.Delim(']'), json.Delim('}'):
				depth--
			}
		}
		var p Parser
		if err := p.SetMaxDepth(int(limit)); err != nil {
			t.Fatal(err)
		}
		v, err := p.Parse(text)
		if limit != 0 && peak > int(limit) {
			if v != nil || !errors.Is(err, ErrDepthLimit) {
				t.Fatalf("depth %d, limit %d: %v", peak, limit, err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
	})
}

func TestParserDepthLimit(t *testing.T) {
	var p Parser
	const deep = `{"a":[{}]}`
	v, err := p.Parse(deep)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetMaxDepth(2); err != nil || mustJSON(t, v) != deep {
		t.Fatalf("setting limit changed prior tree: %v", err)
	}
	p.Reset()
	for _, invalid := range []int{-1, jsonMaxNestingDepth + 1} {
		if p.SetMaxDepth(invalid) == nil {
			t.Fatalf("accepted depth %d", invalid)
		}
	}
	for _, text := range []string{deep, `[[[]]]`, `{"a":{"b":[]}}`} {
		for _, parse := range []func() (*Value, error){
			func() (*Value, error) { return p.Parse(text) },
			func() (*Value, error) { return p.ParseBytes([]byte(text)) },
			func() (*Value, error) { return p.Decode(strings.NewReader(text)) },
			func() (*Value, error) { return p.DecodeLimit(strings.NewReader(text), int64(len(text))) },
		} {
			if got, err := parse(); got != nil || !errors.Is(err, ErrDepthLimit) {
				t.Fatalf("input %s: got %v, %v", text, got, err)
			}
		}
	}
	for _, text := range []string{`{"a":[0]}`, `[{}]`, `[[1]]`, `"[[["`, `null`} {
		if _, err := p.Parse(text); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.DecodeLimit(strings.NewReader(deep), 2); !errors.Is(err, ErrInputLimit) {
		t.Fatalf("expected byte limit first: %v", err)
	}
	if _, err := p.ParseXML(`<a><b><c/></b></a>`); err != nil {
		t.Fatal(err)
	}
	if err := p.SetMaxDepth(0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Parse(deep); err != nil {
		t.Fatal(err)
	}
	if err := p.SetMaxDepth(1); err != nil {
		t.Fatal(err)
	}
	p.Release()
	if _, err := p.Parse(deep); err != nil {
		t.Fatal(err)
	}
}

func TestStreamDepthLimit(t *testing.T) {
	var p Parser
	if err := p.SetMaxDepth(1); err != nil {
		t.Fatal(err)
	}
	visits := 0
	visit := func(int, *Value) error { visits++; return nil }
	err := p.DecodeArray(strings.NewReader(`[0,true,{}]`), visit)
	if !errors.Is(err, ErrDepthLimit) || visits != 2 {
		t.Fatalf("array: visits=%d err=%v", visits, err)
	}
	visits = 0
	err = p.DecodeEach(strings.NewReader(`{} [] [0] [[]]`), visit)
	if !errors.Is(err, ErrDepthLimit) || visits != 3 {
		t.Fatalf("stream: visits=%d err=%v", visits, err)
	}
}
