package jtree

import (
	"strings"
	"testing"
)

func BenchmarkEdit(b *testing.B) {
	for _, tc := range []struct{ name, input string }{
		{"small", `{"user":{"id":1},"ok":true}`},
		{"large", `{"user":{"id":1},"rows":[` + strings.Repeat(`{"name":"Alice","id":123},`, 500) + `null]}`},
	} {
		data := []byte(tc.input)
		for _, op := range []string{"SetBytes", "DeleteBytes", "TreeSet", "TreeDelete"} {
			b.Run(tc.name+"/"+op, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					var err error
					switch op {
					case "SetBytes":
						_, err = SetBytes(data, "user.id", 42)
					case "DeleteBytes":
						_, err = DeleteBytes(data, "user.id")
					default:
						v, e := ParseBytes(data)
						if e != nil {
							b.Fatal(e)
						}
						if op == "TreeSet" {
							err = v.Set("user.id", 42)
						} else {
							_, err = v.Delete("user.id")
						}
						if err == nil {
							_, err = v.MarshalTo(nil)
						}
					}
					if err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
