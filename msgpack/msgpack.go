// Package msgpack implements a zero-dependency MessagePack encoder and
// decoder (https://msgpack.org). It covers the full type system — nil,
// booleans, integers, floats, strings, binary, arrays, maps, extension
// types and timestamps — and maps MessagePack values onto Go values that
// encoding/json can render.
//
// Design notes:
//
//   - Decode returns idiomatic Go values: nil, bool, int64, uint64, float64,
//     string, []byte (bin), []any (array), map[string]any (map),
//     time.Time (timestamp extension, type -1) and Ext (other extensions).
//     Maps with non-string keys are rejected by Decode, because they have
//     no JSON representation; use Inspect to look at those.
//   - Encode writes the narrowest representation for every value
//     (positive fixint before uint8, fixstr before str8, ...), and map keys
//     in sorted order so output is deterministic.
//   - All decoders enforce a maximum nesting depth (MaxDepth) so a hostile
//     or corrupt payload cannot exhaust the stack.
//   - Timestamps follow the spec: 32-bit when the value fits, 64-bit for
//     nanosecond precision, 96-bit otherwise (including negative seconds).
package msgpack

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"
	"unicode/utf8"
)

// MaxDepth is the deepest nesting of arrays and maps the decoders accept.
const MaxDepth = 512

// ErrTruncated is returned when the input ends in the middle of a value.
var ErrTruncated = errors.New("msgpack: truncated input")

// ErrNeverUsed is returned for the 0xc1 type byte, which the spec reserves
// and never assigns.
var ErrNeverUsed = errors.New("msgpack: 0xc1 is never used")

// Ext is a MessagePack extension value of a type other than the timestamp
// (type -1, which decodes to time.Time).
type Ext struct {
	Type int8
	Data []byte
}

type kind int

const (
	kindNil kind = iota
	kindBool
	kindInt
	kindUint
	kindFloat
	kindStr
	kindBin
	kindArray
	kindMap
	kindExt
)

// header is one value's type byte plus any inline value and length prefix.
type header struct {
	kind   kind
	off    int // offset of the type byte in the input
	b      bool
	i      int64
	u      uint64
	f      float64
	n      int // length for str, bin, array, map and ext payloads
	extTyp int8
}

// reader is a cursor over a MessagePack byte slice.
type reader struct {
	data []byte
	pos  int
}

func (r *reader) byte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, ErrTruncated
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *reader) bytes(n int) ([]byte, error) {
	if n < 0 || r.pos+n > len(r.data) {
		return nil, ErrTruncated
	}
	b := r.data[r.pos : r.pos+n]
	r.pos += n
	return b, nil
}

func (r *reader) uint(n int) (uint64, error) {
	b, err := r.bytes(n)
	if err != nil {
		return 0, err
	}
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v, nil
}

func (r *reader) int(n int) (int64, error) {
	u, err := r.uint(n)
	if err != nil {
		return 0, err
	}
	// Sign-extend from n bytes.
	shift := uint(64 - 8*n)
	return int64(u<<shift) >> shift, nil
}

func (r *reader) float(n int) (float64, error) {
	u, err := r.uint(n)
	if err != nil {
		return 0, err
	}
	if n == 4 {
		return float64(math.Float32frombits(uint32(u))), nil
	}
	return math.Float64frombits(u), nil
}

// nextHeader consumes one type byte and its length prefix, if any.
func (r *reader) nextHeader() (header, error) {
	off := r.pos
	b, err := r.byte()
	if err != nil {
		return header{}, err
	}
	h := header{off: off}
	switch {
	case b == 0xc0:
		h.kind = kindNil
	case b == 0xc2:
		h.kind = kindBool
	case b == 0xc3:
		h.kind = kindBool
		h.b = true
	case b == 0xc1:
		return header{}, ErrNeverUsed
	case b < 0x80:
		h.kind = kindUint
		h.u = uint64(b)
	case b >= 0xe0:
		h.kind = kindInt
		h.i = int64(b) - 256
	case b >= 0xa0 && b <= 0xbf:
		h.kind = kindStr
		h.n = int(b & 0x1f)
	case b >= 0x90 && b <= 0x9f:
		h.kind = kindArray
		h.n = int(b & 0x0f)
	case b >= 0x80 && b <= 0x8f:
		h.kind = kindMap
		h.n = int(b & 0x0f)
	case b == 0xcc:
		h.kind = kindUint
		h.u, err = r.uint(1)
	case b == 0xcd:
		h.kind = kindUint
		h.u, err = r.uint(2)
	case b == 0xce:
		h.kind = kindUint
		h.u, err = r.uint(4)
	case b == 0xcf:
		h.kind = kindUint
		h.u, err = r.uint(8)
	case b == 0xd0:
		h.kind = kindInt
		h.i, err = r.int(1)
	case b == 0xd1:
		h.kind = kindInt
		h.i, err = r.int(2)
	case b == 0xd2:
		h.kind = kindInt
		h.i, err = r.int(4)
	case b == 0xd3:
		h.kind = kindInt
		h.i, err = r.int(8)
	case b == 0xca:
		h.kind = kindFloat
		h.f, err = r.float(4)
	case b == 0xcb:
		h.kind = kindFloat
		h.f, err = r.float(8)
	case b == 0xd9:
		h.kind = kindStr
		h.n, err = r.uintAsInt(1)
	case b == 0xda:
		h.kind = kindStr
		h.n, err = r.uintAsInt(2)
	case b == 0xdb:
		h.kind = kindStr
		h.n, err = r.uintAsInt(4)
	case b == 0xc4:
		h.kind = kindBin
		h.n, err = r.uintAsInt(1)
	case b == 0xc5:
		h.kind = kindBin
		h.n, err = r.uintAsInt(2)
	case b == 0xc6:
		h.kind = kindBin
		h.n, err = r.uintAsInt(4)
	case b == 0xdc:
		h.kind = kindArray
		h.n, err = r.uintAsInt(2)
	case b == 0xdd:
		h.kind = kindArray
		h.n, err = r.uintAsInt(4)
	case b == 0xde:
		h.kind = kindMap
		h.n, err = r.uintAsInt(2)
	case b == 0xdf:
		h.kind = kindMap
		h.n, err = r.uintAsInt(4)
	case b == 0xd4:
		h.kind = kindExt
		h.n = 1
		h.extTyp, err = r.extType()
	case b == 0xd5:
		h.kind = kindExt
		h.n = 2
		h.extTyp, err = r.extType()
	case b == 0xd6:
		h.kind = kindExt
		h.n = 4
		h.extTyp, err = r.extType()
	case b == 0xd7:
		h.kind = kindExt
		h.n = 8
		h.extTyp, err = r.extType()
	case b == 0xd8:
		h.kind = kindExt
		h.n = 16
		h.extTyp, err = r.extType()
	case b == 0xc7:
		h.kind = kindExt
		h.n, err = r.uintAsInt(1)
		if err == nil {
			h.extTyp, err = r.extType()
		}
	case b == 0xc8:
		h.kind = kindExt
		h.n, err = r.uintAsInt(2)
		if err == nil {
			h.extTyp, err = r.extType()
		}
	case b == 0xc9:
		h.kind = kindExt
		h.n, err = r.uintAsInt(4)
		if err == nil {
			h.extTyp, err = r.extType()
		}
	default:
		return header{}, fmt.Errorf("msgpack: invalid type byte 0x%02x at offset %d", b, off)
	}
	if err != nil {
		return header{}, err
	}
	return h, nil
}

func (r *reader) uintAsInt(n int) (int, error) {
	u, err := r.uint(n)
	if err != nil {
		return 0, err
	}
	return int(u), nil
}

func (r *reader) extType() (int8, error) {
	b, err := r.byte()
	if err != nil {
		return 0, err
	}
	return int8(b), nil
}

// decodeTimestamp decodes an extension of type -1. The payload is one of
// the three spec layouts: 4 bytes (seconds), 8 bytes (30-bit nanoseconds
// plus 34-bit seconds) or 12 bytes (nanoseconds plus seconds).
func decodeTimestamp(b []byte) (time.Time, error) {
	switch len(b) {
	case 4:
		sec := binary.BigEndian.Uint32(b)
		return time.Unix(int64(sec), 0).UTC(), nil
	case 8:
		v := binary.BigEndian.Uint64(b)
		nsec := int64(v >> 34)
		sec := int64(v & 0x00000003ffffffff)
		return time.Unix(sec, nsec).UTC(), nil
	case 12:
		nsec := int64(binary.BigEndian.Uint32(b[:4]))
		sec := int64(binary.BigEndian.Uint64(b[4:]))
		return time.Unix(sec, nsec).UTC(), nil
	default:
		return time.Time{}, fmt.Errorf("msgpack: invalid timestamp length %d", len(b))
	}
}

// validString reports whether b is valid UTF-8, as the spec requires for
// str values.
func validString(b []byte) bool { return utf8.Valid(b) }
