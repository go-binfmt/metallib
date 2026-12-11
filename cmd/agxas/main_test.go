package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/go-macos/metallib/isa/g13"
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

func TestAssembleText(t *testing.T) {
	out, err := run(t, "", "--text", "stack_adjust 56; ldimm r0l, 0", "--hex")
	if err != nil {
		t.Fatalf("%q %v", out, err)
	}
	want, _ := g13.Assemble(nil, "stack_adjust 56")
	w2, _ := g13.Assemble(nil, "ldimm r0l, 0")
	if out != hex.EncodeToString(append(want, w2...))+"\n" {
		t.Fatalf("hex output %q", out)
	}
	raw, err := run(t, "", "--text", "stack_adjust 56\nldimm r0l, 0")
	if err != nil || raw != string(append(want, w2...)) {
		t.Fatalf("raw output %x %v", raw, err)
	}
}

func TestCommentsAndBlankLines(t *testing.T) {
	out, err := run(t, "# a program\n\n  stack_adjust 56  \n   # more\n", "-", "--hex")
	if err != nil || out != "b50081052300\n" {
		t.Fatalf("%q %v", out, err)
	}
}

func TestListingPrefixIsDropped(t *testing.T) {
	out, err := run(t, "   0: b50081052300         stack_adjust 56\n  10: 620000                ldimm r0l, 0\n", "-", "--listing", "--hex")
	if err != nil || !strings.HasPrefix(out, "b50081052300") {
		t.Fatalf("%q %v", out, err)
	}
}

func TestStripListing(t *testing.T) {
	for in, want := range map[string]string{
		"   0: 1e0542a658440602     imadd    r1, r1.sx": "imadd    r1, r1.sx",
		"  1c: 0800                 trap":               "trap",
		"trap":                                          "trap",
		"and r0, r1":                                    "and r0, r1", // starts with hex letters, no colon
		"a: bad":                                        "a: bad",     // no byte column
		"10:":                                           "10:",
		"10: 12":                                        "10: 12",
	} {
		if got := stripListing(in); got != want {
			t.Errorf("stripListing(%q) = %q, want %q", in, got, want)
		}
	}
}

// agxdis -> agxas -> agxdis reproduces the listing, on every Mesa case.
func TestListingRoundTrip(t *testing.T) {
	f, err := os.Open("../../isa/g13/testdata/cases.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var code []byte
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		hx, _, _ := strings.Cut(line, " ")
		b, err := hex.DecodeString(hx)
		if err != nil {
			t.Fatal(err)
		}
		r, derr := g13.Decode(b)
		if derr != nil {
			t.Fatal(derr)
		}
		code = append(code, b[:r.Len]...)
	}
	list := func(code []byte) string {
		var sb strings.Builder
		text := []byte{}
		for i := 0; i < len(code); {
			var n int
			var derr error
			text, n, derr = g13.Decoder().AppendDecode(text[:0], code[i:])
			if derr != nil || n == 0 {
				t.Fatalf("decode at %d: %v", i, derr)
			}
			fmt.Fprintf(&sb, "%4x: %-20x %s\n", i, code[i:i+n], text)
			i += n
		}
		return sb.String()
	}
	first := list(code)
	out, err := run(t, first, "-", "--listing")
	if err != nil {
		t.Fatal(err)
	}
	// Compare the text column only: Mesa sets the long-form bit on 21
	// instructions where the short form suffices, so offsets and bytes move.
	texts := func(l string) []string {
		var s []string
		for _, ln := range strings.Split(strings.TrimSpace(l), "\n") {
			s = append(s, stripListing(ln))
		}
		return s
	}
	a, b := texts(first), texts(list([]byte(out)))
	if len(a) != len(b) {
		t.Fatalf("%d instructions became %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("instruction %d: %q became %q", i, a[i], b[i])
		}
	}
}

func TestOutputFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "o.bin")
	out, err := run(t, "", "--text", "stack_adjust 56", "-o", p)
	if err != nil || out != "" {
		t.Fatalf("%q %v", out, err)
	}
	got, _ := os.ReadFile(p)
	if hex.EncodeToString(got) != "b50081052300" {
		t.Fatalf("file %x", got)
	}
}

func TestFileInput(t *testing.T) {
	p := filepath.Join(t.TempDir(), "in.s")
	if err := os.WriteFile(p, []byte("stack_adjust 56\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "", p, "--hex")
	if err != nil || out != "b50081052300\n" {
		t.Fatalf("%q %v", out, err)
	}
}

func TestErrors(t *testing.T) {
	dir := t.TempDir()
	for name, tc := range map[string]struct {
		stdin string
		args  []string
		want  string
	}{
		"no input":        {"", nil, "no input"},
		"both":            {"", []string{"--text", "x", "file"}, "either --text"},
		"g15":             {"", []string{"--gen", "g15", "--text", "trap"}, "not supported"},
		"unknown gen":     {"", []string{"--gen", "g99", "--text", "trap"}, "unknown generation"},
		"missing file":    {"", []string{"/nonexistent/agxas"}, "no such file"},
		"unknown mnemo":   {"", []string{"--text", "stop; frobnicate r0"}, "line 2"},
		"range":           {"", []string{"--text", "ldimm r0l, 4294967296"}, "out of range"},
		"stdin refusal":   {"imadd r0\n", []string{"-"}, "line 1"},
		"listing refusal": {"   0: 00 bogus\n", []string{"-", "--listing"}, "line 1"},
		"long line":       {strings.Repeat("a", maxLine+10) + "\n", []string{"-"}, "reading input"},
		"unwritable out":  {"", []string{"--text", "stop", "-o", filepath.Join(dir, "no", "such", "o")}, ""},
	} {
		out, err := run(t, tc.stdin, tc.args...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err %v, want %q", name, err, tc.want)
		}
		if out != "" {
			t.Errorf("%s: wrote %q before refusing", name, out)
		}
	}
}

// runReader is run with a reader on standard input.
func runReader(t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	cmd := RootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetIn(in)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestInputBounds(t *testing.T) {
	// Exactly maxInput bytes of comment is accepted; one more is refused. The
	// bound is lowered so that the test does not push 64 MiB through the tool.
	defer func(old int) { maxInput = old }(maxInput)
	maxInput = 4096
	atBound := strings.Repeat("#\n", maxInput/2)
	if len(atBound) != maxInput {
		t.Fatal("maxInput must be even for this test")
	}
	if _, err := run(t, atBound, "-"); err != nil {
		t.Fatalf("stdin of exactly maxInput bytes: %v", err)
	}
	if _, err := run(t, "", "--text", atBound); err != nil {
		t.Fatalf("--text of exactly maxInput bytes: %v", err)
	}
	if _, err := run(t, atBound+"#", "-"); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("oversized stdin: %v", err)
	}
	if _, err := run(t, "", "--text", atBound+"#"); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("oversized --text: %v", err)
	}
}

func TestDefaultInputBound(t *testing.T) {
	if maxInput != 64<<20 {
		t.Fatalf("maxInput = %d, want 64 MiB", maxInput)
	}
}

// A '#' comments out the rest of its line, ';' included.
func TestTextComments(t *testing.T) {
	want, err := run(t, "", "--hex", "--text", "imadd r0, r1, r2, r3")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"imadd r0, r1, r2, r3 # note; imadd r0, r1, r2, r3",
		"# one\nimadd r0, r1, r2, r3; # two; imadd r0, r1, r2, r3",
		"imadd r0, r1, r2, r3; # c",
	} {
		got, err := run(t, "", "--hex", "--text", text)
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", text, got, err, want)
		}
	}
	got, err := run(t, "", "--hex", "--text", "# note; imadd r0, r1, r2, r3")
	if err != nil || strings.TrimSpace(got) != "" {
		t.Errorf("all-comment line: got %q, %v; want no code", got, err)
	}
}

func TestReadErrors(t *testing.T) {
	boom := errors.New("boom")
	if _, err := runReader(t, iotest.ErrReader(boom), "-"); !errors.Is(err, boom) {
		t.Fatalf("stdin read error: %v", err)
	}
	// A directory opens but cannot be read.
	if _, err := run(t, "", t.TempDir()); err == nil {
		t.Fatal("reading a directory succeeded")
	}
}

func TestMainExit(t *testing.T) {
	code := -1
	osExit = func(c int) { code = c }
	defer func() { osExit = os.Exit }()
	old := os.Args
	os.Args = []string{"agxas"}
	defer func() { os.Args = old }()
	main()
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
}
