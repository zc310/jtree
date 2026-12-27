package jtree

import (
	"reflect"
	"strings"
	"testing"
)

func TestParserCacheLifecycle(t *testing.T) {
	var p Parser
	p.Reset()
	p.Release()
	const doc = `{"items":[{"name":"Alice"},{"name":"Bob"}]}`
	v, err := p.ParseBytes([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	saved := v.Clone()
	capacity := p.input.Cap()
	first := &p.values.list[0][0]
	p.Reset()
	p.Reset()
	if p.input.Len() != 0 || p.input.Cap() != capacity || p.usedArrays != 0 ||
		p.values.used != 0 || p.fields.used != 0 || p.headers.used != 0 {
		t.Fatal("Reset did not clear usage while retaining input capacity")
	}
	for _, block := range p.values.list {
		for _, node := range block {
			if node.data != nil || node.text != "" {
				t.Fatal("retained node data after Reset")
			}
		}
	}
	for _, a := range p.arrays {
		for _, child := range a.items[:cap(a.items)] {
			if child != nil {
				t.Fatal("retained array element after Reset")
			}
		}
	}
	if _, err := p.Decode(strings.NewReader(doc)); err != nil || first != &p.values.list[0][0] {
		t.Fatalf("node storage not reused: %v", err)
	}
	if _, err := p.ParseBytes([]byte(`[{"x":1},`)); err == nil {
		t.Fatal("expected parse error")
	}
	p.Release()
	if !reflect.DeepEqual(&p, &Parser{}) {
		t.Fatal("Release retained cached state")
	}
	p.Release()
	if _, err := p.ParseXML(`<a>ok</a>`); err != nil {
		t.Fatal(err)
	}
	p.Reset()
	if v, err := p.Parse(`[1]`); err != nil || mustJSON(t, v) != `[1]` {
		t.Fatalf("reuse after XML: %v", err)
	}
	p.Release()
	if mustJSON(t, saved) != doc {
		t.Fatal("cache cleanup changed a clone")
	}
}

func TestParserClearsPartialTrees(t *testing.T) {
	var p Parser
	doc := `[` + strings.Repeat(`{"key":"value"},`, 1024) + `null]`
	for _, run := range []func() error{
		func() error { _, err := p.Parse(doc + `!`); return err },
		func() error { _, err := p.ParseBytes([]byte(doc[:len(doc)-1])); return err },
		func() error { _, err := p.Decode(strings.NewReader(`[1,`)); return err },
		func() error { _, err := p.DecodeLimit(strings.NewReader(doc), 50); return err },
		func() error { _, err := p.DiffBytesInto(nil, []byte(doc), []byte(`{`)); return err },
		func() error { _, err := p.ParseXML(`<a><b>text</b>`); return err },
		func() error { return p.DecodeArray(strings.NewReader(`[1,`), func(int, *Value) error { return nil }) },
	} {
		if _, err := p.ParseBytes([]byte(doc)); err != nil {
			t.Fatal(err)
		}
		if err := run(); err == nil {
			t.Fatal("expected failure")
		} else if p.values.used+p.fields.used+p.headers.used+p.usedArrays+p.input.Len() != 0 {
			t.Fatalf("retained partial tree after %v", err)
		}
		if v, err := p.Parse(`{"ok":1}`); err != nil || mustJSON(t, v) != `{"ok":1}` {
			t.Fatalf("reuse: %v", err)
		}
	}
	if err := p.DecodeEach(strings.NewReader(""), func(int, *Value) error { return nil }); err != nil || p.values.used != 0 {
		t.Fatalf("empty stream: %v", err)
	}
}

func TestParserResetAllocations(t *testing.T) {
	var p Parser
	data := []byte(`[1,2,3,4]`)
	if n := testing.AllocsPerRun(100, func() {
		if _, err := p.ParseBytes(data); err != nil {
			t.Fatal(err)
		}
		p.Reset()
	}); n != 0 {
		t.Fatalf("warmed ParseBytes and Reset allocated %v times", n)
	}
}
