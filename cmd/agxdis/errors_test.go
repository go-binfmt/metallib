package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

type failReader struct{}

func (failReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestErrorsNameTheirCause(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "no input"},
		{[]string{"--hex", "zz"}, "--hex"},
		{[]string{"--hex", "00", "file"}, "not both"},
		{[]string{"/nonexistent/agxdis"}, "no such file"},
		{[]string{dir}, "is a directory"},
		{[]string{"--hex", "ffff"}, "unknown, truncated"},
		{[]string{"--hex", "02"}, "unknown, truncated"},
	} {
		_, err := run(t, "", c.args...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
}

func TestReadAll(t *testing.T) {
	if _, err := readAll(failReader{}); err == nil || err.Error() != "boom" {
		t.Errorf("read error: %v", err)
	}
	if b, err := readAll(io.LimitReader(zeros{}, maxInput)); err != nil || len(b) != maxInput {
		t.Errorf("exactly maxInput: %d %v", len(b), err)
	}
	if _, err := readAll(io.LimitReader(zeros{}, maxInput+1)); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("maxInput+1: %v", err)
	}
}

func TestStdinReadError(t *testing.T) {
	cmd := RootCmd()
	cmd.SetIn(failReader{})
	cmd.SetArgs([]string{"-"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err == nil || err.Error() != "boom" {
		t.Fatalf("%v", err)
	}
}

// A write failure that surfaces while the listing is still being produced
// (the bufio buffer filled up) stops it there: the unknown instruction that
// follows must not replace the write error with its own.
func TestWriteErrorStopsTheListing(t *testing.T) {
	code := append(bytes.Repeat([]byte{0x88, 0x00}, 1000), 0xff, 0xff)
	if err := disassemble(failWriter{}, code); err == nil || err.Error() != "disk full" {
		t.Fatalf("%v", err)
	}
}

func TestWriteError(t *testing.T) {
	if err := disassemble(failWriter{}, []byte{0x88, 0x00}); err == nil || err.Error() != "disk full" {
		t.Fatalf("%v", err)
	}
}
