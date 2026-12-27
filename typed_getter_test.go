package jtree

import (
	"testing"
	"time"
)

func TestUint64AndTimeGetters(t *testing.T) {
	v, err := Parse(`{"id":18446744073709551615,"bad":[-1,1.2,18446744073709551616,"1",null],"created":"2026-02-01T10:20:30.123+08:00"}`)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 2, 1, 2, 20, 30, 123000000, time.UTC)
	if v.GetUint64("id") != ^uint64(0) || !v.GetTime("created").Equal(want) {
		t.Fatal("lost integer precision or time zone")
	}
	for _, path := range []string{"bad[0]", "bad[1]", "bad[2]", "bad[3]", "bad[4]", "missing", "["} {
		if v.GetUint64(path, 42) != 42 || v.GetTime(path, want) != want {
			t.Fatalf("default at %q", path)
		}
	}
}
