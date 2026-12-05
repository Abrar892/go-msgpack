package msgpack

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

func mustDecode(t *testing.T, b []byte) any {
	t.Helper()
	v, err := Decode(b)
	if err != nil {
		t.Fatalf("Decode(%x): %v", b, err)
	}
	return v
}

func mustEncode(t *testing.T, v any) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := Encode(&buf, v); err != nil {
		t.Fatalf("Encode(%v): %v", v, err)
	}
	return buf.Bytes()
}

// Golden vectors taken from the MessagePack spec examples.
func TestGoldenDecode(t *testing.T) {
	cases := []struct {
		hex  string
		want any
	}{
		{"c0", nil},
		{"c2", false},
		{"c3", true},
		{"00", uint64(0)},
		{"7f", uint64(127)},
		{"ccff", uint64(255)},
		{"cd0100", uint64(256)},
		{"ce00010000", uint64(65536)},
		{"cf0000000100000000", uint64(4294967296)},
		{"d0ff", int64(-1)},
		{"d1ff00", int64(-256)},
		{"d2ffff0000", int64(-65536)},
		{"d3ffffffff00000000", int64(-4294967296)},
		{"e0", int64(-32)},
		{"ff", int64(-1)},
		{"ca3fc00000", float64(1.5)},
		{"cb3ff8000000000000", float64(1.5)},
		{"a161", "a"},
		{"d90568656c6c6f", "hello"},
		{"920102", []any{uint64(1), uint64(2)}},
		{"81a16101", map[string]any{"a": uint64(1)}},
		{"c403010203", []byte{1, 2, 3}},
	}
	for _, tc := range cases {
		b := hexBytes(t, tc.hex)
		got := mustDecode(t, b)
		if !deepEqual(got, tc.want) {
			t.Errorf("Decode(%s): got %#v, want %#v", tc.hex, got, tc.want)
		}
	}
}

func hexBytes(t *testing.T, s string) []byte {
	t.Helper()
	var out []byte
	for i := 0; i < len(s); i += 2 {
		hi := hexVal(s[i])
		lo := hexVal(s[i+1])
		if hi < 0 || lo < 0 {
			t.Fatalf("bad hex %q", s)
		}
		out = append(out, byte(hi<<4|lo))
	}
	return out
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// deepEqual compares decoded values, treating int64/uint64/float64
// distinctly and []byte by contents.
func deepEqual(a, b any) bool {
	switch av := a.(type) {
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !deepEqual(av[i], bv[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, v := range av {
			if !deepEqual(v, bv[k]) {
				return false
			}
		}
		return true
	case []byte:
		bv, ok := b.([]byte)
		return ok && bytes.Equal(av, bv)
	case float64:
		bv, ok := b.(float64)
		return ok && (av == bv || (math.IsNaN(av) && math.IsNaN(bv)))
	default:
		return a == b
	}
}

func TestGoldenEncode(t *testing.T) {
	cases := []struct {
		value any
		hex   string
	}{
		{nil, "c0"},
		{true, "c3"},
		{uint64(0), "00"},
		{uint64(127), "7f"},
		{uint64(128), "cc80"},
		{uint64(65535), "cdffff"},
		{int64(-1), "ff"},
		{int64(-33), "d0df"},
		{int64(-129), "d1ff7f"},
		{float64(1.5), "cb3ff8000000000000"},
		{float32(1.5), "ca3fc00000"},
		{"hello", "a568656c6c6f"},
		{[]byte{1, 2, 3}, "c403010203"},
		{[]any{uint64(1), "a"}, "9201a161"},
	}
	for _, tc := range cases {
		got := mustEncode(t, tc.value)
		if !bytes.Equal(got, hexBytes(t, tc.hex)) {
			t.Errorf("Encode(%#v): got %x, want %s", tc.value, got, tc.hex)
		}
	}
}

func TestEncodeUsesNarrowestForm(t *testing.T) {
	// 200 fits uint8, not fixint; -100 fits int8, not int16.
	if got := mustEncode(t, uint64(200)); !bytes.Equal(got, []byte{0xcc, 200}) {
		t.Errorf("uint 200: got %x, want cc c8", got)
	}
	if got := mustEncode(t, int64(-100)); !bytes.Equal(got, []byte{0xd0, 0x9c}) {
		t.Errorf("int -100: got %x, want d0 9c", got)
	}
}

func TestRoundTripJSON(t *testing.T) {
	docs := []string{
		`null`,
		`true`,
		`42`,
		`-7`,
		`18446744073709551615`,
		`4.2`,
		`"hello, 世界"`,
		`""`,
		`[]`,
		`{}`,
		`[1, "two", 3.5, true, null, [1, 2], {"k": "v"}]`,
		`{"a": 1, "b": [true, false], "c": {"d": null}}`,
		`{"emoji": "🎉", "nested": {"deep": [1, [2, [3]]]}}`,
	}
	for _, doc := range docs {
		var buf bytes.Buffer
		if err := EncodeJSON(strings.NewReader(doc), &buf); err != nil {
			t.Fatalf("EncodeJSON(%s): %v", doc, err)
		}
		v, err := Decode(buf.Bytes())
		if err != nil {
			t.Fatalf("Decode after EncodeJSON(%s): %v", doc, err)
		}
		// Re-encode the decoded value and compare bytes: deterministic
		// encoding means the round trip must be byte-identical.
		var buf2 bytes.Buffer
		if err := Encode(&buf2, v); err != nil {
			t.Fatalf("re-Encode(%s): %v", doc, err)
		}
		if !bytes.Equal(buf.Bytes(), buf2.Bytes()) {
			t.Errorf("round trip %s: %x != %x", doc, buf.Bytes(), buf2.Bytes())
		}
		// And the JSON text must survive the trip.
		gotJSON, _ := json.Marshal(ToJSONValue(v))
		var want, got any
		if err := json.Unmarshal([]byte(doc), &want); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(gotJSON, &got); err != nil {
			t.Fatal(err)
		}
		if !deepEqual(normalizeJSON(want), normalizeJSON(got)) {
			t.Errorf("JSON round trip %s: got %s", doc, gotJSON)
		}
	}
}

// normalizeJSON converts json-decoded numbers to float64 so deepEqual can
// compare them with the float64/int64 mix Decode produces.
func normalizeJSON(v any) any {
	switch t := v.(type) {
	case float64:
		return t
	case []any:
		for i, e := range t {
			t[i] = normalizeJSON(e)
		}
		return t
	case map[string]any:
		for k, e := range t {
			t[k] = normalizeJSON(e)
		}
		return t
	default:
		return v
	}
}

func TestTimestampRoundTrip(t *testing.T) {
	times := []time.Time{
		time.Unix(1700000000, 0).UTC(),           // whole seconds -> 32-bit
		time.Unix(1700000000, 123456789).UTC(),   // nanos -> 64-bit
		time.Unix(-1, 500000000).UTC(),           // negative -> 96-bit
		time.Unix(0, 0).UTC(),                    // epoch
		time.Unix(253402300799, 999999999).UTC(), // far future, nanos
	}
	for _, ts := range times {
		got := mustEncode(t, ts)
		v := mustDecode(t, got)
		gotTime, ok := v.(time.Time)
		if !ok {
			t.Fatalf("Decode(timestamp %v): got %T", ts, v)
		}
		if !gotTime.Equal(ts) {
			t.Errorf("timestamp %v: got %v", ts, gotTime)
		}
	}
	// Spec vector: fixext4 timestamp for 2017-01-01T00:00:00Z.
	v := mustDecode(t, hexBytes(t, "d6ff58684680"))
	if got, ok := v.(time.Time); !ok || got.Unix() != 1483228800 {
		t.Errorf("fixext4 timestamp: got %#v", v)
	}
}

func TestExtRoundTrip(t *testing.T) {
	ext := Ext{Type: 1, Data: []byte{0xde, 0xad, 0xbe, 0xef}}
	got := mustEncode(t, ext)
	v := mustDecode(t, got)
	back, ok := v.(Ext)
	if !ok || back.Type != 1 || !bytes.Equal(back.Data, ext.Data) {
		t.Errorf("ext round trip: got %#v", v)
	}
	// JSON form round-trips through EncodeJSON.
	var buf bytes.Buffer
	if err := EncodeJSON(strings.NewReader(`{"$ext": 1, "data": "3q2+7w=="}`), &buf); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), got) {
		t.Errorf("ext JSON form: got %x, want %x", buf.Bytes(), got)
	}
}

func TestBinJSONForm(t *testing.T) {
	var buf bytes.Buffer
	if err := EncodeJSON(strings.NewReader(`{"$bin": "AAEC"}`), &buf); err != nil {
		t.Fatal(err)
	}
	v := mustDecode(t, buf.Bytes())
	b, ok := v.([]byte)
	if !ok || !bytes.Equal(b, []byte{0, 1, 2}) {
		t.Errorf("bin JSON form: got %#v", v)
	}
}

func TestDecodeErrors(t *testing.T) {
	cases := []struct {
		name string
		hex  string
	}{
		{"empty", ""},
		{"truncated fixstr", "a568656c"},
		{"truncated uint16", "cd01"},
		{"never-used byte", "c1"},
		{"invalid type byte", "c7"}, // ext8 without length/type/data
		{"truncated array", "930102"},
		{"truncated map", "81a161"},
		{"trailing bytes", "01ff"},
		{"invalid utf-8 string", "a1ff"},
		{"truncated ext", "d401"},
	}
	for _, tc := range cases {
		if _, err := Decode(hexBytes(t, tc.hex)); err == nil {
			t.Errorf("%s: expected error, got none", tc.name)
		}
	}
}

func TestDecodeNonStringMapKey(t *testing.T) {
	// {1: "a"} — valid MessagePack, but no JSON representation.
	if _, err := Decode(hexBytes(t, "8101a161")); err == nil {
		t.Error("int-keyed map: expected error from Decode, got none")
	}
	// Validate and Inspect must still accept it.
	if err := Validate(hexBytes(t, "8101a161")); err != nil {
		t.Errorf("Validate(int-keyed map): %v", err)
	}
	var buf bytes.Buffer
	if err := Inspect(&buf, hexBytes(t, "8101a161")); err != nil {
		t.Errorf("Inspect(int-keyed map): %v", err)
	}
	if !strings.Contains(buf.String(), "int 1") {
		t.Errorf("Inspect output missing key: %q", buf.String())
	}
}

func TestValidate(t *testing.T) {
	valid := []string{"c0", "a568656c6c6f", "920102", "81a16101", "8101a161"}
	for _, h := range valid {
		if err := Validate(hexBytes(t, h)); err != nil {
			t.Errorf("Validate(%s): %v", h, err)
		}
	}
	invalid := []string{"", "c1", "a56865", "01ff", "93"}
	for _, h := range invalid {
		if err := Validate(hexBytes(t, h)); err == nil {
			t.Errorf("Validate(%s): expected error", h)
		}
	}
}

func TestInspectOutput(t *testing.T) {
	var buf bytes.Buffer
	if err := Inspect(&buf, hexBytes(t, "81a161920102")); err != nil {
		t.Fatal(err)
	}
	want := "000000 map(1)\n" +
		"  000001 str \"a\"\n" +
		"  000003 array(2)\n" +
		"    000004 uint 1\n" +
		"    000005 uint 2\n"
	if buf.String() != want {
		t.Errorf("Inspect output:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestEncodeErrors(t *testing.T) {
	// Unsupported Go type.
	var buf bytes.Buffer
	if err := Encode(&buf, struct{ X int }{1}); err == nil {
		t.Error("Encode(struct): expected error")
	}
	// Trailing JSON data.
	if err := EncodeJSON(strings.NewReader(`1 2`), &buf); err == nil {
		t.Error("EncodeJSON trailing data: expected error")
	}
	// Bad JSON.
	if err := EncodeJSON(strings.NewReader(`{bad`), &buf); err == nil {
		t.Error("EncodeJSON bad JSON: expected error")
	}
}

func TestMapKeysSorted(t *testing.T) {
	got := mustEncode(t, map[string]any{"b": uint64(2), "a": uint64(1)})
	want := hexBytes(t, "82a16101a16202")
	if !bytes.Equal(got, want) {
		t.Errorf("map encoding: got %x, want %x", got, want)
	}
}

func TestNestingLimit(t *testing.T) {
	// 600 nested arrays: one byte per level.
	data := bytes.Repeat([]byte{0x91}, 600)
	data = append(data, 0x01)
	if _, err := Decode(data); err == nil {
		t.Error("deep nesting: expected depth error")
	}
	if err := Validate(data); err == nil {
		t.Error("deep nesting validate: expected depth error")
	}
}

func TestEmptyInput(t *testing.T) {
	if _, err := Decode(nil); err == nil {
		t.Error("Decode(nil): expected error")
	}
	if err := Validate(nil); err == nil {
		t.Error("Validate(nil): expected error")
	}
}
