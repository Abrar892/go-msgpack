package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunVersionAndHelp(t *testing.T) {
	var out, err bytes.Buffer
	if code := run([]string{"version"}, &out, &err); code != 0 {
		t.Fatalf("version: exit %d", code)
	}
	if !strings.HasPrefix(out.String(), "msgpack ") {
		t.Errorf("version output: %q", out.String())
	}
	out.Reset()
	if code := run([]string{"--help"}, &out, &err); code != 0 {
		t.Fatalf("help: exit %d", code)
	}
	if !strings.Contains(out.String(), "encode") {
		t.Errorf("help output: %q", out.String())
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var out, err bytes.Buffer
	if code := run([]string{"frobnicate"}, &out, &err); code == 0 {
		t.Error("unknown command: expected non-zero exit")
	}
}

func TestRunEncodeDecodeFiles(t *testing.T) {
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "in.json")
	msgPath := filepath.Join(dir, "out.msgpack")
	if err := os.WriteFile(jsonPath, []byte(`{"name": "msgpack", "n": 42, "tags": ["a", "b"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	if code := run([]string{"encode", "-i", jsonPath, "-o", msgPath}, &out, &errBuf); code != 0 {
		t.Fatalf("encode: exit %d: %s", code, errBuf.String())
	}
	decodedPath := filepath.Join(dir, "out.json")
	if code := run([]string{"decode", "-i", msgPath, "-o", decodedPath}, &out, &errBuf); code != 0 {
		t.Fatalf("decode: exit %d: %s", code, errBuf.String())
	}
	got, err := os.ReadFile(decodedPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `"name": "msgpack"`) || !strings.Contains(string(got), `"n": 42`) {
		t.Errorf("decoded JSON: %s", got)
	}
}

func TestRunValidateExitCodes(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.msgpack")
	bad := filepath.Join(dir, "bad.msgpack")
	// {"a": 1} and a truncated value.
	if err := os.WriteFile(good, []byte{0x81, 0xa1, 'a', 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte{0xa5, 'h', 'e'}, 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	if code := run([]string{"validate", "-i", good}, &out, &errBuf); code != 0 {
		t.Errorf("validate good: exit %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "valid") {
		t.Errorf("validate good output: %q", out.String())
	}
	out.Reset()
	if code := run([]string{"validate", "-i", bad}, &out, &errBuf); code != 2 {
		t.Errorf("validate bad: exit %d, want 2", code)
	}
}

func TestRunInspect(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "v.msgpack")
	if err := os.WriteFile(p, []byte{0x92, 0x01, 0xa1, 'x'}, 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	if code := run([]string{"inspect", "-i", p}, &out, &errBuf); code != 0 {
		t.Fatalf("inspect: exit %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "array(2)") || !strings.Contains(out.String(), `str "x"`) {
		t.Errorf("inspect output: %q", out.String())
	}
}

func TestRunDecodeBadInput(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bad.msgpack")
	if err := os.WriteFile(p, []byte{0xc1}, 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	if code := run([]string{"decode", "-i", p}, &out, &errBuf); code == 0 {
		t.Error("decode 0xc1: expected non-zero exit")
	}
}

func TestRunMissingInputFile(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"encode", "-i", "/nonexistent/file.json"}, &out, &errBuf); code == 0 {
		t.Error("missing input: expected non-zero exit")
	}
}
