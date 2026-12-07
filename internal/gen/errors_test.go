package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-binfmt/metallib/isa"
)

// Every refusal in the parser must name its own cause: asserting only that
// some error came back lets a deleted guard hide behind a later, different one.
func TestParseErrorsNameTheirCause(t *testing.T) {
	const (
		noAttr  = "lacks attribute"
		badBit  = "bad bit range"
		overlap = "overlapping"
		badInt  = "invalid syntax"
	)
	ins := func(body string) string {
		return `<isa><ins name="a" length="2">` + body + `</ins></isa>`
	}
	enc := func(body string) string { return `<isa><encoding name="e">` + body + `</encoding></isa>` }
	cases := []struct{ name, doc, want string }{
		{"empty", ``, "empty document"},
		{"ins-no-length", `<isa><ins name="a"/></isa>`, `lacks attribute "length"`},
		{"ins-no-name", `<isa><ins length="2"/></isa>`, `lacks attribute "name"`},
		{"ins-bad-length", `<isa><ins name="a" length="x"/></isa>`, "bad length"},
		{"exact-no-bit", ins(`<exact>1</exact>`), `lacks attribute "bit"`},
		{"exact-bad-bit", ins(`<exact bit="x">1</exact>`), badBit},
		{"exact-overlap", ins(`<exact bit="0:3 2">00000</exact>`), overlap},
		{"exact-empty", ins(`<exact bit="0"></exact>`), "empty <exact>"},
		{"imm-no-name", ins(`<immediate bit="0:1"/>`), noAttr},
		{"imm-bad-bit", ins(`<immediate name="i" bit="x"/>`), badBit},
		{"imm-bad-shift", ins(`<immediate name="i" bit="0:2" shift="z"/>`), badInt},
		{"mod-no-name", ins(`<modifier bit="0"/>`), noAttr},
		{"mod-bad-bit", ins(`<modifier name="m" bit="x"/>`), badBit},
		{"mod-overlap", ins(`<modifier name="m" bit="0:3 2"/>`), overlap},
		{"imm-overlap", ins(`<immediate name="i" bit="0:3 2"/>`), overlap},
		{"src-no-kind", ins(`<src bit="0:3"/>`), `lacks attribute "kind"`},
		{"src-bad-bit", ins(`<src kind="k" bit="x"/>`), badBit},
		{"dest-no-bit", ins(`<dest kind="k"/>`), `lacks attribute "bit"`},
		{"nested-ins", ins(`<ins name="b"/>`), "outside a group"},
		{"unknown-element", ins(`<bogus/>`), "unknown element"},
		{"length-modifier-one-bit", `<isa><ins name="a" length="2/4"><modifier name="length" bit="0:1"/></ins></isa>`, "one bit"},
		{"no-length-define", `<isa><ins name="a" length="2/4"/></isa>`, "no <define"},
		{"duplicate", `<isa><ins name="a" length="2"/><ins name="a" length="2"/></isa>`, "multiple instructions"},
		{"define-malformed", `<isa><define bit="0"/></isa>`, "malformed <define>"},
		{"define-src-no-kind", `<isa><define src="r" bit="0:3"/></isa>`, `lacks attribute "kind"`},
		{"define-mod-bad-bit", `<isa><define modifier="m" bit="x"/></isa>`, badBit},
		{"define-imm-bad-bit", `<isa><define immediate="i" bit="x"/></isa>`, badBit},
		{"enc-no-name", `<isa><encoding><case/></encoding></isa>`, `lacks attribute "name"`},
		{"enc-base-exact-bad", enc(`<exact bit="x">1</exact>`), badBit},
		{"enc-case-exact-bad", enc(`<case><exact bit="x">1</exact></case>`), badBit},
		{"enc-case-two-imm", enc(`<case><immediate name="a" bit="0:1"/><immediate name="b" bit="2:3"/></case>`), "two immediates"},
		{"enc-case-imm-no-name", enc(`<case><immediate bit="0:1"/></case>`), noAttr},
		{"enc-case-imm-bad-bit", enc(`<case><immediate name="a" bit="x"/></case>`), badBit},
		{"enc-case-mod-no-name", enc(`<case><modifier bit="0"/></case>`), noAttr},
		{"enc-case-mod-bad-bit", enc(`<case><modifier name="m" bit="x"/></case>`), badBit},
		{"enc-case-prop-no-name", enc(`<case><property/></case>`), noAttr},
		{"enc-case-prop-bad", enc(`<case><property name="p">z</property></case>`), "property p"},
		{"enc-imm-in-case-and-base", enc(`<immediate name="a" bit="0:1"/><case><immediate name="b" bit="2:3"/></case>`), "case and base"},
		{"enum-no-kind", `<isa><enum><value value="0">a</value></enum></isa>`, `lacks attribute "kind"`},
		{"enum-no-value", `<isa><enum kind="k"><value>a</value></enum></isa>`, `lacks attribute "value"`},
		{"enum-bad-value", `<isa><enum kind="k"><value value="z">a</value></enum></isa>`, badInt},
		{"group-empty", `<isa><group name="g" length="2"/></isa>`, "no instructions in group"},
		{"group-ins-no-name", `<isa><group length="2"><ins/></group></isa>`, noAttr},
		{"group-no-length", `<isa><group><ins name="a"/></group></isa>`, `lacks attribute "length"`},
		{"group-duplicate", `<isa><group length="2"><ins name="a"/><ins name="a"/></group></isa>`, "multiple instructions"},
	}
	for _, c := range cases {
		_, err := Parse(strings.NewReader(c.doc))
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q does not mention %q", c.name, err, c.want)
		}
	}
}

func TestEncodingPropertiesMerge(t *testing.T) {
	doc := `<isa><encoding name="e"><property name="p">1</property>` +
		`<case><property name="q">5</property><property name="q">7</property><property name="p">2</property></case></encoding></isa>`
	a, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	got := a.Encodings[0].Cases[0].Properties
	// The case's own properties first (a repeat overwrites in place), then the
	// base's, which overwrite a clash.
	want := []isa.Property{{Name: "q", Value: 7}, {Name: "p", Value: 1}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("properties = %v, want %v", got, want)
	}
}

func TestEmitErrorsAndEmptyBits(t *testing.T) {
	a := &isa.ISA{Instrs: []isa.Instruction{{Name: "n", Length: []int{2}}}}
	if _, err := Emit(a, "not a package", "x.xml"); err == nil || !strings.Contains(err.Error(), "formatting output") {
		t.Fatalf("bad package accepted: %v", err)
	}
	src, err := Emit(&isa.ISA{Instrs: []isa.Instruction{{Name: "n", Length: []int{2}, Sources: []isa.Operand{{Kind: "k"}}}}}, "p", "x.xml")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(src, []byte("Bits: nil")) {
		t.Fatalf("empty bit list not emitted as nil:\n%s", src)
	}
	if bitsLit(nil) != "nil" || bitsLit(isa.Bits{{Start: 1, End: 2}}) != "rng(1, 2)" {
		t.Fatal("bitsLit")
	}
}

func TestCommandErrors(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.xml")
	good := filepath.Join(dir, "good.xml")
	if err := os.WriteFile(bad, []byte(`<isa><ins length="2"/></isa>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(good, []byte(`<isa><ins name="a" length="2"/></isa>`), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(xml, pkg string) error {
		cmd := RootCmd()
		cmd.SetArgs([]string{"--xml", xml, "--pkg", pkg, "-o", filepath.Join(dir, "o.go")})
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		return cmd.Execute()
	}
	if err := run(filepath.Join(dir, "none.xml"), "p"); err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Errorf("missing input: %v", err)
	}
	if err := run(bad, "p"); err == nil || !strings.Contains(err.Error(), "lacks attribute") {
		t.Errorf("invalid input: %v", err)
	}
	if err := run(good, "not a package"); err == nil || !strings.Contains(err.Error(), "formatting output") {
		t.Errorf("bad package: %v", err)
	}
	if err := run(good, "p"); err != nil {
		t.Errorf("good input: %v", err)
	}
}

// Validate repeats some of the parser's checks with another prefix; the parser's
// own refusal must be the one that comes back.
func TestParserRefusesBeforeValidate(t *testing.T) {
	for name, c := range map[string]struct{ doc, prefix, want string }{
		"known-mask":   {`<isa><ins name="a" length="2"><modifier name="m" bit="0:3 2"/></ins></isa>`, "a: ", "overlapping"},
		"known-imm":    {`<isa><ins name="a" length="2"><immediate name="i" bit="0:3 2"/></ins></isa>`, "a: ", "overlapping"},
		"dup":          {`<isa><ins name="a" length="2"/><ins name="a" length="2"/></isa>`, "gen: ", "multiple instructions named a"},
		"empty-length": {`<isa><ins name="a" length="2"><modifier name="length" bit=""/></ins></isa>`, "a: ", "empty length modifier"},
	} {
		_, err := Parse(strings.NewReader(c.doc))
		if err == nil || !strings.HasPrefix(err.Error(), c.prefix) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want prefix %q and %q", name, err, c.prefix, c.want)
		}
	}
}

// A malformed document must come back as an error, not loop: the decoder's
// syntax error is sticky, so ignoring it would spin forever. The parse runs in
// a goroutine so that a regression fails this test instead of hanging the suite.
func TestMalformedXMLDoesNotSpin(t *testing.T) {
	done := make(chan error, 1)
	go func() {
		_, err := readTree(strings.NewReader(`<isa><x></y></isa>`))
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "element") {
			t.Fatalf("got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("readTree did not return on malformed input")
	}
}
