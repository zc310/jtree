package jtree

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func TestQuickKeyAllocations(t *testing.T) {
	data := []byte(`{"\u0061":1,"id\ud83d\ude00":2,"中\n文":3}`)
	if n := testing.AllocsPerRun(100, func() {
		if !Exists(data, "中\n文") {
			t.Fatal("missing escaped key")
		}
	}); n != 0 {
		t.Fatalf("escaped key lookup allocated %v times", n)
	}
}

func FuzzQuickKey(f *testing.F) {
	for _, s := range []string{`a\u0062`, `a\"\\`, `中\ud800\udc00`, `\u0000`, `\udfff`, "\xff", `x\n`} {
		f.Add(s, "a")
	}
	f.Fuzz(func(t *testing.T, s, other string) {
		raw := `"` + s + `"`
		var key string
		if json.Unmarshal([]byte(raw), &key) != nil {
			return
		}
		data := []byte(`{` + raw + `:1,"end":2}`)
		for _, k := range []string{key, other, key + "x", "end"} {
			want := ""
			if k == key {
				want = "1"
			} else if k == "end" {
				want = "2"
			}
			if got := string(GetRaw(data, k)); got != want {
				t.Fatalf("%q key %q: got %q want %q", data, k, got, want)
			}
		}
	})
}

func BenchmarkQuickKeys(b *testing.B) {
	for _, tc := range []struct{ name, prefix, key, value string }{
		{"Plain", `field`, "field99", `:1`},
		{"Spaced", `field`, "field99", " : 1234567890 \n"},
		{"Number", `field`, "field99", `:1234567890`},
		{"String", `field`, "field99", `:"abc"`},
		{"Escaped", `\u0066ield`, "field99", `:1`},
		{"Surrogate", `id\ud83d\ude00`, "id😀99", `:1`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var doc strings.Builder
			doc.WriteByte('{')
			for i := 0; i < 100; i++ {
				if i != 0 {
					doc.WriteByte(',')
				}
				doc.WriteString(`"` + tc.prefix + strconv.Itoa(i) + `"` + tc.value)
			}
			doc.WriteByte('}')
			data := []byte(doc.String())
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if !Exists(data, tc.key) {
					b.Fatal("missing key")
				}
			}
		})
	}
}

func BenchmarkQuickEscapes(b *testing.B) {
	for _, tc := range []struct{ name, raw string }{
		{"Simple", `"line\n\"quoted\"\\path\tend"`},
		{"Unicode", `"\u4e2d\u6587\ud83d\ude00"`},
	} {
		data := []byte(tc.raw)
		b.Run(tc.name+"/Bytes", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if len(GetBytes(data)) == 0 {
					b.Fatal("empty")
				}
			}
		})
		b.Run(tc.name+"/String", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if GetString(data) == "" {
					b.Fatal("empty")
				}
			}
		})
	}
}

func BenchmarkUnicodeArray(b *testing.B) {
	doc := `[` + strings.Repeat(`"\u4e2d\u6587\ud83d\ude00",`, 500) + `null]`
	var p Parser
	for i := 0; i < b.N; i++ {
		if _, err := p.Parse(doc); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSmallMapMarshal(b *testing.B) {
	v := NewObject()
	for _, key := range []string{"z", "b", "c", "a"} {
		if err := v.Set(key, 1); err != nil {
			b.Fatal(err)
		}
	}
	buf := make([]byte, 0, 64)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := v.MarshalTo(buf[:0]); err != nil {
			b.Fatal(err)
		}
	}
}

func TestQuickEscapes(t *testing.T) {
	for _, raw := range []string{`"plain"`, `"中文"`, `123`, `true`} {
		data := []byte(raw)
		got := GetString(data)
		for i := range data {
			data[i] = '!'
		}
		if got != strings.Trim(raw, `"`) {
			t.Errorf("GetString retained input for %s", raw)
		}
	}
	for _, raw := range []string{`"\u0000\n\/"`, `"\uD800\uD800\uDC00"`, `"\udfff\u0000"`,
		`"\uFFFF\u1234"`, `"中\u6587"`, `"\uD83D\uDE00"`, `"\u12"`, `"\uZZZZ"`, `"\q"`, "\"\xff\\n\""} {
		var want string
		err := json.Unmarshal([]byte(raw), &want)
		data := []byte(raw)
		got, text := GetBytes(data), GetString(data)
		data[1] = '!'
		if (got == nil) != (err != nil) || string(got) != want || text != want {
			t.Errorf("%q: bytes=%q string=%q want=%q err=%v", raw, got, text, want, err)
		}
	}
}

func TestMarshalMapKeyBuffer(t *testing.T) {
	v := NewObject()
	want := make(map[string]int)
	for i, k := range []string{"z", "x", "d", "c", "a", "b", "y", "w", "v", "u"} {
		want[k] = i
		if err := v.Set(k, i); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(want)
		if err != nil || mustJSON(t, v) != string(encoded) {
			t.Fatalf("%d keys: got %s, want %s", i+1, mustJSON(t, v), encoded)
		}
	}
}
