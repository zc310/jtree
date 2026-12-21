package jtree

import (
	"strconv"
	"strings"
	"testing"
)

func BenchmarkQuickShapes(b *testing.B) {
	var wide strings.Builder
	wide.WriteByte('{')
	for i := 0; i < 50000; i++ {
		wide.WriteString(`"field` + strconv.Itoa(i) + `":123,`)
	}
	wide.WriteString(`"target":42}`)
	text := strings.Repeat("x", 1<<20)
	for name, input := range map[string]string{
		"Wide":       wide.String(),
		"Text":       `{"text":"` + text + `","target":42}`,
		"NestedText": `{"obj":{"text":"` + text + `"},"target":42}`,
	} {
		data := []byte(input)
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if GetInt(data, "target") != 42 {
					b.Fatal()
				}
			}
		})
	}
}

var quickStringResult string

func BenchmarkQuick(b *testing.B) {
	data := []byte(`{"skip":[1,2],"user":{"id":42,"name":"Tom"}}`)
	b.Run("GetInt", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if GetInt(data, "user", "id") != 42 {
				b.Fatal()
			}
		}
	})
	b.Run("GetBytes", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if string(GetBytes(data, "user", "name")) != "Tom" {
				b.Fatal()
			}
		}
	})
	b.Run("GetString", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			quickStringResult = GetString(data, "user", "name")
		}
	})
}
