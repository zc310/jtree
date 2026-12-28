package xml

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/zc310/jtree"
)

func TestXMLMapping(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
		opts              Options
	}{
		{"defaults", `<user id="001"><age>28</age><ok>true</ok><empty/></user>`,
			`{"user":{"@id":"001","age":"28","empty":"","ok":"true"}}`, Options{}},
		{"mixed", `<p>one<!--skip--><b>two</b><![CDATA[ three]]>&amp;four</p>`,
			`{"p":{"#text":"one three\u0026four","b":"two"}}`, Options{}},
		{"repeated", "<r>\n <a>1</a><b/><a x=\"2\">3</a><a>4</a>\n</r>",
			`{"a":[1,{"#text":3,"@x":2},4],"b":[""]}`,
			Options{OmitRoot: true, InferTypes: true, ForceArray: []string{"b"}}},
		{"types", `<r a="false"><v> 1.20e+3 </v><v>001</v><v>null</v><v>true</v><v>-2</v></r>`,
			`{"r":{"@a":false,"v":[1.20e+3,"001","null",true,-2]}}`,
			Options{InferTypes: true, TrimSpace: true, ForceArray: []string{"v"}}},
		{"namespaces", `<r xmlns="urn:r" xmlns:a="urn:a" xmlns:b="urn:b" id="1" a:id="2"><a:x/><b:x/></r>`,
			`{"{urn:r}r":{"@id":"1","@{urn:a}id":"2","{urn:a}x":[""],"{urn:b}x":""}}`,
			Options{ForceArray: []string{"{urn:a}x"}}},
		{"spaces", "\uFEFF<?xml version=\"1.0\"?><r>  hi  </r><!--ok-->",
			`"  hi  "`, Options{OmitRoot: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, err := Decode(iotest.OneByteReader(strings.NewReader(tc.input)), tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := v.MarshalJSON(); err != nil || string(got) != tc.want {
				t.Fatalf("got %s, %v; want %s", got, err, tc.want)
			}
		})
	}
}

func TestXMLReuse(t *testing.T) {
	var p Parser
	data := []byte(`<r id="A"><x>1</x><x>2</x></r>`)
	for _, parse := range []func([]byte, ...Options) (*jtree.Value, error){ParseBytes, p.ParseBytes} {
		buf := append([]byte(nil), data...)
		v, err := parse(buf, Options{InferTypes: true})
		if err != nil {
			t.Fatal(err)
		}
		for i := range buf {
			buf[i] = 'x'
		}
		name := v.GetString("r.@id")
		clone := v.Clone()
		if name != "A" || v.GetInt("r.x[1]") != 2 {
			t.Fatal("bad XML tree")
		}
		if _, err := p.ParseBytes([]byte(`<k>changed</k>`)); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Parse(`<broken>`); err == nil {
			t.Fatal("expected parse error")
		}
		other, err := p.Decode(strings.NewReader(`<n>new</n>`))
		if err != nil || other.GetString("n") != "new" {
			t.Fatalf("reuse: %v", err)
		}
		if name != "A" || clone.GetInt("r.x[1]") != 2 || clone.GetString("r.@id") != name {
			t.Fatal("clone or scalar changed on reuse")
		}
	}
}

func TestXMLInvalid(t *testing.T) {
	for _, input := range []string{
		"", "<!--only-->", "text<r/>", "<r/>text", "<r/><s/>", "<r>", "<r></s>",
		`<r a="1" a="2"/>`, `<r>&unknown;</r>`, `<!DOCTYPE r><r/>`, `<r><!bad></r>`,
		strings.Repeat("<a>", maxDepth+1) + strings.Repeat("</a>", maxDepth+1),
	} {
		if v, err := Parse(input); err == nil || v != nil {
			t.Errorf("accepted %.40q", input)
		}
	}
	if _, err := Decode(nil); err == nil {
		t.Fatal("accepted nil reader")
	}
	if _, err := Parse("<r/>", Options{}, Options{}); err == nil {
		t.Fatal("accepted multiple options")
	}
	fail := errors.New("read error")
	if _, err := Decode(iotest.ErrReader(fail)); !errors.Is(err, fail) {
		t.Fatalf("read error: %v", err)
	}
}
