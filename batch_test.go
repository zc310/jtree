package jtree

import (
	"errors"
	"strings"
	"testing"
)

func TestEditBytesInto(t *testing.T) {
	const input = `{"a":[1,2],"old":true}`
	changes := []Change{WithInsert("a[1]", 5), WithAppend("a", 9), WithDelete("a[0]"),
		WithSet("a[-1]", 7), WithRename("old", "new")}
	var p Parser
	data := make([]byte, len(input), 128)
	copy(data, input)
	got, err := p.EditBytesInto(data, data, changes...)
	if err != nil || string(got) != `{"a":[5,2,7],"new":true}` || &got[0] != &data[0] {
		t.Fatalf("overlap: %s, %v", got, err)
	}
	saved := string(got)
	source := []byte(`[1,2]`)
	edited, err := p.EditBytesInto(nil, source, WithSet("[0]", overwriteInput(source)))
	if err != nil || string(edited) != `[9,2]` {
		t.Fatalf("input snapshot: %s, %v", edited, err)
	}
	other, err := p.EditBytesInto(nil, []byte(` [ 1 ] `))
	if err != nil || string(other) != "[1]" || string(got) != saved {
		t.Fatalf("reuse: %s, %v", other, err)
	}
	dst := []byte("keep")
	bad := []Change{WithSet("x", 1), WithAppend("x", 2)}
	if out, err := p.EditBytesInto(dst, []byte(input), bad...); out != nil ||
		!errors.Is(err, ErrTypeMismatch) || !strings.Contains(err.Error(), "change 2") || string(dst) != "keep" {
		t.Fatalf("failed change: %s, %v", out, err)
	}
	if err := p.SetMaxDepth(1); err != nil {
		t.Fatal(err)
	}
	if out, err := p.EditBytesInto(dst, []byte(input)); out != nil || !errors.Is(err, ErrDepthLimit) {
		t.Fatalf("depth: %s, %v", out, err)
	}
	if out, err := p.EditBytesInto(dst, []byte(`{} []`), WithSet("", 0)); out != nil || err == nil {
		t.Fatal("accepted invalid suffix")
	}
	if out, err := p.EditBytesInto(dst, []byte(`{}`), WithSet("x", 42)); err != nil || string(out) != `{"x":42}` {
		t.Fatalf("growth after failure: %s, %v", out, err)
	}
}

func TestCompileChanges(t *testing.T) {
	changes := []Change{WithInsert("a[0]", 5), WithAppend("a", 9), WithDelete("a[1]"),
		WithSet("a[-1]", 7), WithRename("old", "new")}
	plan, err := CompileChanges(changes...)
	if err != nil {
		t.Fatal(err)
	}
	original := append([]Change(nil), changes...)
	changes[0] = Change{}
	var p Parser
	for _, input := range []string{`{"a":[1],"old":1}`, `{"a":[2,3],"old":false}`} {
		want, err := Edit(input, original...)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := plan.Edit(input); err != nil || got != want {
			t.Fatalf("Edit: %s, %v; want %s", got, err, want)
		}
		data := append(make([]byte, 0, 128), input...)
		if got, err := plan.EditBytes(data); err != nil || string(got) != want || string(data) != input {
			t.Fatalf("EditBytes: %s, %v", got, err)
		}
		if got, err := p.EditCompiledBytesInto(data, data, plan); err != nil || string(got) != want || &got[0] != &data[0] {
			t.Fatalf("overlap: %s, %v", got, err)
		}
	}
	if _, err := CompileChanges(Change{}); !errors.Is(err, errInvalidChange) {
		t.Fatal(err)
	}
	if _, err := CompileChanges(original[0], WithDelete("a[")); !errors.Is(err, ErrInvalidPath) || !strings.Contains(err.Error(), "change 2") {
		t.Fatal(err)
	}
	if out, err := plan.EditBytes([]byte(`{"a":1}`)); out != nil || !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("invalid target: %s, %v", out, err)
	}
	if out, err := (ChangeSet{}).Edit(` [ 1 ] `); err != nil || out != "[1]" {
		t.Fatalf("zero value: %s, %v", out, err)
	}
}

func BenchmarkBatchBuffers(b *testing.B) {
	data := []byte(`{"rows":[` + strings.Repeat(`{"id":123,"name":"Alice"},`, 500) + `null]}`)
	changes := []Change{WithSet("rows[0].id", 1), WithSet("rows[-2].id", 2), WithDelete("rows[-1]")}
	plan, err := CompileChanges(changes...)
	if err != nil {
		b.Fatal(err)
	}
	for _, mode := range []string{"EditBytes", "EditBytesInto", "EditCompiledBytesInto"} {
		b.Run(mode, func(b *testing.B) {
			var p Parser
			dst, err := p.EditBytesInto(make([]byte, 0, len(data)), data, changes...)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if mode == "EditBytes" {
					dst, err = EditBytes(data, changes...)
				} else if mode == "EditCompiledBytesInto" {
					dst, err = p.EditCompiledBytesInto(dst, data, plan)
				} else {
					dst, err = p.EditBytesInto(dst, data, changes...)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestBatchEdit(t *testing.T) {
	changes := []Change{
		WithSet("", map[string]any{}),
		WithAppend("a", 1, 2),
		WithSet("a[-1]", 3),
		WithDelete("a[0]"),
		WithDelete("missing"),
	}
	data := []byte(`null`)
	got, err := EditBytes(data, changes...)
	if err != nil || string(got) != `{"a":[3]}` || string(data) != "null" {
		t.Fatalf("EditBytes: %q, %v", got, err)
	}
	data[0] = '!'
	text, err := Edit(`{}`, changes...)
	if err != nil || text != string(got) {
		t.Fatalf("Edit: %q, %v", text, err)
	}
	text, err = Edit(` [ 1 ] `)
	if err != nil || text != "[1]" {
		t.Fatalf("empty batch: %q, %v", text, err)
	}
	changes = append(changes, WithAppend("a[0]", 4))
	text, err = Edit(`{}`, changes...)
	got, byteErr := EditBytes([]byte(`{}`), changes...)
	if text != "" || got != nil || !errors.Is(err, ErrTypeMismatch) || !errors.Is(byteErr, ErrTypeMismatch) {
		t.Fatalf("failed change: %q %v, %q %v", text, err, got, byteErr)
	}
	if _, err := Edit(`{}`, Change{}); err == nil {
		t.Fatal("accepted zero Change")
	}
	if _, err := Edit(`[] {}`, WithSet("", 1)); err == nil {
		t.Fatal("accepted invalid JSON")
	}
}
