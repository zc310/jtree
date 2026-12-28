// Package xml converts XML documents to jtree values.
package xml

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"

	"github.com/zc310/jtree"
)

// Options controls XML to JSON conversion. The zero value keeps the root
// and preserves scalar values as strings.
type Options struct {
	InferTypes bool     // Recognize JSON numbers, true and false in text and attributes.
	OmitRoot   bool     // Return the root's value without its name.
	TrimSpace  bool     // Trim surrounding whitespace in element text.
	ForceArray []string // Child element names to wrap even when present only once.
}

// Parse converts a single XML document to a JSON tree. Pass at most one
// options value. See Decode for the mapping rules.
func Parse(text string, opts ...Options) (*jtree.Value, error) {
	return Decode(strings.NewReader(text), opts...)
}

// ParseBytes is like Parse. The caller may reuse data after it returns.
func ParseBytes(data []byte, opts ...Options) (*jtree.Value, error) {
	return Decode(bytes.NewReader(data), opts...)
}

// Decode reads one XML document to EOF. Attributes use @name, repeated
// children become arrays, and namespaced names use {URI}local. Direct text
// in objects is concatenated under #text; relative ordering with children
// is lost. Comments and processing instructions are ignored. Directives
// (including DTDs) and nesting beyond 1024 elements are rejected.
func Decode(r io.Reader, opts ...Options) (*jtree.Value, error) {
	return decodeXML(nil, r, opts)
}

// Parser reuses node storage. Its zero value is ready to use. Do not copy
// a Parser after first use or use it concurrently. Each parse or Reset
// invalidates previous results, including when parsing fails. Use Clone to keep them.
type Parser struct{ builder jtree.Builder }

// Reset clears the tree while retaining node storage.
func (p *Parser) Reset() { p.builder.Reset() }

// Release clears the tree and drops cached storage.
func (p *Parser) Release() { *p = Parser{} }

// Parse is like Parse but reuses Parser storage.
func (p *Parser) Parse(text string, opts ...Options) (*jtree.Value, error) {
	return p.Decode(strings.NewReader(text), opts...)
}

// ParseBytes is like ParseBytes but reuses Parser storage.
func (p *Parser) ParseBytes(data []byte, opts ...Options) (*jtree.Value, error) {
	return p.Decode(bytes.NewReader(data), opts...)
}

// Decode is like Decode but reuses Parser storage.
func (p *Parser) Decode(r io.Reader, opts ...Options) (*jtree.Value, error) {
	p.Reset()
	v, err := decodeXML(&p.builder, r, opts)
	if err != nil {
		p.Reset()
	}
	return v, err
}

const maxDepth = 1024

type decoder struct {
	dec     *xml.Decoder
	opts    Options
	builder *jtree.Builder
}

func decodeXML(p *jtree.Builder, r io.Reader, opts []Options) (*jtree.Value, error) {
	if r == nil {
		return nil, fmt.Errorf("jtree/xml: nil reader")
	}
	x := decoder{dec: xml.NewDecoder(r), builder: p}
	switch len(opts) {
	case 0:
	case 1:
		x.opts = opts[0]
	default:
		return nil, fmt.Errorf("jtree/xml: expected at most one Options")
	}
	var root *jtree.Value
	for {
		offset := x.dec.InputOffset()
		tok, err := x.dec.Token()
		if err == io.EOF && root != nil {
			return root, nil
		}
		if err == io.EOF {
			return nil, fmt.Errorf("jtree/xml: missing XML root")
		}
		if err != nil {
			return nil, fmt.Errorf("jtree/xml: decode XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if root != nil {
				return nil, fmt.Errorf("jtree/xml: multiple XML roots")
			}
			root, err = x.element(t, 1)
			if err != nil {
				return nil, fmt.Errorf("jtree/xml: decode XML: %w", err)
			}
			if !x.opts.OmitRoot {
				root = x.builder.Object(map[string]*jtree.Value{keyName(t.Name): root})
			}
		case xml.CharData:
			if offset == 0 {
				t = bytes.TrimPrefix(t, []byte("\uFEFF"))
			}
			if len(bytes.Trim(t, " \t\r\n")) != 0 {
				return nil, fmt.Errorf("jtree/xml: text outside XML root")
			}
		case xml.Directive:
			return nil, fmt.Errorf("jtree/xml: XML directives are unsupported")
		}
	}
}

func keyName(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return "{" + n.Space + "}" + n.Local
}

func (x *decoder) scalar(s string) *jtree.Value {
	if x.opts.InferTypes {
		if s == "true" || s == "false" {
			return x.builder.Bool(s == "true")
		}
		if v, ok := x.builder.Number(s); ok {
			return v
		}
	}
	return x.builder.String(s)
}

func (x *decoder) add(m map[string]*jtree.Value, key string, child *jtree.Value) {
	prev := m[key]
	if prev == nil {
		for _, name := range x.opts.ForceArray {
			if name == key {
				m[key] = x.builder.Array(child)
				return
			}
		}
		m[key] = child
	} else if prev.Kind() == jtree.KindArray {
		x.builder.Append(prev, child)
	} else {
		m[key] = x.builder.Array(prev, child)
	}
}

func (x *decoder) element(start xml.StartElement, depth int) (*jtree.Value, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("exceeded XML nesting depth %d", maxDepth)
	}
	var m map[string]*jtree.Value
	for _, a := range start.Attr {
		if a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns") {
			continue
		}
		if m == nil {
			m = make(map[string]*jtree.Value)
		}
		key := "@" + keyName(a.Name)
		if m[key] != nil {
			return nil, fmt.Errorf("duplicate attribute %q", key)
		}
		m[key] = x.scalar(a.Value)
	}
	var text strings.Builder
	hasChild := false
	for {
		tok, err := x.dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.CharData:
			text.Write(t)
		case xml.StartElement:
			child, err := x.element(t, depth+1)
			if err != nil {
				return nil, err
			}
			if m == nil {
				m = make(map[string]*jtree.Value)
			}
			hasChild = true
			x.add(m, keyName(t.Name), child)
		case xml.EndElement:
			s := text.String()
			if x.opts.TrimSpace {
				s = strings.TrimSpace(s)
			}
			if m == nil {
				return x.scalar(s), nil
			}
			if s != "" && (!hasChild || strings.Trim(s, " \t\r\n") != "") {
				m["#text"] = x.scalar(s)
			}
			return x.builder.Object(m), nil
		case xml.Directive:
			return nil, fmt.Errorf("XML directives are unsupported")
		}
	}
}
