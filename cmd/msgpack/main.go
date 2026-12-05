// Command msgpack converts between JSON and MessagePack.
//
//	msgpack encode [-i file] [-o file]    JSON -> MessagePack
//	msgpack decode [-i file] [-o file] [--compact]  MessagePack -> JSON
//	msgpack inspect [-i file]             typed dump with byte offsets
//	msgpack validate [-i file]            exit 0 if well-formed, 2 if not
//
// With no -i flag input is read from stdin; with no -o flag output goes to
// stdout. Use "-" for stdin/stdout explicitly.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Abrar892/go-msgpack/msgpack"
)

const version = "1.0.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 1
	}
	switch args[0] {
	case "encode":
		return cmdEncode(args[1:], stdout, stderr)
	case "decode":
		return cmdDecode(args[1:], stdout, stderr)
	case "inspect":
		return cmdInspect(args[1:], stdout, stderr)
	case "validate":
		return cmdValidate(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		usage(stdout)
		return 0
	case "-v", "--version", "version":
		fmt.Fprintf(stdout, "msgpack %s\n", version)
		return 0
	default:
		fmt.Fprintf(stderr, "msgpack: unknown command %q\n", args[0])
		usage(stderr)
		return 1
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `msgpack — convert between JSON and MessagePack

Usage:
  msgpack encode [-i file] [-o file]    JSON -> MessagePack
  msgpack decode [-i file] [-o file] [--compact]  MessagePack -> JSON
  msgpack inspect [-i file]             typed dump with byte offsets
  msgpack validate [-i file]            exit 0 if well-formed, 2 if not

With no -i flag input is read from stdin; with no -o flag output goes to
stdout. Use "-" for stdin/stdout explicitly.

Decoded JSON uses {"$timestamp": "..."}, {"$bin": "<base64>"} and
{"$ext": <type>, "data": "<base64>"} for values JSON cannot hold; encode
accepts the same forms back, so decode output round-trips.
`)
}

// ioFlags parses the -i/-o flags shared by every command.
func ioFlags(args []string, stderr io.Writer) (input, output string, rest []string, ok bool) {
	fs := flag.NewFlagSet("msgpack", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&input, "i", "", "input file (default: stdin)")
	fs.StringVar(&output, "o", "", "output file (default: stdout)")
	if err := fs.Parse(args); err != nil {
		return "", "", nil, false
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "msgpack: unexpected argument %q\n", fs.Arg(0))
		return "", "", nil, false
	}
	return input, output, nil, true
}

func openInput(name string) (io.ReadCloser, error) {
	if name == "" || name == "-" {
		return io.NopCloser(os.Stdin), nil
	}
	return os.Open(name)
}

func openOutput(name string) (io.WriteCloser, error) {
	if name == "" || name == "-" {
		return nopWriteCloser{os.Stdout}, nil
	}
	return os.Create(name)
}

type nopWriteCloser struct{ io.Writer }

func (n nopWriteCloser) Close() error { return nil }

func cmdEncode(args []string, stdout, stderr io.Writer) int {
	in, out, _, ok := ioFlags(args, stderr)
	if !ok {
		return 1
	}
	src, err := openInput(in)
	if err != nil {
		fmt.Fprintf(stderr, "msgpack: %v\n", err)
		return 1
	}
	defer src.Close()
	var buf bytes.Buffer
	if err := msgpack.EncodeJSON(src, &buf); err != nil {
		fmt.Fprintf(stderr, "msgpack: %v\n", err)
		return 1
	}
	return writeOut(out, buf.Bytes(), stdout, stderr)
}

func cmdDecode(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("decode", flag.ContinueOnError)
	fs.SetOutput(stderr)
	in := fs.String("i", "", "input file (default: stdin)")
	out := fs.String("o", "", "output file (default: stdout)")
	compact := fs.Bool("compact", false, "compact JSON instead of indented")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "msgpack: unexpected argument %q\n", fs.Arg(0))
		return 1
	}
	src, err := openInput(*in)
	if err != nil {
		fmt.Fprintf(stderr, "msgpack: %v\n", err)
		return 1
	}
	defer src.Close()
	data, err := io.ReadAll(src)
	if err != nil {
		fmt.Fprintf(stderr, "msgpack: %v\n", err)
		return 1
	}
	v, err := msgpack.Decode(data)
	if err != nil {
		fmt.Fprintf(stderr, "msgpack: %v\n", err)
		return 1
	}
	var outBytes []byte
	if *compact {
		outBytes, err = json.Marshal(msgpack.ToJSONValue(v))
	} else {
		outBytes, err = json.MarshalIndent(msgpack.ToJSONValue(v), "", "  ")
	}
	if err != nil {
		fmt.Fprintf(stderr, "msgpack: %v\n", err)
		return 1
	}
	outBytes = append(outBytes, '\n')
	return writeOut(*out, outBytes, stdout, stderr)
}

func cmdInspect(args []string, stdout, stderr io.Writer) int {
	in, out, _, ok := ioFlags(args, stderr)
	if !ok {
		return 1
	}
	src, err := openInput(in)
	if err != nil {
		fmt.Fprintf(stderr, "msgpack: %v\n", err)
		return 1
	}
	defer src.Close()
	data, err := io.ReadAll(src)
	if err != nil {
		fmt.Fprintf(stderr, "msgpack: %v\n", err)
		return 1
	}
	var buf bytes.Buffer
	if err := msgpack.Inspect(&buf, data); err != nil {
		fmt.Fprintf(stderr, "msgpack: %v\n", err)
		return 1
	}
	return writeOut(out, buf.Bytes(), stdout, stderr)
}

func cmdValidate(args []string, stdout, stderr io.Writer) int {
	in, _, _, ok := ioFlags(args, stderr)
	if !ok {
		return 1
	}
	src, err := openInput(in)
	if err != nil {
		fmt.Fprintf(stderr, "msgpack: %v\n", err)
		return 1
	}
	defer src.Close()
	data, err := io.ReadAll(src)
	if err != nil {
		fmt.Fprintf(stderr, "msgpack: %v\n", err)
		return 1
	}
	if err := msgpack.Validate(data); err != nil {
		fmt.Fprintf(stderr, "msgpack: invalid: %v\n", err)
		return 2
	}
	fmt.Fprintln(stdout, "valid")
	return 0
}

func writeOut(name string, data []byte, stdout, stderr io.Writer) int {
	if name == "" || name == "-" {
		if _, err := stdout.Write(data); err != nil {
			fmt.Fprintf(stderr, "msgpack: %v\n", err)
			return 1
		}
		return 0
	}
	if err := os.WriteFile(name, data, 0o644); err != nil {
		fmt.Fprintf(stderr, "msgpack: %v\n", err)
		return 1
	}
	return 0
}
