package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestGenDefaultsToG13(t *testing.T) {
	const code = "0200400000421024"
	def, err := run(t, "", "--hex", code)
	if err != nil {
		t.Fatal(err)
	}
	g13, err := run(t, "", "--gen", "g13", "--hex", code)
	if err != nil || g13 != def || !strings.Contains(def, "csel") {
		t.Fatalf("default %q, --gen g13 %q, %v", def, g13, err)
	}
}

func TestGenG15DecodesTheSubset(t *testing.T) {
	// A hardware iadd from upstream's hwtest.py, then an ffma (4 bytes).
	out, err := run(t, "", "--gen", "g15", "--hex", "9f11543e0200f8c81014 49050207")
	want := "   0: 9f11543e0200f8c81014 iadd             r31, 0, r31, lsl 3, wait 0\n" +
		"   a: 49050207             ffma             r4, r2, r3, r4\n"
	if err != nil || out != want {
		t.Fatalf("%q %v", out, err)
	}
}

func TestGenG15RefusesWithoutGuessing(t *testing.T) {
	// get_sr: length known, not decoded; the listing goes on past it.
	out, err := run(t, "", "--gen", "g15", "--hex", "fca05006 0e000000")
	if err == nil || !strings.Contains(err.Error(), "2 instruction(s)") {
		t.Fatalf("error %v", err)
	}
	want := "   0: fca05006             <unsupported instr>\n" +
		"   4: 0e000000             <unsupported instr>\n"
	if out != want {
		t.Fatalf("%q", out)
	}
}

// The error is printed once, by main, not also by cobra.
func TestGenErrorIsNotPrintedByCobra(t *testing.T) {
	cmd := RootCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"--gen", "bogus", "--hex", "0800"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("no error")
	}
	if out.Len() != 0 || errOut.Len() != 0 {
		t.Fatalf("cobra printed %q / %q", out.String(), errOut.String())
	}
}

func TestGenRejectsUnknownValue(t *testing.T) {
	for _, gen := range []string{"g14", "", "G15"} {
		_, err := run(t, "", "--gen", gen, "--hex", "0800")
		if err == nil || !strings.Contains(err.Error(), "--gen") {
			t.Errorf("--gen %q: error %v", gen, err)
		}
	}
}
