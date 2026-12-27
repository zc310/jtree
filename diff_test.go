package jtree

import (
	"errors"
	"strconv"
	"strings"
	"testing"
)

func TestCreatePatchBuffers(t *testing.T) {
	var p Parser
	for _, tc := range []struct {
		create func([]byte, []byte, []byte) ([]byte, error)
		want   string
	}{
		{p.CreatePatchBytesInto, `[{"op":"replace","path":"/a/0","value":2}]`},
		{p.CreateMergePatchBytesInto, `{"a":[2]}`},
	} {
		for _, overlapTarget := range []bool{false, true} {
			before := append(make([]byte, 0, 128), `{"a":[1]}`...)
			after := append(make([]byte, 0, 128), `{"a":[2]}`...)
			dst := before
			if overlapTarget {
				dst = after
			}
			out, err := tc.create(dst, before, after)
			p.Release()
			if err != nil || string(out) != tc.want || &out[0] != &dst[0] {
				t.Fatalf("overlap target=%v: %s, %v", overlapTarget, out, err)
			}
		}
		if err := p.SetMaxDepth(1); err != nil {
			t.Fatal(err)
		}
		dst := []byte("keep")
		for _, pair := range [][2]string{{`{}`, `[] []`}, {`[`, `{}`}, {`[[]]`, `[]`}, {`[]`, `[{}]`}} {
			out, err := tc.create(dst, []byte(pair[0]), []byte(pair[1]))
			if err == nil || out != nil || string(dst) != "keep" {
				t.Fatalf("pair %q: %s, %v", pair, out, err)
			}
		}
		p.Release()
	}
	if out, err := p.CreateMergePatchBytesInto(nil, []byte(`{}`), []byte(`{"x":null}`)); out != nil || !errors.Is(err, ErrUnrepresentablePatch) {
		t.Fatalf("unrepresentable: %s, %v", out, err)
	}
}

func diffObjectDocs() (string, string) {
	var doc strings.Builder
	doc.WriteByte('{')
	for i := 0; i < 500; i++ {
		doc.WriteString(`"k` + strconv.Itoa(i) + `":{"id":1,"name":"Alice","meta":{"active":true}},`)
	}
	before := doc.String() + `"version":1}`
	after := doc.String() + `"version":2}`
	return before, after
}

func BenchmarkDiffBuffers(b *testing.B) {
	a, z := diffObjectDocs()
	before, after := []byte(a), []byte(z)
	for _, mode := range []string{"DiffBytes", "DiffBytesInto"} {
		b.Run(mode, func(b *testing.B) {
			var p Parser
			dst, err := p.DiffBytesInto(nil, before, after)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if mode == "DiffBytes" {
					dst, err = DiffBytes(before, after)
				} else {
					dst, err = p.DiffBytesInto(dst, before, after)
				}
				if err != nil || len(dst) != 1 {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestDiffBytesInto(t *testing.T) {
	const before = `{"a":[1,3],"remove":1}`
	const after = `{"a":[1,{"label":"two"},3],"b.c":[{"id":42}]}`
	var p Parser
	dst := make([]Change, 0, 4)
	a, b := []byte(before), []byte(after)
	changes, err := p.DiffBytesInto(dst, a, b)
	if err != nil || len(changes) != 3 || &changes[0] != &dst[:1][0] {
		t.Fatalf("reuse: %v, %v", changes, err)
	}
	a[0], b[0] = '!', '!'
	saved := append([]Change(nil), changes...)
	if err := p.SetMaxDepth(1); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{`{}`, `[] []`}, {`[[]]`, `[]`}, {`[]`, `[{}]`}} {
		if got, err := p.DiffBytesInto(changes, []byte(pair[0]), []byte(pair[1])); got != nil || err == nil {
			t.Fatalf("invalid pair %v: %v, %v", pair, got, err)
		}
		checkDiff(t, before, after, changes)
	}
	p.Release()
	empty, err := p.DiffBytesInto(changes[:0], []byte(before), []byte(before))
	if err != nil || len(empty) != 0 || cap(empty) != cap(changes) {
		t.Fatalf("empty diff: %v, %v", empty, err)
	}
	for _, old := range changes {
		if old.op != 0 || old.path != "" || old.values != nil {
			t.Fatal("retained stale change")
		}
	}
	got, err := p.EditBytesInto(nil, []byte(before), saved...)
	if err != nil || string(got) != after {
		t.Fatalf("saved changes: %s, %v", got, err)
	}
}

func BenchmarkCreatePatchBuffers(b *testing.B) {
	a, z := diffObjectDocs()
	before, after := []byte(a), []byte(z)
	for _, merge := range []bool{false, true} {
		var p Parser
		name, plain, reuse := "JSON", CreatePatchBytes, p.CreatePatchBytesInto
		if merge {
			name, plain, reuse = "Merge", CreateMergePatchBytes, p.CreateMergePatchBytesInto
		}
		b.Run(name+"/Bytes", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if _, err := plain(before, after); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(name+"/Into", func(b *testing.B) {
			dst, err := reuse(nil, before, after)
			if err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				dst, err = reuse(dst, before, after)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestDiffWideOrder(t *testing.T) {
	before := `{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8,"i":9,"z":{"v":{"n":1}}}`
	after := `{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8,"j":9,"z":{"v":{"n":1.0}}}`
	changes, err := Diff(before, after)
	if err != nil || len(changes) != 3 || changes[0].Path() != "i" || changes[1].Path() != "j" || changes[2].Path() != "z.v.n" {
		t.Fatalf("changes: %v, %v", changes, err)
	}
	checkDiff(t, before, after, changes)
}

func BenchmarkDiffObjects(b *testing.B) {
	before, after := diffObjectDocs()
	for _, mode := range []string{"Diff", "CreatePatch", "CreateMergePatch"} {
		b.Run(mode, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var err error
				switch mode {
				case "Diff":
					_, err = Diff(before, after)
				case "CreatePatch":
					_, err = CreatePatch(before, after)
				case "CreateMergePatch":
					_, err = CreateMergePatch(before, after)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkDiffArray(b *testing.B) {
	var items []string
	for i := 0; i < 3000; i++ {
		items = append(items, strconv.Itoa(i))
	}
	before := "[" + strings.Join(items, ",") + "]"
	for _, tc := range []struct{ name, after string }{
		{"Prepend", "[-1," + before[1:]},
		{"MiddleInsert", strings.Replace(before, ",1500,", ",-1,-2,1500,", 1)},
		{"MiddleDelete", strings.Replace(before, ",1500,", ",", 1)},
		{"Append", before[:len(before)-1] + ",3000]"},
		{"Unchanged", before},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			var changes []Change
			var err error
			for i := 0; i < b.N; i++ {
				changes, err = Diff(before, tc.after)
				if err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(len(changes)), "changes/op")
		})
	}
}

func BenchmarkDiffObjectArray(b *testing.B) {
	const row = `{"id":1,"name":"Alice","meta":{"active":true}}`
	before := "[" + strings.Repeat(row+",", 999) + row + "]"
	after := `[{"id":0},` + before[1:]
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		changes, err := Diff(before, after)
		if err != nil || len(changes) != 1 {
			b.Fatalf("changes=%d, error=%v", len(changes), err)
		}
	}
}

func TestDiff(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		ops           []string
	}{
		{` {"b":"\u0061","a":true}`, `{"a":true,"b":"a"}`, nil},
		{`{"x":1,"x":2}`, `{"x":2}`, nil},
		{`1`, `1.0`, []string{"set:"}},
		{`null`, `[false,1e1000]`, []string{"set:"}},
		{`[0,false,true,3]`, `[0,true]`, []string{"set:[1]", "delete:[3]", "delete:[2]"}},
		{`[]`, `[1,2,null]`, []string{"append:"}},
		{`[1,2,3]`, `[0,1,2,3]`, []string{"insert:[0]"}},
		{`[1,4,5]`, `[1,2,3,4,5]`, []string{"insert:[1]"}},
		{`[1,2,3,4,5]`, `[1,4,5]`, []string{"delete:[2]", "delete:[1]"}},
		{`[1,1]`, `[1,1,1]`, []string{"append:"}},
		{`[1,1,1]`, `[1,1]`, []string{"delete:[2]"}},
		{`{"a.b":[{"x":1},2]}`, `{"a.b":[{"x":2},3,2]}`, []string{`set:["a.b"][0].x`, `insert:["a.b"][1]`}},
		{`[1,{"a":1,"b":2}]`, `[1,null,{"b":2,"a":1}]`, []string{"insert:[1]"}},
		{`[1,2]`, `[1,0,2.0]`, []string{"set:[1]", "append:"}},
		{`{"z":1,"a.b":[{"":true}]}`, `{"a.b":[{"":null},2],"new":{}}`,
			[]string{`set:["a.b"][0][""]`, `append:["a.b"]`, "set:new", "delete:z"}},
		{`{"old":null}`, `{"new":null}`, []string{"set:new", "delete:old"}},
	} {
		changes, err := Diff(tc.before, tc.after)
		if err != nil || len(changes) != len(tc.ops) {
			t.Fatalf("%s -> %s: %v, %v", tc.before, tc.after, changes, err)
		}
		for i, change := range changes {
			if got := change.Operation() + ":" + change.Path(); got != tc.ops[i] {
				t.Fatalf("change %d: %s, want %s", i, got, tc.ops[i])
			}
		}
		checkDiff(t, tc.before, tc.after, changes)
	}
}

func TestDiffMixedObjectStorage(t *testing.T) {
	// Set promotes compact fields to a map. Compare both representations
	// in both directions, including after a nested value changes.
	for _, maps := range []int{0, 1, 2, 3} {
		left := mustParse(t, `[{"a":{"n":1},"b":2}]`)
		right := mustParse(t, `[0,{"b":2,"a":{"n":1}}]`)
		if maps&1 != 0 {
			if err := left.Set("[0].b", 2); err != nil {
				t.Fatal(err)
			}
		}
		if maps&2 != 0 {
			if err := right.Set("[1].b", 2); err != nil {
				t.Fatal(err)
			}
		}
		changes, err := left.Diff(right)
		if err != nil || len(changes) != 1 || changes[0].Operation() != "insert" {
			t.Fatalf("storage %d: %v, %v", maps, changes, err)
		}
		if err := right.Set("[1].a.n", 3); err != nil {
			t.Fatal(err)
		}
		checkDiff(t, mustJSON(t, left), `[0,{"a":{"n":1},"b":2}]`, changes)
		patch, err := left.CreatePatch(right)
		if err != nil {
			t.Fatal(err)
		}
		if err := left.ApplyPatch(patch); err != nil || mustJSON(t, left) != mustJSON(t, right) {
			t.Fatalf("storage %d: %s, %v", maps, patch, err)
		}
	}
}

func checkDiff(t *testing.T, before, after string, changes []Change) {
	t.Helper()
	want, err := Edit(after)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Edit(before, changes...)
	if err != nil || got != want {
		t.Fatalf("Edit(%s): %s, %v; want %s", before, got, err, want)
	}
	var p Parser
	data := []byte(before)
	var dst []byte
	for i := 0; i < 2; i++ {
		dst, err = p.EditBytesInto(dst, data, changes...)
		if err != nil || string(dst) != want || string(data) != before {
			t.Fatalf("EditBytesInto run %d: %s, %v; want %s", i, dst, err, want)
		}
	}
}

func TestDiffSnapshots(t *testing.T) {
	const before = `{"a":[]}`
	const after = `{"a":[{"id":"one"}],"x":{"y":2}}`
	a, b := []byte(before), []byte(after)
	changes, err := DiffBytes(a, b)
	if err != nil || string(a) != before || string(b) != after {
		t.Fatal(err)
	}
	for _, data := range [][]byte{a, b} {
		for i := range data {
			data[i] = '!'
		}
	}
	checkDiff(t, before, after, changes)
	var parser Parser
	target, err := parser.ParseBytes([]byte(after))
	if err != nil {
		t.Fatal(err)
	}
	changes, err = mustParse(t, before).Diff(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := target.Set("x.y", 4); err != nil {
		t.Fatal(err)
	}
	if _, err := parser.ParseBytes([]byte(`{"a":[{"id":"two"}],"x":{"y":3}}`)); err != nil {
		t.Fatal(err)
	}
	checkDiff(t, before, after, changes)
	checkDiff(t, before, after, changes)
}

func TestDiffErrors(t *testing.T) {
	for _, pair := range [][2]string{{`{`, `null`}, {`[]`, `[] []`}} {
		if changes, err := Diff(pair[0], pair[1]); changes != nil || err == nil {
			t.Fatalf("invalid input: %v, %v", changes, err)
		}
	}
	v := NewArray()
	if _, err := v.Diff(nil); !errors.Is(err, ErrNilValue) {
		t.Fatal(err)
	}
	v.data = []*Value{v}
	for _, pair := range [][2]*Value{{v, NewObject()}, {NewObject(), v}} {
		if changes, err := pair[0].Diff(pair[1]); changes != nil || !errors.Is(err, ErrCycle) {
			t.Fatal(changes, err)
		}
	}
}

func FuzzDiffRoundTrip(f *testing.F) {
	f.Add(`{"a":[1,2],"x":null}`, `{"a":[0],"b":true}`)
	f.Add(`[{}]`, `[{"a.b":null},2,3]`)
	f.Add(`false`, `{"":42}`)
	f.Fuzz(func(t *testing.T, before, after string) {
		changes, err := Diff(before, after)
		if !Valid(before) || !Valid(after) {
			if err == nil || changes != nil {
				t.Fatal("accepted invalid input")
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		checkDiff(t, before, after, changes)
		var p Parser
		data := []byte(before)
		buffered, err := p.DiffBytesInto(nil, data, []byte(after))
		if err != nil || len(buffered) != len(changes) {
			t.Fatalf("buffered changes: %v, %v", buffered, err)
		}
		got, err := p.EditBytesInto(nil, data, buffered...)
		want, wantErr := Edit(after)
		if err != nil || wantErr != nil || string(got) != want {
			t.Fatalf("buffered round trip: %s, %v; want %s, %v", got, err, want, wantErr)
		}
	})
}
