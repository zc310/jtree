package jtree

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

// XMLOptions controls XML to JSON conversion. The zero value keeps the root
// and preserves scalar values as strings.
type XMLOptions struct {
	InferTypes bool     // Recognize JSON numbers, true and false in text and attributes.
	OmitRoot   bool     // Return the root's value without its name.
	TrimSpace  bool     // Trim surrounding whitespace in element text.
	ForceArray []string // Child element names to wrap even when present only once.
}

// ParseXML converts a single XML document to a JSON tree. Pass at most one
// options value. See DecodeXML for the mapping rules.
func ParseXML(text string, opts ...XMLOptions) (*Value, error) {
	return DecodeXML(strings.NewReader(text), opts...)
}

// ParseXMLBytes is like ParseXML. The caller may reuse data after it returns.
func ParseXMLBytes(data []byte, opts ...XMLOptions) (*Value, error) {
	return DecodeXML(bytes.NewReader(data), opts...)
}

// DecodeXML reads one XML document to EOF. Attributes use @name, repeated
// children become arrays, and namespaced names use {URI}local. Direct text
// in objects is concatenated under #text; relative ordering with children
// is lost. Comments and processing instructions are ignored. Directives
// (including DTDs) and nesting beyond 1024 elements are rejected.
func DecodeXML(r io.Reader, opts ...XMLOptions) (*Value, error) {
	return decodeXML(nil, r, opts)
}

// ParseXML is like ParseXML but reuses Parser storage.
func (p *Parser) ParseXML(text string, opts ...XMLOptions) (*Value, error) {
	return p.DecodeXML(strings.NewReader(text), opts...)
}

// ParseXMLBytes is like ParseXMLBytes but reuses Parser storage.
func (p *Parser) ParseXMLBytes(data []byte, opts ...XMLOptions) (*Value, error) {
	return p.DecodeXML(bytes.NewReader(data), opts...)
}

// DecodeXML is like DecodeXML but reuses Parser storage.
func (p *Parser) DecodeXML(r io.Reader, opts ...XMLOptions) (*Value, error) {
	p.Reset()
	v, err := decodeXML(p, r, opts)
	if err != nil {
		p.Reset()
	}
	return v, err
}

const xmlMaxDepth = 1024

type xmlParser struct {
	dec   *xml.Decoder
	opts  XMLOptions
	reuse *Parser
	free  []Value
}

func decodeXML(p *Parser, r io.Reader, opts []XMLOptions) (*Value, error) {
	if r == nil {
		return nil, fmt.Errorf("jtree: nil reader")
	}
	x := xmlParser{dec: xml.NewDecoder(r), reuse: p}
	switch len(opts) {
	case 0:
	case 1:
		x.opts = opts[0]
	default:
		return nil, fmt.Errorf("jtree: expected at most one XMLOptions")
	}
	var root *Value
	for {
		offset := x.dec.InputOffset()
		tok, err := x.dec.Token()
		if err == io.EOF && root != nil {
			return root, nil
		}
		if err == io.EOF {
			return nil, fmt.Errorf("jtree: missing XML root")
		}
		if err != nil {
			return nil, fmt.Errorf("jtree: decode XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if root != nil {
				return nil, fmt.Errorf("jtree: multiple XML roots")
			}
			root, err = x.element(t, 1)
			if err != nil {
				return nil, fmt.Errorf("jtree: decode XML: %w", err)
			}
			if !x.opts.OmitRoot {
				root = x.object(map[string]*Value{xmlKey(t.Name): root})
			}
		case xml.CharData:
			if offset == 0 {
				t = bytes.TrimPrefix(t, []byte("\uFEFF"))
			}
			if len(bytes.Trim(t, " \t\r\n")) != 0 {
				return nil, fmt.Errorf("jtree: text outside XML root")
			}
		case xml.Directive:
			return nil, fmt.Errorf("jtree: XML directives are unsupported")
		}
	}
}

func xmlKey(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return "{" + n.Space + "}" + n.Local
}

func (x *xmlParser) node(kind Kind) *Value {
	if x.reuse == nil {
		return &Value{kind: kind}
	}
	if len(x.free) == 0 {
		x.free = x.reuse.values.next(valueBlockSize)
	}
	v := &x.free[0]
	x.free = x.free[1:]
	v.kind = kind
	return v
}

func (x *xmlParser) object(fields map[string]*Value) *Value {
	v := x.node(KindObject)
	v.data = fields
	return v
}

func (x *xmlParser) scalar(s string) *Value {
	v := x.node(KindString)
	if x.opts.InferTypes && s != "" {
		switch {
		case s == "true" || s == "false":
			v.kind, v.boolean = KindBool, s == "true"
			return v
		case (s[0] == '-' || isJSONDigit(s[0])) && isJSONDigit(s[len(s)-1]) && json.Valid([]byte(s)):
			v.kind = KindNumber
		}
	}
	v.text = s
	return v
}

func (x *xmlParser) add(m map[string]*Value, key string, child *Value) {
	prev := m[key]
	if prev == nil {
		for _, name := range x.opts.ForceArray {
			if name == key {
				a := x.node(KindArray)
				a.data = []*Value{child}
				m[key] = a
				return
			}
		}
		m[key] = child
	} else if prev.kind == KindArray {
		prev.data = append(prev.data.([]*Value), child)
	} else {
		a := x.node(KindArray)
		a.data = []*Value{prev, child}
		m[key] = a
	}
}

func (x *xmlParser) element(start xml.StartElement, depth int) (*Value, error) {
	if depth > xmlMaxDepth {
		return nil, fmt.Errorf("exceeded XML nesting depth %d", xmlMaxDepth)
	}
	var m map[string]*Value
	for _, a := range start.Attr {
		if a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns") {
			continue
		}
		if m == nil {
			m = make(map[string]*Value)
		}
		key := "@" + xmlKey(a.Name)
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
				m = make(map[string]*Value)
			}
			hasChild = true
			x.add(m, xmlKey(t.Name), child)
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
			return x.object(m), nil
		case xml.Directive:
			return nil, fmt.Errorf("XML directives are unsupported")
		}
	}
}
