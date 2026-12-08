package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	cmd := RootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// 0800 is trap (AGX2.xml:1105-1111); 8800 is stop.
func TestTrapEndsTheListing(t *testing.T) {
	const csel = "   0: 0200400000421024     csel     r0l, r0l, 0.0, r1l, r0h, flt\n"
	out, err := run(t, "", "--hex", "0200400000421024 0800")
	if err != nil || out != csel+"   8: 0800                 trap\n" {
		t.Fatalf("%q %v", out, err)
	}
}

func TestBytesAfterTrapAreReported(t *testing.T) {
	out, err := run(t, "", "--hex", "0800 0200400000421024")
	if out != "   0: 0800                 trap\n" {
		t.Fatalf("listing %q", out)
	}
	if err == nil || !strings.Contains(err.Error(), "8 byte(s) after the trap") {
		t.Fatalf("err %v", err)
	}
}

// A bad instruction before the trap and bytes after it are both reported.
func TestUnknownAndLeftoverAreBothReported(t *testing.T) {
	_, err := run(t, "", "--hex", "ffff 0800 0200400000421024")
	if err == nil || !strings.Contains(err.Error(), "1 instruction(s) unknown") ||
		!strings.Contains(err.Error(), "8 byte(s) after the trap") {
		t.Fatalf("err %v", err)
	}
}

func TestStopDoesNotEndTheListing(t *testing.T) {
	out, err := run(t, "", "--hex", "8800 0800")
	if err != nil || strings.Count(out, "\n") != 2 {
		t.Fatalf("%q %v", out, err)
	}
}

func TestMainExitsNonZeroOnUnknownInstruction(t *testing.T) {
	code := -1
	osExit = func(c int) { code = c }
	defer func() { osExit = os.Exit }()
	old := os.Args
	os.Args = []string{"agxdis", "--hex", "ffff"}
	defer func() { os.Args = old }()
	main()
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
}

func TestFileAndStdin(t *testing.T) {
	raw := []byte{0x88, 0x00}
	p := filepath.Join(t.TempDir(), "code.bin")
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := run(t, "", p)
	if err != nil {
		t.Fatal(err)
	}
	b, err := run(t, string(raw), "-")
	if err != nil || a != b {
		t.Fatalf("%q vs %q (%v)", a, b, err)
	}
}

func TestErrors(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"--hex", "zz"},
		{"--hex", "00", "file"},
		{"/nonexistent/agxdis"},
		{"--hex", "ffff"}, // unknown instruction
		{"--hex", "02"},   // truncated
	} {
		if _, err := run(t, "", args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}

func TestMainExit(t *testing.T) {
	code := -1
	osExit = func(c int) { code = c }
	defer func() { osExit = os.Exit }()
	old := os.Args
	os.Args = []string{"agxdis"}
	defer func() { os.Args = old }()
	main()
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
}
