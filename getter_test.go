package jtree

import (
	"reflect"
	"testing"
)

func TestConvenienceGetters(t *testing.T) {
	v, err := Parse(`{"n":42,"s":"42","b":false,"f":1.5,"null":null,
		"big":9223372036854775808,"huge":1e999,"a":[{"n":0},null],"empty":[]}`)
	if err != nil {
		t.Fatal(err)
	}
	if v.GetInt("n") != 42 || v.GetInt64("n") != 42 || v.GetString("s") != "42" ||
		v.GetFloat("f") != 1.5 || v.GetBool("b", true) || Get(v, "a[0].n", 7) != 0 {
		t.Fatal("unexpected scalar result")
	}
	for _, path := range []string{"missing", "a[", "n.x", "null", "big", "s", "f", "b"} {
		if got := v.GetInt(path, 7); got != 7 {
			t.Errorf("GetInt(%q) = %d, want 7", path, got)
		}
	}
	if v.GetInt64("big", -1) != -1 || v.GetFloat("huge", -1) != -1 ||
		(*Value)(nil).GetString("", "fallback") != "fallback" || v.GetString("n") != "" {
		t.Fatal("unexpected fallback")
	}
	a := v.GetArray("a")
	if len(a) != 2 || a[1].kind != KindNull || v.GetArray("empty") == nil || v.GetArray("n") != nil {
		t.Fatal("unexpected array result")
	}
	first := a[0]
	a[0] = nil
	if v.GetArray("a")[0] != first || Get[*Value](first, "") != first {
		t.Fatal("expected independent slice with shared nodes")
	}
}

func TestGenericGet(t *testing.T) {
	type user struct{ Name string }
	v, err := Parse(`{"users":[{"name":"Ada"}],"ids":[1,2],"bad":[1,"2"],"nulls":[1,null],
		"tags":["go"],"numbers":[1.5],"flags":[true],"config":{"x":"y"}}`)
	if err != nil {
		t.Fatal(err)
	}
	check := func(got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %#v, want %#v", got, want)
		}
	}
	check(Get[[]user](v, "users"), []user{{"Ada"}})
	check(Get[map[string]string](v, "config"), map[string]string{"x": "y"})
	check(Get[[]int](v, "ids"), []int{1, 2})
	check(Get[[]int64](v, "ids"), []int64{1, 2})
	check(Get[[]float64](v, "numbers"), []float64{1.5})
	check(Get[[]string](v, "tags"), []string{"go"})
	check(Get[[]bool](v, "flags"), []bool{true})
	check(Get(v, "bad", []int{9}), []int{9})
	check(Get[[]int](v, "nulls"), []int(nil))
	check(Get[[]uint](v, "nulls"), []uint(nil))
	check(Get[[]int32](v, "bad"), []int32(nil))
	check(Get(v, "ids", [1]int{9}), [1]int{9})
}
