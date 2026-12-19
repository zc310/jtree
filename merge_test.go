package jtree

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestMergeValues(t *testing.T) {
	tests := []struct {
		name   string
		dst    string
		source string
		want   string
	}{
		{
			name:   "nested objects and replacement",
			dst:    `{"user":{"name":"Alice","age":18},"tags":[1,2],"keep":true,"old":{"x":1}}`,
			source: `{"user":{"age":20,"active":true},"tags":[3],"old":null,"new":42}`,
			want:   `{"keep":true,"new":42,"old":null,"tags":[3],"user":{"active":true,"age":20,"name":"Alice"}}`,
		},
		{
			name:   "empty objects preserve fields",
			dst:    `{"a":{"keep":1},"b":{}}`,
			source: `{"a":{},"b":{"new":2}}`,
			want:   `{"a":{"keep":1},"b":{"new":2}}`,
		},
		{
			name:   "object replaces scalar",
			dst:    `42`,
			source: `{"a":1}`,
			want:   `{"a":1}`,
		},
		{
			name:   "scalar replaces object",
			dst:    `{"a":1}`,
			source: `"text"`,
			want:   `"text"`,
		},
		{
			name:   "array replaces array",
			dst:    `[1,2]`,
			source: `[3]`,
			want:   `[3]`,
		},
		{
			name:   "null replaces object",
			dst:    `{"a":1}`,
			source: `null`,
			want:   `null`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dst := mustParse(t, tt.dst)
			source := mustParse(t, tt.source)
			if err := dst.Merge(source); err != nil {
				t.Fatal(err)
			}
			if got := mustJSON(t, dst); got != tt.want {
				t.Fatalf("Merge = %s; want %s", got, tt.want)
			}
			if got := mustJSON(t, source); got != mustJSON(t, mustParse(t, tt.source)) {
				t.Fatalf("Merge changed source: %s", got)
			}
		})
	}
}

func TestMergeCopiesAndNodeReferences(t *testing.T) {
	dst := mustParse(t, `{"section":{"keep":1,"change":1},"untouched":{"x":1},"replace":{"old":1}}`)
	source := NewObject()
	if err := source.Set("section.change", 2); err != nil {
		t.Fatal(err)
	}
	if err := source.Set("section.added.x", 3); err != nil {
		t.Fatal(err)
	}
	if err := source.Set("replace", []int{4}); err != nil {
		t.Fatal(err)
	}
	if err := source.Set("created.x", 5); err != nil {
		t.Fatal(err)
	}

	section := mustGet(t, dst, "section")
	untouched := mustGet(t, dst, "untouched")
	replaced := mustGet(t, dst, "replace")
	if err := dst.Merge(source); err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, dst); got != `{"created":{"x":5},"replace":[4],"section":{"added":{"x":3},"change":2,"keep":1},"untouched":{"x":1}}` {
		t.Fatalf("Merge = %s", got)
	}
	if mustGet(t, dst, "section") != section || mustGet(t, dst, "untouched") != untouched {
		t.Fatal("merge detached an existing object that was not replaced")
	}
	if mustGet(t, dst, "replace") == replaced || mustJSON(t, replaced) != `{"old":1}` {
		t.Fatal("replaced node should be detached")
	}
	if err := section.Set("keep", 9); err != nil {
		t.Fatal(err)
	}
	if got, _ := mustGet(t, dst, "section.keep").Int64(); got != 9 {
		t.Fatalf("existing object reference no longer updates destination: %d", got)
	}
	if err := source.Set("section.added.x", 7); err != nil {
		t.Fatal(err)
	}
	if got, _ := mustGet(t, dst, "section.added.x").Int64(); got != 3 {
		t.Fatalf("source mutation changed destination: %d", got)
	}
	if err := dst.Set("created.x", 8); err != nil {
		t.Fatal(err)
	}
	if got, _ := mustGet(t, source, "created.x").Int64(); got != 5 {
		t.Fatalf("destination mutation changed source: %d", got)
	}
}

func TestMergeOverlappingValues(t *testing.T) {
	t.Run("self", func(t *testing.T) {
		dst := mustParse(t, `{"a":{"x":1},"b":[2]}`)
		before := mustJSON(t, dst)
		if err := dst.Merge(dst); err != nil {
			t.Fatal(err)
		}
		if got := mustJSON(t, dst); got != before {
			t.Fatalf("self merge = %s; want %s", got, before)
		}
	})
	t.Run("child into root", func(t *testing.T) {
		dst := mustParse(t, `{"defaults":{"a":1},"a":2}`)
		if err := dst.Merge(mustGet(t, dst, "defaults")); err != nil {
			t.Fatal(err)
		}
		if got := mustJSON(t, dst); got != `{"a":1,"defaults":{"a":1}}` {
			t.Fatalf("child merge = %s", got)
		}
	})
	t.Run("root into child", func(t *testing.T) {
		root := mustParse(t, `{"child":{"original":1},"root":2}`)
		if err := mustGet(t, root, "child").Merge(root); err != nil {
			t.Fatal(err)
		}
		if got := mustJSON(t, root); got != `{"child":{"child":{"original":1},"original":1,"root":2},"root":2}` {
			t.Fatalf("root merge = %s", got)
		}
	})
}

func TestMergeGoValuesAndErrors(t *testing.T) {
	var dst Value
	if err := dst.Merge(map[string]any{"nested": map[string]int{"a": 1}, "number": 2}); err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, &dst); got != `{"nested":{"a":1},"number":2}` {
		t.Fatalf("Merge Go value = %s", got)
	}
	before := mustJSON(t, &dst)
	for _, input := range []any{math.Inf(1), make(chan int)} {
		if err := dst.Merge(input); err == nil {
			t.Errorf("Merge(%T) succeeded", input)
		}
		if got := mustJSON(t, &dst); got != before {
			t.Fatalf("failed merge changed destination: %s", got)
		}
	}
	var nilValue *Value
	if err := nilValue.Merge(1); !errors.Is(err, ErrNilValue) {
		t.Fatalf("Merge on nil receiver = %v", err)
	}
	if err := dst.Merge(nilValue); err != nil || !dst.IsNull() {
		t.Fatalf("Merge nil source = %v, %v", &dst, err)
	}
}

func TestMergeRejectsCyclesWithoutChangingDestination(t *testing.T) {
	dst := mustParse(t, `{"keep":{"x":1}}`)
	source := mustParse(t, `{"safe":2,"nested":[]}`)
	array := mustGet(t, source, "nested")
	array.data = append(array.data.([]*Value), source)
	before := mustJSON(t, dst)
	if err := dst.Merge(source); !errors.Is(err, ErrCycle) {
		t.Fatalf("Merge cyclic source = %v", err)
	}
	if got := mustJSON(t, dst); got != before {
		t.Fatalf("cyclic merge changed destination: %s", got)
	}
}

func TestMergeCopiesReusableParserValues(t *testing.T) {
	var parser Parser
	source, err := parser.Parse(`{"nested":{"name":"before"}}`)
	if err != nil {
		t.Fatal(err)
	}
	dst := NewObject()
	if err := dst.Merge(source); err != nil {
		t.Fatal(err)
	}
	if _, err := parser.Parse(`{"different":"after"}`); err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, dst); got != `{"nested":{"name":"before"}}` {
		t.Fatalf("reusing parser changed destination: %s", got)
	}
}

func TestMergeAtMaximumJSONDepth(t *testing.T) {
	const depth = jsonMaxNestingDepth - 1
	prefix := strings.Repeat(`{"a":`, depth)
	suffix := strings.Repeat("}", depth)
	dst := mustParse(t, prefix+`{"keep":1,"value":1}`+suffix)
	source := mustParse(t, prefix+`{"value":2}`+suffix)
	if err := dst.Merge(source); err != nil {
		t.Fatal(err)
	}
	path := strings.Repeat("a.", depth)
	for key, want := range map[string]int64{"keep": 1, "value": 2} {
		if got, err := mustGet(t, dst, path+key).Int64(); err != nil || got != want {
			t.Fatalf("%s = %d, %v; want %d", key, got, err, want)
		}
	}
}
