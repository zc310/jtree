package jtree_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/zc310/jtree"
)

var (
	benchmarkTreeValue *jtree.Value
	benchmarkRaw       any
	benchmarkString    string
	benchmarkBytes     []byte
)

func BenchmarkQuickLarge(b *testing.B) {
	data := benchmarkDocument(b, 10000)
	for _, tc := range []struct {
		name string
		keys []string
		want string
	}{
		{"First", []string{"items", "0", "name"}, "item-0"},
		{"Last", []string{"items", "9999", "name"}, "item-9999"},
		{"Missing", []string{"missing"}, ""},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if got := jtree.GetBytes(data, tc.keys...); string(got) != tc.want {
					b.Fatalf("got %q", got)
				}
			}
		})
	}
}

func benchmarkDocument(b *testing.B, count int) []byte {
	b.Helper()
	type item struct {
		ID       int               `json:"id"`
		SKU      string            `json:"sku"`
		Name     string            `json:"name"`
		Price    int               `json:"price"`
		Quantity int               `json:"quantity"`
		Tags     []string          `json:"tags"`
		Details  map[string]string `json:"details"`
	}
	items := make([]item, count)
	for i := range items {
		items[i] = item{
			ID:       i,
			SKU:      fmt.Sprintf("sku-%05d", i),
			Name:     fmt.Sprintf("item-%d", i),
			Price:    1000 + i,
			Quantity: i%5 + 1,
			Tags:     []string{"regular", "online"},
			Details:  map[string]string{"category": "books", "currency": "USD"},
		}
	}
	doc := struct {
		RequestID string `json:"request_id"`
		Customer  struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"customer"`
		Items []item `json:"items"`
	}{
		RequestID: "req-123456789",
		Items:     items,
	}
	doc.Customer.Name = "Alice"
	doc.Customer.Email = "alice@example.com"
	data, err := json.Marshal(doc)
	if err != nil {
		b.Fatal(err)
	}
	return data
}

func BenchmarkSmallValues(b *testing.B) {
	data := []byte("[1,2,3]")
	b.Run("ParseBytes", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			benchmarkTreeValue, _ = jtree.ParseBytes(data)
		}
	})
	for _, tc := range []struct {
		name  string
		value any
	}{{"int", 1}, {"string", "hello"}, {"float", 1e21}} {
		b.Run("Set/"+tc.name, func(b *testing.B) {
			v := jtree.NewObject()
			for i := 0; i < b.N; i++ {
				if err := v.Set("a", tc.value); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkParserReuse(b *testing.B) {
	small := []byte(`{"name":"first","count":12345,"values":[1,2,3],"nested":{"text":"value"}}`)
	large := benchmarkDocument(b, 1000)
	for _, tc := range []struct {
		name         string
		data         []byte
		text, number string
	}{
		{"small", small, "name", "count"},
		{"large", large, "customer.name", "items[0].price"},
	} {
		for _, mode := range []string{"parse", "read", "clone"} {
			b.Run(tc.name+"/"+mode, func(b *testing.B) {
				var p jtree.Parser
				v, err := p.ParseBytes(tc.data)
				if err != nil || v.GetString(tc.text) == "" || v.GetInt64(tc.number) == 0 {
					b.Fatalf("invalid benchmark input or path: %v", err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					v, err := p.ParseBytes(tc.data)
					if err != nil {
						b.Fatal(err)
					}
					switch mode {
					case "read":
						benchmarkString = v.GetString(tc.text)
						v.GetInt64(tc.number)
						v.GetFloat(tc.number)
					case "clone":
						benchmarkTreeValue = v.Clone()
					}
				}
			})
		}
	}
}

func BenchmarkParserArrayLengths(b *testing.B) {
	long := "[" + strings.Repeat("1,", 4095) + "1]"
	for _, tc := range []struct{ name, second string }{
		{"Fixed", long}, {"Alternating", "[1]"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var p jtree.Parser
			docs := [2]string{long, tc.second}
			if _, err := p.Parse(long); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := p.Parse(docs[i%2]); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkChangingKeys(b *testing.B) {
	data := []byte("[" + strings.Repeat(`{"id":1,"sku":"a","qty":2},{"qty":3,"sku":"b","id":2},`, 100) + `null]`)
	b.Run("jtree", func(b *testing.B) {
		var p jtree.Parser
		b.SetBytes(int64(len(data)))
		for i := 0; i < b.N; i++ {
			v, err := p.ParseBytes(data)
			if err != nil {
				b.Fatal(err)
			}
			benchmarkTreeValue = v
		}
	})
}

func BenchmarkJSON(b *testing.B) {
	for _, size := range []struct {
		name  string
		items int
	}{
		{"small", 3},
		{"medium", 100},
		{"large", 1000},
	} {
		data := benchmarkDocument(b, size.items)
		b.Run(fmt.Sprintf("%s_%dB", size.name, len(data)), func(b *testing.B) {
			tree, err := jtree.ParseBytes(data)
			if err != nil {
				b.Fatal(err)
			}
			// Check the selected field before timing the implementation.
			field, found, err := tree.Get("items[2].name")
			if err != nil || !found {
				b.Fatalf("field: found=%v err=%v", found, err)
			}
			if _, err := field.String(); err != nil {
				b.Fatal(err)
			}

			b.Run("Parse/jtree", func(b *testing.B) {
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					v, err := jtree.ParseBytes(data)
					if err != nil {
						b.Fatal(err)
					}
					benchmarkTreeValue = v
				}
			})
			b.Run("Parse/jtree-reused-parser", func(b *testing.B) {
				var parser jtree.Parser
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					v, err := parser.ParseBytes(data)
					if err != nil {
						b.Fatal(err)
					}
					benchmarkTreeValue = v
				}
			})
			b.Run("Parse/jtree-string", func(b *testing.B) {
				text := string(data)
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					v, err := jtree.Parse(text)
					if err != nil {
						b.Fatal(err)
					}
					benchmarkTreeValue = v
				}
			})
			b.Run("Parse/stdlib-raw", func(b *testing.B) {
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					decoder := json.NewDecoder(bytes.NewReader(data))
					decoder.UseNumber()
					var value, extra any
					if err := decoder.Decode(&value); err != nil {
						b.Fatal(err)
					}
					if err := decoder.Decode(&extra); err != io.EOF {
						b.Fatalf("expected EOF, got %v", err)
					}
					benchmarkRaw = value
				}
			})

			b.Run("Read/jtree-path", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					value, found, err := tree.Get("items[2].name")
					if err != nil || !found {
						b.Fatal("field not found", err)
					}
					benchmarkString, err = value.String()
					if err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("Read/jtree-segments", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					array, found, err := tree.Lookup("items")
					if err != nil || !found {
						b.Fatal("array not found", err)
					}
					item, found, err := array.At(2)
					if err != nil || !found {
						b.Fatal("item not found", err)
					}
					value, found, err := item.Lookup("name")
					if err != nil || !found {
						b.Fatal("field not found", err)
					}
					benchmarkString, err = value.String()
					if err != nil {
						b.Fatal(err)
					}
				}
			})

			b.Run("ParseAndRead/jtree", func(b *testing.B) {
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					v, err := jtree.ParseBytes(data)
					if err != nil {
						b.Fatal(err)
					}
					value, found, err := v.Get("items[2].name")
					if err != nil || !found {
						b.Fatal("field not found", err)
					}
					benchmarkString, err = value.String()
					if err != nil {
						b.Fatal(err)
					}
				}
			})

			b.Run("Marshal/jtree-json", func(b *testing.B) {
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					var err error
					benchmarkBytes, err = json.Marshal(tree)
					if err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("Marshal/jtree-direct", func(b *testing.B) {
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					var err error
					benchmarkBytes, err = tree.MarshalJSON()
					if err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}

func BenchmarkJSONIO(b *testing.B) {
	data := benchmarkDocument(b, 100)
	v, err := jtree.ParseBytes(data)
	if err != nil {
		b.Fatal(err)
	}
	for _, writerTo := range []bool{true, false} {
		b.Run(fmt.Sprintf("Decode/WriterTo=%t", writerTo), func(b *testing.B) {
			r := bytes.NewReader(data)
			var src io.Reader = r
			if !writerTo {
				src = struct{ io.Reader }{r}
			}
			for i := 0; i < b.N; i++ {
				r.Reset(data)
				benchmarkTreeValue, err = jtree.Decode(src)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	b.Run("MarshalTo", func(b *testing.B) {
		buf := make([]byte, 0, len(data))
		for i := 0; i < b.N; i++ {
			buf, err = v.MarshalTo(buf[:0])
			if err != nil {
				b.Fatal(err)
			}
		}
		benchmarkBytes = buf
	})
	b.Run("Encode", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if err := v.Encode(io.Discard); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkMarshalParallel(b *testing.B) {
	for _, size := range []struct {
		name  string
		items int
	}{
		{"small", 3},
		{"medium", 100},
		{"large", 1000},
	} {
		data := benchmarkDocument(b, size.items)
		value, err := jtree.ParseBytes(data)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprintf("%s_%dB", size.name, len(data)), func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					output, err := json.Marshal(value)
					if err != nil {
						b.Error(err)
						return
					}
					if len(output) == 0 {
						b.Error("empty JSON output")
						return
					}
				}
			})
		})
	}
}
