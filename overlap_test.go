package jtree

import "testing"

func TestBytesIntoPartialOverlap(t *testing.T) {
	var p Parser
	change := WithSet("a", 2)
	plan, err := CompileChanges(change)
	if err != nil {
		t.Fatal(err)
	}
	patch, err := CompilePatch(`[{"op":"replace","path":"/a","value":2}]`)
	if err != nil {
		t.Fatal(err)
	}
	const before, after = `{"a":1}`, `{"a":2}`
	for _, tc := range []struct {
		name string
		run  func([]byte, []byte, []byte) ([]byte, error)
		want string
	}{
		{"Edit", func(dst, a, _ []byte) ([]byte, error) { return p.EditBytesInto(dst, a, change) }, after},
		{"Compiled", func(dst, a, _ []byte) ([]byte, error) { return p.EditCompiledBytesInto(dst, a, plan) }, after},
		{"Apply", func(dst, a, _ []byte) ([]byte, error) { return p.ApplyPatchBytesInto(dst, a, patch) }, after},
		{"Merge", p.MergePatchBytesInto, after},
		{"CreateMerge", p.CreateMergePatchBytesInto, after},
		{"Create", p.CreatePatchBytesInto, `[{"op":"replace","path":"/a","value":2}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, offset := range []int{0, 4, 8, 12} {
				buf := make([]byte, 128)
				a, b := buf[2:9], buf[9:16]
				copy(a, before)
				copy(b, after)
				out, err := tc.run(buf[offset:offset], a, b)
				p.Reset()
				if err != nil || string(out) != tc.want || &out[0] != &buf[offset] {
					t.Fatalf("offset %d: %s, %v", offset, out, err)
				}
			}
		})
	}
}
