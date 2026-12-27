package jtree

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
	"testing"
)

func TestPathSetReuse(t *testing.T) {
	set, err := CompilePaths("user.id", "user.id", "items[-1]", "note")
	if err != nil {
		t.Fatal(err)
	}
	dst := make([][]byte, 0, 4)
	first, err := set.GetManyInto(dst, []byte(`{"user":{"id":1},"items":[0,1],"note":null}`))
	if err != nil || len(first) != 4 || string(first[0]) != "1" || string(first[1]) != "1" ||
		string(first[2]) != "1" || string(first[3]) != "null" {
		t.Fatalf("first: %q, %v", first, err)
	}
	if bad, err := set.GetManyInto(first, []byte(`{} []`)); err == nil || bad != nil || string(first[0]) != "1" {
		t.Fatalf("invalid input: %q, %v", bad, err)
	}
	second, err := set.GetManyInto(first[:0], []byte(`{"user":{},"user":{"id":2},"items":[3]}`))
	if err != nil || &second[0] != &first[0] || second[0] != nil || second[1] != nil ||
		string(second[2]) != "3" || second[3] != nil {
		t.Fatalf("second: %q, %v", second, err)
	}
	if _, err := CompilePaths("id", "a["); !errors.Is(err, ErrInvalidPath) {
		t.Fatal(err)
	}
	var empty PathSet
	if out, err := empty.GetMany([]byte("null")); err != nil || len(out) != 0 {
		t.Fatalf("empty set: %q, %v", out, err)
	}
}

func TestPathSetShrink(t *testing.T) {
	full, err := CompilePaths("", "id", "name")
	if err != nil {
		t.Fatal(err)
	}
	one, err := CompilePaths("id")
	if err != nil {
		t.Fatal(err)
	}
	old := []byte(`{"id":1,"name":"old"}`)
	next := []byte(`{"id":2}`)
	dst := make([][]byte, 3)
	for i := 0; i < 2; i++ {
		if _, err := full.GetManyInto(dst, old); err != nil {
			t.Fatal(err)
		}
		out, err := one.GetManyInto(dst[:0], next)
		if err != nil || len(out) != 1 || string(dst[0]) != "2" || dst[1] != nil || dst[2] != nil {
			t.Fatalf("shrink: %q, %v", dst, err)
		}
		if out, err = (PathSet{}).GetManyInto(out, next); err != nil || len(out) != 0 || dst[0] != nil {
			t.Fatalf("empty: %q, %v", dst, err)
		}
	}
}

func TestPathSetConcurrent(t *testing.T) {
	paths := make([]string, 130)
	for i := range paths {
		paths[i] = "k" + strconv.Itoa(i)
	}
	set, err := CompilePaths(paths...)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"1", "2", "3"} {
		id := id
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			data := []byte(`{"k0":0,"k64":64,"k129":` + id + `,"k129":0,"k64":0}`)
			for i := 0; i < 100; i++ {
				raw, err := set.GetMany(data)
				if err != nil || string(raw[0]) != "0" || string(raw[64]) != "64" || string(raw[129]) != id {
					t.Fatalf("unexpected selection: %q, %v", raw, err)
				}
			}
		})
	}
}

func TestBatchPrefixBoundaries(t *testing.T) {
	tail := strings.Repeat(`,{"s":"\"}]","a":[1,2]}`, 20)
	for _, suffix := range []string{"", tail} {
		arr := `[1, 2 ` + suffix + ` ]`
		obj := `{"x":1, "x":2,"skip":` + arr + `}`
		body := `{"obj":` + obj + `,"a":` + arr + `,"last":3,"last":4}`
		data := []byte(" \n" + body + " \r\n")
		got, err := GetMany(data, "", "obj", "obj.x", "obj.x", "a", "a[1]", "last")
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range []string{body, obj, "1", "1", arr, "2", "3"} {
			if string(got[i]) != want || cap(got[i]) != len(got[i]) {
				t.Fatalf("result %d: %q, want %q", i, got[i], want)
			}
		}
	}
	if got, err := GetMany([]byte(`{"x":1,"tail":[2,]}`), "x"); err == nil || got != nil {
		t.Fatal("accepted malformed suffix")
	}
}

func TestBatchNegativeOffsets(t *testing.T) {
	min := -int(^uint(0)>>1) - 1
	indexes := []int{0, 3, 512, -1, -2, -4, -5, -511, -512, -513, -1000000, min}
	for _, n := range []int{0, 1, 4, 5, 6, 511, 512, 513, 514, 1026, 1031} {
		values := make([]string, n)
		for i := range values {
			values[i] = `{"id":` + strconv.Itoa(i) + `}`
		}
		data := []byte(`{"a":[` + strings.Join(values, " ,\n ") + `],"end":true}`)
		for _, distance := range []int{1, 4, 5, 512, 513, 1000000} {
			paths := []string{"end"}
			want := []string{"true"}
			for _, index := range indexes {
				if index != min && index < -distance {
					continue
				}
				paths = append(paths, "a["+strconv.Itoa(index)+"].id")
				if index < 0 {
					index += n
				}
				value := ""
				if index >= 0 && index < n {
					value = strconv.Itoa(index)
				}
				want = append(want, value)
			}
			got, err := GetMany(data, paths...)
			if err != nil {
				t.Fatal(err)
			}
			for i, raw := range got {
				if string(raw) != want[i] || (raw == nil) != (want[i] == "") {
					t.Fatalf("length %d distance %d path %s: got %q want %q", n, distance, paths[i], raw, want[i])
				}
			}
		}
	}
}

func TestBatchTerminalViews(t *testing.T) {
	doc := `{"a":{"b":[{"id":1,"tail":true},2]},"end":3}`
	data := []byte("\t" + doc + "\n")
	for _, paths := range [][]string{{""}, {"a.b[0].id"}, {"a.b[0].id", "a"}, {"a.b[0].id", "end"}, {"a.b[0].id", ""}} {
		out, err := GetMany(data, paths...)
		if err != nil {
			t.Fatal(err)
		}
		for i, path := range paths {
			want := map[string]string{"": doc, "a": `{"b":[{"id":1,"tail":true},2]}`, "a.b[0].id": "1", "end": "3"}[path]
			if string(out[i]) != want {
				t.Fatalf("%v: %s = %s", paths, path, out[i])
			}
		}
	}
}

func BenchmarkBatchPrefix(b *testing.B) {
	obj := `{"id":1,"name":"go",` + strings.Repeat(`"other":42,`, 999) + `"end":2}`
	arr := `[1,2,` + strings.Repeat(`42,`, 999) + `3]`
	for _, tc := range []struct {
		name, doc, first, second string
	}{
		{"Object", obj, "id", "name"},
		{"Root", obj, "", ""},
		{"NestedPrefix", `{"obj":` + obj + `,"end":3}`, "obj.id", "obj.name"},
		{"Nested", `{"obj":` + obj + `,"end":3}`, "obj.id", "end"},
		{"Array", arr, "[0]", "[1]"},
		{"Negative", arr, "[0]", "[-1]"},
		{"Last", arr, "[-1]", "[-2]"},
		{"Distant", arr, "[-100]", "[-500]"},
		{"Overrun", arr, "[-1]", "[-1000000]"},
		{"Missing", obj, "id", "absent"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			set, err := CompilePaths(tc.first, tc.second)
			if err != nil {
				b.Fatal(err)
			}
			data := []byte(tc.doc)
			dst := make([][]byte, 2)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := set.GetManyInto(dst, data); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkBatchLookup(b *testing.B) {
	data := []byte(`{"user":{"name":"Alice","id":123,"active":true},"items":[1,2,3]}`)
	paths := []string{"user.name", "user.id", "user.active", "items[-1]"}
	set, err := CompilePaths(paths...)
	if err != nil {
		b.Fatal(err)
	}
	for _, mode := range []string{"GetMany", "Compiled", "Reuse"} {
		b.Run(mode, func(b *testing.B) {
			b.ReportAllocs()
			var dst [][]byte
			for i := 0; i < b.N; i++ {
				switch mode {
				case "GetMany":
					dst, err = GetMany(data, paths...)
				case "Compiled":
					dst, err = set.GetMany(data)
				case "Reuse":
					dst, err = set.GetManyInto(dst, data)
				}
				if err != nil || len(dst) != len(paths) {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestGetMany(t *testing.T) {
	data := []byte(` {"a":[1,2,3,{"b.c":null}],"a":[],"\u0078":"yes"} `)
	got, err := GetMany(data, "", "a", "a[1]", "a[-2]", `a[-1]["b.c"]`, "x", "x", "a[-5]", "x.y", "missing")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{string(data[1 : len(data)-1]), `[1,2,3,{"b.c":null}]`, "2", "3", "null", `"yes"`, `"yes"`, "", "", ""}
	if len(got) != len(want) {
		t.Fatal(len(got))
	}
	for i, raw := range got {
		if string(raw) != want[i] || (raw == nil) != (want[i] == "") || cap(raw) != len(raw) {
			t.Errorf("result %d: %q, want %q", i, raw, want[i])
		}
	}
	if &got[0][0] != &data[1] {
		t.Fatal("expected view of original data")
	}
	if result, err := GetMany(data, "x", "a["); result != nil || !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("bad path: %q, %v", result, err)
	}
	if result, err := GetMany([]byte(`{"a":1} []`), "a"); result != nil || err == nil {
		t.Fatalf("bad input: %q, %v", result, err)
	}
}

func FuzzGetMany(f *testing.F) {
	f.Add(`{"a":[1,2]}`, "a[-1]")
	f.Add(`[[1,2],[3]]`, "[-2][0]")
	f.Add(`{"a":[],"a":[1]}`, "a")
	f.Fuzz(func(t *testing.T, input, path string) {
		data := []byte(input)
		got, err := GetMany(data, "", path, path)
		if err != nil {
			return
		}
		if len(got) != 3 || !ValidBytes(got[0]) || string(got[1]) != string(got[2]) ||
			got[1] != nil && !ValidBytes(got[1]) {
			t.Fatalf("invalid selections: %q", got)
		}
		set, err := CompilePaths("", path, path)
		if err != nil {
			t.Fatal(err)
		}
		dst := [][]byte{data, data, data}
		for _, doc := range [][]byte{data, []byte("null"), data} {
			dst, err = set.GetManyInto(dst, doc)
			if err != nil {
				t.Fatal(err)
			}
			for i, raw := range dst {
				want := got[i]
				if string(doc) == "null" {
					want = nil
					if i == 0 || path == "" {
						want = doc
					}
				}
				if !bytes.Equal(raw, want) || (raw == nil) != (want == nil) {
					t.Fatalf("result %d: %q, want %q", i, raw, want)
				}
			}
		}
	})
}
