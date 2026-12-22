package jtree

import (
	"strings"
	"testing"
)

func TestQuickPrimitiveBoundaries(t *testing.T) {
	for n := 0; n <= 16; n++ {
		prefix := strings.Repeat("x", n)
		for _, tail := range []string{``, `\"`, `\\`, `\\\"`, `\",`, `中`} {
			raw := `"` + prefix + tail + `"`
			doc := []byte("{\n\t\"first\" : " + raw + " ,\r\n\"last\": -1.23e+4 }")
			if string(GetRaw(doc, "first")) != raw || string(GetRaw(doc, "last")) != "-1.23e+4" {
				t.Fatalf("incorrect token boundary in %q", doc)
			}
			if Exists([]byte(raw[:len(raw)-1])) {
				t.Fatalf("accepted truncated string %q", raw)
			}
		}
	}
}

func TestQuickQuoteBoundary(t *testing.T) {
	for n := 0; n <= 32; n++ {
		prefix := strings.Repeat("x", n)
		for _, suffix := range []string{`\"}]`, `\\`, `\\\"}`, `\\\\`} {
			raw := `"` + prefix + suffix + `"`
			data := []byte(`{"skip":[` + raw + `],"中":` + raw + `,"end":42}`)
			if string(GetRaw(data, "中")) != raw || GetInt(data, "end") != 42 {
				t.Fatalf("failed to scan %s", data)
			}
		}
	}
}

func TestQuickBlockScan(t *testing.T) {
	for pad := 0; pad < 64; pad++ {
		for _, text := range []string{`"[{}]]"`, `"a\\\"}["`, `"` + strings.Repeat("}", 130) + `"`, `"\u005b"`} {
			value := `[` + strings.Repeat(" ", pad) + strings.Repeat(`{"a":[`+text+`,{}]},`, 12) + `0]`
			data := []byte(value + `,42]`)
			s := quickScanner{data: data}
			if !s.skipContainer(1) || s.pos != len(value) {
				t.Fatalf("pad=%d text=%s: got end %d, want %d", pad, text, s.pos, len(value))
			}
			s = quickScanner{data: data[:len(value)-1]}
			if s.skipContainer(1) {
				t.Fatal("accepted truncated array")
			}
		}
	}
	s := quickScanner{data: []byte(strings.Repeat("[", jsonMaxNestingDepth+1) + strings.Repeat("]", jsonMaxNestingDepth+1))}
	if s.skipContainer(0) {
		t.Fatal("exceeded nesting limit")
	}
}

func TestQuick(t *testing.T) {
	data := []byte(` {"skip":[{"x":"}\""}], "a.b":[null,{"\u0030":"42","":true}],"a.b":0, INVALID`)
	if GetInt(data, "a.b", "1", "0") != 42 || !GetBool(data, "a.b", "1", "") || !Exists(data, "a.b", "0") || string(GetRaw(data, "a.b", "0")) != "null" || GetBytes(data, "a.b", "0") != nil {
		t.Fatal("nested lookup or early return failed")
	}
	if GetString([]byte(`"a\n\u4e2d"`)) != "a\n中" || GetString([]byte(`123`)) != "123" || GetString([]byte(`false`)) != "false" ||
		GetInt([]byte(`true`)) != 1 || GetInt64([]byte(`"9223372036854775807"`)) != 9223372036854775807 ||
		GetInt64([]byte(`9223372036854775808`)) != 0 || GetFloat([]byte(`"1e2"`)) != 100 ||
		!GetBool([]byte(`1`)) || !GetBool([]byte(`"true"`)) || GetBool([]byte(`"bad"`)) {
		t.Fatal("scalar conversion failed")
	}
	for _, key := range []string{"-1", "1", "x", ""} {
		if Exists([]byte(`[0]`), key) {
			t.Errorf("unexpected index %q", key)
		}
	}
	for _, bad := range []string{"", `[`, `{"k":`, `"abc\`, `{"a":1,}`} {
		if Exists([]byte(bad)) {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestQuickSkipsUncheckedTokens(t *testing.T) {
	data := []byte(`{"a":1e,"b":"\q","c":3}`)
	if GetInt(data, "c") != 3 || GetBytes(data, "b") != nil {
		t.Fatal("skipped tokens should not prevent lookup; invalid escapes must fail decoding")
	}
}

func TestQuickSkipContainer(t *testing.T) {
	data := []byte(` [ {"a":[{"b":"}]\"[{"}, "ends\\"]}, [1, {"c":"]"}], 42 ] `)
	if GetInt(data, "2") != 42 || string(GetRaw(data, "1")) != `[1, {"c":"]"}]` {
		t.Fatal("incorrect boundary after nested sibling")
	}
	for _, input := range []string{`[{"a":"\`, `[{"a":[1,2]`, `[["]"], {"x":"`} {
		if Exists([]byte(input), "2") {
			t.Fatalf("found index after truncated container: %q", input)
		}
	}
}

func TestQuickOwnership(t *testing.T) {
	data := []byte(` ["abc", 2] `)
	raw := GetRaw(data)
	b := GetBytes(data, "0")
	text := GetString(data, "0")
	if string(raw) != `["abc", 2]` || string(b) != "abc" {
		t.Fatal("wrong slice")
	}
	data[3] = 'x'
	if b[0] != 'x' || raw[2] != 'x' || text != "abc" {
		t.Fatal("unexpected ownership")
	}
}
