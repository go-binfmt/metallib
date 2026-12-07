package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	xmlPath = "../../isa/g13/AGX2.xml"
	genPath = "../../isa/g13/tables_gen.go"
)

// The committed tables must be exactly what the generator emits.
func TestRegenerationMatchesCommitted(t *testing.T) {
	f, err := os.Open(xmlPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	a, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Emit(a, "g13", "AGX2.xml")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(genPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("isa/g13/tables_gen.go is stale: run go generate ./isa/g13")
	}
	if len(a.Instrs) == 0 || len(a.Encodings) == 0 {
		t.Fatal("empty description")
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]string{
		"empty":         ``,
		"badbits":       `<isa><ins name="a" length="2"><exact bit="x">1</exact></ins></isa>`,
		"widthmismatch": `<isa><ins name="a" length="2"><exact bit="0:1">1</exact></ins></isa>`,
		"overlap":       `<isa><ins name="a" length="2"><exact bit="0:3 2">00000</exact></ins></isa>`,
		"dup":           `<isa><ins name="a" length="2"/><ins name="a" length="2"/></isa>`,
		"unknownelem":   `<isa><ins name="a" length="2"><bogus/></ins></isa>`,
		"nolength":      `<isa><ins name="a"/></isa>`,
		"emptygroup":    `<isa><group name="g" length="2"/></isa>`,
		"wide":          `<isa><ins name="a" length="2"><modifier name="m" bit="0:70"/></ins></isa>`,
		"unknownenc":    `<isa><ins name="a" length="2"><src kind="nope" bit="0:3"/></ins></isa>`,
		"shortlen":      `<isa><ins name="a" length="2/4"/></isa>`,
	}
	for name, doc := range cases {
		if _, err := Parse(strings.NewReader(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestParseSmall(t *testing.T) {
	doc := `<isa>
 <define modifier="length" bit="7"/>
 <encoding name="e"><case><exact bit="0">0</exact><immediate name="imm" bit="1:3"/></case></encoding>
 <group length="2/4"><exact bit="0:2">OP</exact><src kind="e" bit="3:5"/><ins name="x" OP="101"/><ins name="y" OP="110" display="why"/></group>
</isa>`
	a, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Instrs) != 2 || a.Instrs[1].Display != "why" || a.Instrs[0].LengthBit != 7 {
		t.Fatalf("unexpected parse: %+v", a.Instrs)
	}
	if a.Instrs[0].Exact.Value[0] != 5 {
		t.Fatalf("substituted exact = %#x", a.Instrs[0].Exact.Value[0])
	}
}

func TestCommand(t *testing.T) {
	out := filepath.Join(t.TempDir(), "o.go")
	cmd := RootCmd()
	cmd.SetArgs([]string{"--xml", xmlPath, "--pkg", "g13", "-o", out})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	want, _ := os.ReadFile(genPath)
	if !bytes.Equal(got, want) {
		t.Fatal("command output differs from committed tables")
	}
	bad := RootCmd()
	bad.SetArgs([]string{"--xml", "missing.xml", "--pkg", "p", "-o", out})
	bad.SetOut(&bytes.Buffer{})
	bad.SetErr(&bytes.Buffer{})
	if bad.Execute() == nil {
		t.Fatal("missing input accepted")
	}
}
