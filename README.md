# go-msgpack

A zero-dependency MessagePack encoder/decoder CLI for Go — convert JSON to
MessagePack and back, inspect binary payloads, and validate them.

MessagePack is a compact binary serialization format: same idea as JSON,
but smaller and faster, and widely used on the wire between services
(Fluentd, Redis, Tarantool, and many RPC protocols). This tool is for the
moments you need to see inside a `.msgpack` file, or produce one from JSON
without pulling in a library.

## Install

```sh
go build -o msgpack ./cmd/msgpack
```

Requires Go 1.23 or later. No external dependencies.

## Usage

```sh
# JSON -> MessagePack
echo '{"name": "msgpack", "n": 42}' | msgpack encode > data.msgpack

# MessagePack -> JSON (pretty-printed by default)
msgpack decode -i data.msgpack
msgpack decode -i data.msgpack --compact

# Typed dump with byte offsets — useful for payloads JSON can't hold
msgpack inspect -i data.msgpack

# Well-formedness check (exit 0 = valid, 2 = invalid)
msgpack validate -i data.msgpack
```

With no `-i` flag input is read from stdin; with no `-o` flag output goes
to stdout. Files can also be given with `-i file -o file`.

## JSON representation

JSON has no binary, timestamp, or extension type, so decoded values that
need one use a small object form — and `encode` accepts the same forms
back, so decode output round-trips exactly:

| MessagePack value | JSON form |
| --- | --- |
| timestamp (ext -1) | `{"$timestamp": "2026-12-05T11:00:00Z"}` |
| bin | `{"$bin": "<base64>"}` |
| ext (other types) | `{"$ext": 1, "data": "<base64>"}` |

JSON numbers keep their integer or float nature: `42` encodes as an int,
`4.2` as a float64, `18446744073709551615` as a uint64.

`inspect` output for `{"a": [1, 2]}`:

```
000000 map(1)
  000001 str "a"
  000005 array(2)
    000006 uint 1
    000007 uint 2
```

## Design decisions

- **Zero dependencies, standard library only.** The whole codec is a
  hand-rolled reader/writer over the spec's type bytes; nothing to audit
  beyond this repo.
- **Narrowest-width encoding.** Every value is written in its smallest
  form (positive fixint before uint8, fixstr before str8, ...), and map
  keys are sorted, so encoding the same value twice always produces the
  same bytes. That makes the encoder testable against the spec's golden
  vectors and makes `validate`/`inspect` output stable.
- **Depth limit (512 levels).** All three decoders reject nesting deeper
  than that, so a corrupt or hostile payload can't exhaust the stack.
- **Strict where the spec is strict.** Strings must be valid UTF-8, the
  reserved `0xc1` byte is an error, and trailing bytes after the top-level
  value are an error. `decode` additionally rejects maps with non-string
  keys, because they have no JSON form — `inspect` and `validate` still
  accept them.
- **Timestamps follow the spec's three layouts.** Whole-second times use
  the 4-byte form, nanosecond times the 8-byte form, and negative times
  the 12-byte form.

## Tests

```sh
go vet ./...
go test ./...
```

22 tests: spec golden vectors for encode and decode, JSON round-trips,
timestamp and extension round-trips, error cases (truncation, `0xc1`,
trailing bytes, bad UTF-8, non-string map keys), the depth limit, and CLI
exit codes.

## License

MIT — see [LICENSE](LICENSE).
