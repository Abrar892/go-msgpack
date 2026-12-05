package msgpack

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"time"
)

// Encode writes v as one MessagePack value. Accepted Go values are nil,
// bool, all int and uint widths, float32, float64, string, []byte (bin),
// []any, map[string]any, time.Time (timestamp extension), Ext and
// json.Number. Anything else is an error.
func Encode(w io.Writer, v any) error {
	e := &encoder{w: w}
	return e.encodeValue(v, 0)
}

// EncodeJSON reads one JSON value and writes it as MessagePack. JSON
// numbers keep their integer or float nature: 42 encodes as an int,
// 4.2 as a float64. The object forms {"$timestamp": ...}, {"$bin": ...}
// and {"$ext": ..., "data": ...} (see ToJSONValue) encode as a timestamp,
// binary and extension value respectively, so decode output round-trips.
func EncodeJSON(r io.Reader, w io.Writer) error {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("msgpack: trailing JSON data after top-level value")
		}
		return err
	}
	return Encode(w, v)
}

type encoder struct {
	w io.Writer
}

func (e *encoder) write(p []byte) error {
	_, err := e.w.Write(p)
	return err
}

func (e *encoder) encodeValue(v any, depth int) error {
	if depth > MaxDepth {
		return fmt.Errorf("msgpack: nesting exceeds %d levels", MaxDepth)
	}
	switch t := v.(type) {
	case nil:
		return e.write([]byte{0xc0})
	case bool:
		if t {
			return e.write([]byte{0xc3})
		}
		return e.write([]byte{0xc2})
	case int:
		return e.encodeInt(int64(t))
	case int8:
		return e.encodeInt(int64(t))
	case int16:
		return e.encodeInt(int64(t))
	case int32:
		return e.encodeInt(int64(t))
	case int64:
		return e.encodeInt(t)
	case uint:
		return e.encodeUint(uint64(t))
	case uint8:
		return e.encodeUint(uint64(t))
	case uint16:
		return e.encodeUint(uint64(t))
	case uint32:
		return e.encodeUint(uint64(t))
	case uint64:
		return e.encodeUint(t)
	case float32:
		var b [5]byte
		b[0] = 0xca
		binary.BigEndian.PutUint32(b[1:], math.Float32bits(t))
		return e.write(b[:])
	case float64:
		var b [9]byte
		b[0] = 0xcb
		binary.BigEndian.PutUint64(b[1:], math.Float64bits(t))
		return e.write(b[:])
	case json.Number:
		return e.encodeNumber(t)
	case string:
		return e.encodeString(t)
	case []byte:
		return e.encodeBin(t)
	case time.Time:
		b, err := encodeTimestamp(t)
		if err != nil {
			return err
		}
		return e.write(b)
	case Ext:
		return e.encodeExt(t.Type, t.Data)
	case []any:
		if err := e.encodeArrayHeader(len(t)); err != nil {
			return err
		}
		for _, elem := range t {
			if err := e.encodeValue(elem, depth+1); err != nil {
				return err
			}
		}
		return nil
	case map[string]any:
		return e.encodeMap(t, depth)
	default:
		return fmt.Errorf("msgpack: cannot encode %T", v)
	}
}

// encodeNumber keeps a JSON number's integer or float nature: "42" becomes
// an int, "18446744073709551615" a uint64, "4.2" a float64.
func (e *encoder) encodeNumber(n json.Number) error {
	if i, err := n.Int64(); err == nil {
		return e.encodeInt(i)
	}
	if u, err := strconv.ParseUint(n.String(), 10, 64); err == nil {
		return e.encodeUint(u)
	}
	f, err := n.Float64()
	if err != nil {
		return fmt.Errorf("msgpack: invalid JSON number %q", n.String())
	}
	return e.encodeValue(f, 0)
}

func (e *encoder) encodeInt(v int64) error {
	switch {
	case v >= 0 && v <= 127:
		return e.write([]byte{byte(v)})
	case v >= -32 && v < 0:
		return e.write([]byte{byte(v)})
	case v >= math.MinInt8 && v <= math.MaxInt8:
		return e.write([]byte{0xd0, byte(v)})
	case v >= math.MinInt16 && v <= math.MaxInt16:
		var b [3]byte
		b[0] = 0xd1
		binary.BigEndian.PutUint16(b[1:], uint16(v))
		return e.write(b[:])
	case v >= math.MinInt32 && v <= math.MaxInt32:
		var b [5]byte
		b[0] = 0xd2
		binary.BigEndian.PutUint32(b[1:], uint32(v))
		return e.write(b[:])
	default:
		var b [9]byte
		b[0] = 0xd3
		binary.BigEndian.PutUint64(b[1:], uint64(v))
		return e.write(b[:])
	}
}

func (e *encoder) encodeUint(v uint64) error {
	switch {
	case v <= 127:
		return e.write([]byte{byte(v)})
	case v <= math.MaxUint8:
		return e.write([]byte{0xcc, byte(v)})
	case v <= math.MaxUint16:
		var b [3]byte
		b[0] = 0xcd
		binary.BigEndian.PutUint16(b[1:], uint16(v))
		return e.write(b[:])
	case v <= math.MaxUint32:
		var b [5]byte
		b[0] = 0xce
		binary.BigEndian.PutUint32(b[1:], uint32(v))
		return e.write(b[:])
	default:
		var b [9]byte
		b[0] = 0xcf
		binary.BigEndian.PutUint64(b[1:], v)
		return e.write(b[:])
	}
}

func (e *encoder) encodeString(s string) error {
	n := len(s)
	switch {
	case n < 32:
		if err := e.write([]byte{0xa0 | byte(n)}); err != nil {
			return err
		}
	case n < 256:
		if err := e.write([]byte{0xd9, byte(n)}); err != nil {
			return err
		}
	case n < 65536:
		var b [3]byte
		b[0] = 0xda
		binary.BigEndian.PutUint16(b[1:], uint16(n))
		if err := e.write(b[:]); err != nil {
			return err
		}
	default:
		var b [5]byte
		b[0] = 0xdb
		binary.BigEndian.PutUint32(b[1:], uint32(n))
		if err := e.write(b[:]); err != nil {
			return err
		}
	}
	return e.write([]byte(s))
}

func (e *encoder) encodeBin(b []byte) error {
	n := len(b)
	switch {
	case n < 256:
		if err := e.write([]byte{0xc4, byte(n)}); err != nil {
			return err
		}
	case n < 65536:
		var h [3]byte
		h[0] = 0xc5
		binary.BigEndian.PutUint16(h[1:], uint16(n))
		if err := e.write(h[:]); err != nil {
			return err
		}
	default:
		var h [5]byte
		h[0] = 0xc6
		binary.BigEndian.PutUint32(h[1:], uint32(n))
		if err := e.write(h[:]); err != nil {
			return err
		}
	}
	return e.write(b)
}

func (e *encoder) encodeArrayHeader(n int) error {
	switch {
	case n < 16:
		return e.write([]byte{0x90 | byte(n)})
	case n < 65536:
		var b [3]byte
		b[0] = 0xdc
		binary.BigEndian.PutUint16(b[1:], uint16(n))
		return e.write(b[:])
	default:
		var b [5]byte
		b[0] = 0xdd
		binary.BigEndian.PutUint32(b[1:], uint32(n))
		return e.write(b[:])
	}
}

func (e *encoder) encodeMapHeader(n int) error {
	switch {
	case n < 16:
		return e.write([]byte{0x80 | byte(n)})
	case n < 65536:
		var b [3]byte
		b[0] = 0xde
		binary.BigEndian.PutUint16(b[1:], uint16(n))
		return e.write(b[:])
	default:
		var b [5]byte
		b[0] = 0xdf
		binary.BigEndian.PutUint32(b[1:], uint32(n))
		return e.write(b[:])
	}
}

// encodeMap writes a map with keys in sorted order, so encoding the same
// value twice always produces the same bytes. The three single-key JSON
// forms are translated back to their MessagePack values.
func (e *encoder) encodeMap(m map[string]any, depth int) error {
	if t, ok := asTimestampForm(m); ok {
		b, err := encodeTimestamp(t)
		if err != nil {
			return err
		}
		return e.write(b)
	}
	if b, ok := asBinForm(m); ok {
		return e.encodeBin(b)
	}
	if ext, ok := asExtForm(m); ok {
		return e.encodeExt(ext.Type, ext.Data)
	}
	if err := e.encodeMapHeader(len(m)); err != nil {
		return err
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := e.encodeString(k); err != nil {
			return err
		}
		if err := e.encodeValue(m[k], depth+1); err != nil {
			return err
		}
	}
	return nil
}

func asTimestampForm(m map[string]any) (time.Time, bool) {
	if len(m) != 1 {
		return time.Time{}, false
	}
	s, ok := m["$timestamp"].(string)
	if !ok {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func asBinForm(m map[string]any) ([]byte, bool) {
	if len(m) != 1 {
		return nil, false
	}
	s, ok := m["$bin"].(string)
	if !ok {
		return nil, false
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, false
	}
	return b, true
}

func asExtForm(m map[string]any) (Ext, bool) {
	if len(m) != 2 {
		return Ext{}, false
	}
	typ, ok := m["$ext"].(json.Number)
	if !ok {
		return Ext{}, false
	}
	data, ok := m["data"].(string)
	if !ok {
		return Ext{}, false
	}
	t, err := typ.Int64()
	if err != nil || t < -128 || t > 127 {
		return Ext{}, false
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return Ext{}, false
	}
	return Ext{Type: int8(t), Data: b}, true
}

func (e *encoder) encodeExt(typ int8, data []byte) error {
	n := len(data)
	var h []byte
	switch n {
	case 1:
		h = []byte{0xd4, byte(typ)}
	case 2:
		h = []byte{0xd5, byte(typ)}
	case 4:
		h = []byte{0xd6, byte(typ)}
	case 8:
		h = []byte{0xd7, byte(typ)}
	case 16:
		h = []byte{0xd8, byte(typ)}
	default:
		switch {
		case n < 256:
			h = []byte{0xc7, byte(n), byte(typ)}
		case n < 65536:
			var b [4]byte
			b[0] = 0xc8
			binary.BigEndian.PutUint16(b[1:], uint16(n))
			b[3] = byte(typ)
			h = b[:]
		default:
			var b [6]byte
			b[0] = 0xc9
			binary.BigEndian.PutUint32(b[1:], uint32(n))
			b[5] = byte(typ)
			h = b[:]
		}
	}
	if err := e.write(h); err != nil {
		return err
	}
	return e.write(data)
}

// encodeTimestamp picks the smallest of the three spec layouts.
func encodeTimestamp(t time.Time) ([]byte, error) {
	t = t.UTC()
	sec := t.Unix()
	nsec := int64(t.Nanosecond())
	if sec >= 0 && sec <= 0xffffffff && nsec == 0 {
		out := make([]byte, 6)
		out[0] = 0xd6
		out[1] = 0xff
		binary.BigEndian.PutUint32(out[2:], uint32(sec))
		return out, nil
	}
	if sec >= 0 && sec <= 0x00000003ffffffff {
		out := make([]byte, 10)
		out[0] = 0xd7
		out[1] = 0xff
		binary.BigEndian.PutUint64(out[2:], uint64(nsec)<<34|uint64(sec))
		return out, nil
	}
	out := make([]byte, 15)
	out[0] = 0xc7
	out[1] = 0x0c
	out[2] = 0xff
	binary.BigEndian.PutUint32(out[3:], uint32(nsec))
	binary.BigEndian.PutUint64(out[7:], uint64(sec))
	return out, nil
}
