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

func TestHexStopsAtTrap(t *testing.T) {
	out, err := run(t, "", "--hex", "0200400000421024 8800 0200400000421024")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "   0: 0200400000421024     csel     r0l, r0l, 0.0, r1l, r0h, flt\n") {
		t.Fatalf("listing:\n%s", out)
	}
	if strings.Count(out, "\n") != 3 && strings.Count(out, "\n") != 2 {
		t.Fatalf("listing:\n%s", out)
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
