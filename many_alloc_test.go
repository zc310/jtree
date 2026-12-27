//go:build !race

package jtree

import "testing"

// Under -race, sync.Pool randomly drops the scanner used by json.Valid.
func TestGetManyIntoAllocations(t *testing.T) {
	set, err := CompilePaths("id", "name")
	if err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"id":1,"name":"old"}`)
	dst := make([][]byte, 0, 4)
	if n := testing.AllocsPerRun(100, func() {
		if _, err := set.GetManyInto(dst, data); err != nil {
			t.Fatal(err)
		}
	}); n != 0 {
		t.Fatalf("reuse allocated %v times", n)
	}
}
