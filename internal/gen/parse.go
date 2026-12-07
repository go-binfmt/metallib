package main

import (
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/go-binfmt/metallib/isa"
)

// node is a generic XML element: the description's grammar is tiny and
// ordering matters, so a token tree is simpler than struct tags.
type node struct {
	tag  string
	attr map[string]string
	text string
	kids []*node
}

func readTree(r io.Reader) (*node, error) {
	dec := xml.NewDecoder(r)
	var stack []*node
	var root *node
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &node{tag: t.Name.Local, attr: map[string]string{}}
			for _, a := range t.Attr {
				n.attr[a.Name.Local] = a.Value
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.kids = append(p.kids, n)
			} else if root == nil {
				root = n
			}
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text += string(t)
			}
		}
	}
	if root == nil {
		return nil, fmt.Errorf("gen: empty document")
	}
	return root, nil
}

func (n *node) get(k, def string) string {
	if v, ok := n.attr[k]; ok {
		return v
	}
	return def
}

func (n *node) need(k string) (string, error) {
	v, ok := n.attr[k]
	if !ok {
		return "", fmt.Errorf("gen: <%s> lacks attribute %q", n.tag, k)
	}
	return v, nil
}

func (n *node) bits() (isa.Bits, error) {
	s, err := n.need("bit")
	if err != nil {
		return nil, err
	}
	return isa.ParseBits(s)
}

func (n *node) exact(subst map[string]string) (isa.Exact, error) {
	b, err := n.bits()
	if err != nil {
		return isa.Exact{}, err
	}
	mask, err := b.Mask()
	if err != nil {
		return isa.Exact{}, err
	}
	text := ""
	if n.tag != "zero" {
		text = strings.TrimSpace(n.text)
		if s, ok := subst[text]; ok {
			text = s
		}
		if text == "" {
			return isa.Exact{}, fmt.Errorf("gen: empty <exact> at bit %q", n.attr["bit"])
		}
	}
	return isa.NewExact(mask, text)
}

func (n *node) immediate(name string) (isa.Immediate, error) {
	b, err := n.bits()
	if err != nil {
		return isa.Immediate{}, err
	}
	shift := 0
	if s, ok := n.attr["shift"]; ok {
		if shift, err = strconv.Atoi(s); err != nil {
			return isa.Immediate{}, err
		}
	}
	return isa.Immediate{Name: name, Kind: n.get("kind", "int"), Bits: b, Shift: shift}, nil
}

func (n *node) modifier(name string) (isa.Modifier, error) {
	b, err := n.bits()
	if err != nil {
		return isa.Modifier{}, err
	}
	return isa.Modifier{Name: name, Display: n.get("display", name), Kind: n.get("kind", "int"), Bits: b}, nil
}

func (n *node) operand(dest bool) (isa.Operand, error) {
	k, err := n.need("kind")
	if err != nil {
		return isa.Operand{}, err
	}
	b, err := n.bits()
	if err != nil {
		return isa.Operand{}, err
	}
	return isa.Operand{Kind: k, Bits: b, IsDest: dest}, nil
}

func parseCase(el *node) (isa.EncodingCase, error) {
	var c isa.EncodingCase
	for _, ch := range el.kids {
		switch ch.tag {
		case "exact", "zero":
			e, err := ch.exact(nil)
			if err != nil {
				return c, err
			}
			c.Exact.Union(e)
		case "immediate":
			if c.Kind != nil {
				return c, fmt.Errorf("gen: two immediates in one encoding case")
			}
			name, err := ch.need("name")
			if err != nil {
				return c, err
			}
			im, err := ch.immediate(name)
			if err != nil {
				return c, err
			}
			c.Kind = &im
		case "modifier":
			name, err := ch.need("name")
			if err != nil {
				return c, err
			}
			m, err := ch.modifier(name)
			if err != nil {
				return c, err
			}
			c.Modifiers = append(c.Modifiers, m)
		case "property":
			name, err := ch.need("name")
			if err != nil {
				return c, err
			}
			txt := strings.TrimSpace(ch.text)
			if txt == "" {
				txt = "1"
			}
			v, err := strconv.Atoi(txt)
			if err != nil {
				return c, fmt.Errorf("gen: property %s: %w", name, err)
			}
			c.Properties = setProp(c.Properties, name, v)
		}
	}
	return c, nil
}

func setProp(ps []isa.Property, name string, v int) []isa.Property {
	for i := range ps {
		if ps[i].Name == name {
			ps[i].Value = v
			return ps
		}
	}
	return append(ps, isa.Property{Name: name, Value: v})
}

func parseEncoding(el *node) (isa.Encoding, error) {
	name, err := el.need("name")
	if err != nil {
		return isa.Encoding{}, err
	}
	base, err := parseCase(el)
	if err != nil {
		return isa.Encoding{}, err
	}
	var cases []isa.EncodingCase
	for _, ch := range el.kids {
		if ch.tag != "case" {
			continue
		}
		c, err := parseCase(ch)
		if err != nil {
			return isa.Encoding{}, err
		}
		// Mesa's EncodingCase.union(base): the base's modifiers come first.
		c.Exact.Union(base.Exact)
		c.Modifiers = append(append([]isa.Modifier{}, base.Modifiers...), c.Modifiers...)
		for _, p := range base.Properties {
			c.Properties = setProp(c.Properties, p.Name, p.Value)
		}
		if c.Kind != nil && base.Kind != nil {
			return isa.Encoding{}, fmt.Errorf("gen: encoding %s: immediate in case and base", name)
		}
		if c.Kind == nil {
			c.Kind = base.Kind
		}
		cases = append(cases, c)
	}
	if len(cases) == 0 {
		cases = []isa.EncodingCase{base}
	}
	return isa.Encoding{Name: name, Cases: cases}, nil
}

func parseEnum(el *node) (isa.Enum, error) {
	kind, err := el.need("kind")
	if err != nil {
		return isa.Enum{}, err
	}
	e := isa.Enum{Kind: kind}
	for _, ch := range el.kids {
		vs, err := ch.need("value")
		if err != nil {
			return e, err
		}
		v, err := strconv.Atoi(vs)
		if err != nil {
			return e, err
		}
		_, def := ch.attr["default"]
		e.Values = append(e.Values, isa.EnumValue{Value: v, Name: strings.TrimSpace(ch.text), Default: def})
	}
	return e, nil
}

// def is one <define>: exactly one of the pointers is set.
type def struct {
	op  *isa.Operand
	mod *isa.Modifier
	imm *isa.Immediate
}

func parseInstruction(xmlEl *node, name, display string, subst map[string]string, defs map[string]def) (isa.Instruction, error) {
	ins := isa.Instruction{Name: name}
	ls, err := xmlEl.need("length")
	if err != nil {
		return ins, fmt.Errorf("%s: %w", name, err)
	}
	for _, f := range strings.Split(ls, "/") {
		n, err := strconv.Atoi(f)
		if err != nil {
			return ins, fmt.Errorf("%s: bad length %q", name, ls)
		}
		ins.Length = append(ins.Length, n)
	}
	longest := ins.Length[len(ins.Length)-1]
	for _, el := range xmlEl.kids {
		switch el.tag {
		case "exact", "zero":
			e, err := el.exact(subst)
			if err != nil {
				return ins, fmt.Errorf("%s: %w", name, err)
			}
			ins.Exact.Union(e)
		case "immediate":
			n, err := el.need("name")
			if err == nil {
				var im isa.Immediate
				if im, err = el.immediate(n); err == nil {
					ins.Immediates = append(ins.Immediates, im)
				}
			}
			if err != nil {
				return ins, fmt.Errorf("%s: %w", name, err)
			}
		case "src", "dest":
			op, err := el.operand(el.tag == "dest")
			if err != nil {
				return ins, fmt.Errorf("%s: %w", name, err)
			}
			if op.IsDest {
				ins.Dests = append(ins.Dests, op)
			} else {
				ins.Sources = append(ins.Sources, op)
			}
		case "modifier":
			n, err := el.need("name")
			if err == nil {
				var m isa.Modifier
				if m, err = el.modifier(n); err == nil {
					ins.Modifiers = append(ins.Modifiers, m)
				}
			}
			if err != nil {
				return ins, fmt.Errorf("%s: %w", name, err)
			}
		case "ins":
			if xmlEl.tag != "group" {
				return ins, fmt.Errorf("%s: <ins> outside a group", name)
			}
		default:
			d, ok := defs[el.tag]
			if !ok {
				return ins, fmt.Errorf("%s: unknown element <%s>", name, el.tag)
			}
			switch {
			case d.op != nil:
				op := *d.op
				op.Bits = op.Bits.Specialize(longest * 8)
				if op.IsDest {
					ins.Dests = append(ins.Dests, op)
				} else {
					ins.Sources = append(ins.Sources, op)
				}
			case d.mod != nil:
				ins.Modifiers = append(ins.Modifiers, *d.mod)
			case d.imm != nil:
				ins.Immediates = append(ins.Immediates, *d.imm)
			}
		}
	}

	hasLength := false
	for _, m := range ins.Modifiers {
		hasLength = hasLength || m.Name == "length"
	}
	if len(ins.Length) > 1 && !hasLength {
		d, ok := defs["length"]
		if !ok || d.mod == nil {
			return ins, fmt.Errorf("%s: no <define modifier=\"length\">", name)
		}
		ins.Modifiers = append(ins.Modifiers, *d.mod)
	}
	for _, m := range ins.Modifiers {
		if m.Name == "length" {
			if len(m.Bits) == 0 {
				return ins, fmt.Errorf("%s: empty length modifier", name)
			}
			ins.LengthBit = m.Bits[0].Start
			if len(ins.Length) > 1 && m.Bits.Size() != 1 {
				return ins, fmt.Errorf("%s: length selector must be one bit", name)
			}
		}
	}
	ins.Display = display
	if ins.Display == "" {
		ins.Display = name
	}

	known := ins.Exact.Mask
	for _, bl := range [][]isa.Bits{modBits(ins.Modifiers), immBits(ins.Immediates), opBits(ins.Sources), opBits(ins.Dests)} {
		for _, b := range bl {
			m, err := b.Mask()
			if err != nil {
				return ins, fmt.Errorf("%s: %w", name, err)
			}
			known = known.Or(m)
		}
	}
	ins.Known = known
	return ins, nil
}

func modBits(ms []isa.Modifier) (o []isa.Bits) {
	for _, m := range ms {
		o = append(o, m.Bits)
	}
	return
}

func immBits(ms []isa.Immediate) (o []isa.Bits) {
	for _, m := range ms {
		o = append(o, m.Bits)
	}
	return
}

func opBits(ms []isa.Operand) (o []isa.Bits) {
	for _, m := range ms {
		o = append(o, m.Bits)
	}
	return
}

// Parse reads an AGX description in Mesa's XML dialect.
func Parse(r io.Reader) (*isa.ISA, error) {
	root, err := readTree(r)
	if err != nil {
		return nil, err
	}
	a := &isa.ISA{}
	defs := map[string]def{}
	enumAt := map[string]int{}
	encAt := map[string]int{}
	names := map[string]bool{}
	addIns := func(ins isa.Instruction) error {
		if names[ins.Name] {
			return fmt.Errorf("gen: multiple instructions named %s", ins.Name)
		}
		names[ins.Name] = true
		a.Instrs = append(a.Instrs, ins)
		return nil
	}
	for _, ch := range root.kids {
		switch ch.tag {
		case "define":
			switch {
			case ch.attr["src"] != "" || ch.attr["dest"] != "":
				isDest := ch.attr["dest"] != ""
				op, err := ch.operand(isDest)
				if err != nil {
					return nil, err
				}
				k := ch.attr["src"]
				if isDest {
					k = ch.attr["dest"]
				}
				defs[k] = def{op: &op}
			case ch.attr["modifier"] != "":
				m, err := ch.modifier(ch.attr["modifier"])
				if err != nil {
					return nil, err
				}
				defs[ch.attr["modifier"]] = def{mod: &m}
			case ch.attr["immediate"] != "":
				im, err := ch.immediate(ch.attr["immediate"])
				if err != nil {
					return nil, err
				}
				defs[ch.attr["immediate"]] = def{imm: &im}
			default:
				return nil, fmt.Errorf("gen: malformed <define>")
			}
		case "encoding":
			e, err := parseEncoding(ch)
			if err != nil {
				return nil, err
			}
			if i, dup := encAt[e.Name]; dup {
				a.Encodings[i] = e // Mesa's dict keeps the last
			} else {
				encAt[e.Name] = len(a.Encodings)
				a.Encodings = append(a.Encodings, e)
			}
		case "enum":
			e, err := parseEnum(ch)
			if err != nil {
				return nil, err
			}
			if i, dup := enumAt[e.Kind]; dup {
				a.Enums[i] = e
			} else {
				enumAt[e.Kind] = len(a.Enums)
				a.Enums = append(a.Enums, e)
			}
		case "ins":
			name, err := ch.need("name")
			if err != nil {
				return nil, err
			}
			ins, err := parseInstruction(ch, name, ch.attr["display"], nil, defs)
			if err != nil {
				return nil, err
			}
			if err := addIns(ins); err != nil {
				return nil, err
			}
		case "group":
			found := false
			for _, c := range ch.kids {
				if c.tag != "ins" {
					continue
				}
				found = true
				name, err := c.need("name")
				if err != nil {
					return nil, err
				}
				ins, err := parseInstruction(ch, name, c.attr["display"], c.attr, defs)
				if err != nil {
					return nil, err
				}
				if err := addIns(ins); err != nil {
					return nil, err
				}
			}
			if !found {
				return nil, fmt.Errorf("gen: no instructions in group %q", ch.attr["name"])
			}
		}
	}
	return a, a.Validate()
}
