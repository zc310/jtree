package jtree

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestFormatting(t *testing.T) {
	const input = " \t" + `{ "z": [1.20e+03, -0], "a": "x  \" y\u0020", "a" : {} }` + "\r\n "
	const compact = `{"z":[1.20e+03,-0],"a":"x  \" y\u0020","a":{}}`
	const pretty = `{
  "z": [
    1.20e+03,
    -0
  ],
  "a": "x  \" y\u0020",
  "a": {}
}`
	if got, err := Compact(input); err != nil || got != compact {
		t.Fatalf("Compact: %q, %v", got, err)
	}
	if got, err := Pretty(input); err != nil || got != pretty {
		t.Fatalf("Pretty: %q, %v", got, err)
	}
	for _, tc := range []struct {
		text, indent, want string
	}{
		{`[1,2]`, "\t", "[\n\t1,\n\t2\n]"},
		{`[1]`, "", "[\n1\n]"},
		{" null \n", " ", "null"},
		{` " a b " `, "  ", `" a b "`},
		{`[{},[]]`, " ", "[\n {},\n []\n]"},
	} {
		if got, err := Pretty(tc.text, tc.indent); err != nil || got != tc.want {
			t.Errorf("Pretty(%q): %q, %v", tc.text, got, err)
		}
	}
	data := []byte(input)
	small, err := CompactBytes(data)
	if err != nil || string(data) != input {
		t.Fatalf("CompactBytes: %q, %v", data, err)
	}
	large, err := PrettyBytes(data)
	if err != nil || string(data) != input {
		t.Fatalf("PrettyBytes: %q, %v", data, err)
	}
	for i := range data {
		data[i] = '!'
	}
	if string(small) != compact || string(large) != pretty {
		t.Fatalf("unexpected or aliased results: %q, %q", small, large)
	}
}

func TestFormatErrors(t *testing.T) {
	for _, text := range []string{"", " \n", `{} []`, `{"x":}`, `[1,]`, `"\q"`, "null\u00a0"} {
		if got, err := Compact(text); got != "" || err == nil {
			t.Errorf("Compact(%q): %q, %v", text, got, err)
		}
		if got, err := Pretty(text); got != "" || err == nil {
			t.Errorf("Pretty(%q): %q, %v", text, got, err)
		}
		if got, err := CompactBytes([]byte(text)); got != nil || err == nil {
			t.Errorf("CompactBytes(%q): %q, %v", text, got, err)
		}
		if got, err := PrettyBytes([]byte(text)); got != nil || err == nil {
			t.Errorf("PrettyBytes(%q): %q, %v", text, got, err)
		}
	}
	for _, args := range [][]string{{"--"}, {"\n"}, {" ", " "}} {
		if got, err := PrettyBytes([]byte(`[1]`), args...); got != nil || err == nil {
			t.Errorf("accepted indent %q", args)
		}
	}
}

func FuzzFormatRoundTrip(f *testing.F) {
	f.Add([]byte(" [1, true, null] \r\n"))
	f.Add([]byte(`{"a":"\u0020","a":-0.1e9}`))
	f.Add([]byte(`[] false`))
	f.Fuzz(func(t *testing.T, data []byte) {
		pretty, err := PrettyBytes(data)
		compact, compactErr := CompactBytes(data)
		if !json.Valid(data) {
			if err == nil || compactErr == nil || pretty != nil || compact != nil {
				t.Fatal("accepted invalid JSON")
			}
			return
		}
		if err != nil || compactErr != nil {
			t.Fatal(err, compactErr)
		}
		got, err := CompactBytes(pretty)
		if err != nil || !bytes.Equal(got, compact) {
			t.Fatalf("round trip: %q, %v; want %q", got, err, compact)
		}
	})
}
