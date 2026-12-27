package jtree

import "testing"

func TestCloneLargeSharedLeaves(t *testing.T) {
	var p Parser
	v, err := p.ParseBytes([]byte(`[0,1,2,3,4,5,6,7,8,9,"shared",null,null]`))
	if err != nil {
		t.Fatal(err)
	}
	src := v.data.([]*Value)
	src[11], src[12] = src[10], v
	original := src[10]
	cloned := v.Clone()
	if _, err := p.ParseBytes([]byte(`[0,1,2,3,4,5,6,7,8,9,"change",null,null]`)); err != nil {
		t.Fatal(err)
	}
	arr := cloned.data.([]*Value)
	if arr[10] == original || arr[10] != arr[11] || arr[12] != cloned || arr[10].text != "shared" {
		t.Fatal("clone did not preserve graph identity")
	}
}

func BenchmarkCloneLarge(b *testing.B) {
	doc, _ := diffObjectDocs()
	var p Parser
	v, err := p.ParseBytes([]byte(doc))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = v.Clone()
	}
}
