package msgpack

import (
	"encoding/base64"
	"fmt"
	"time"
)

// Decode parses exactly one top-level MessagePack value. Trailing bytes
// after the value are an error, as is a map with a non-string key (use
// Inspect for those).
func Decode(data []byte) (any, error) {
	r := &reader{data: data}
	v, err := r.decodeValue(0)
	if err != nil {
		return nil, err
	}
	if r.pos != len(data) {
		return nil, fmt.Errorf("msgpack: %d trailing byte(s) after top-level value", len(data)-r.pos)
	}
	return v, nil
}

func (r *reader) decodeValue(depth int) (any, error) {
	if depth > MaxDepth {
		return nil, fmt.Errorf("msgpack: nesting exceeds %d levels", MaxDepth)
	}
	h, err := r.nextHeader()
	if err != nil {
		return nil, err
	}
	switch h.kind {
	case kindNil:
		return nil, nil
	case kindBool:
		return h.b, nil
	case kindInt:
		return h.i, nil
	case kindUint:
		return h.u, nil
	case kindFloat:
		return h.f, nil
	case kindStr:
		b, err := r.bytes(h.n)
		if err != nil {
			return nil, err
		}
		if !validString(b) {
			return nil, fmt.Errorf("msgpack: invalid UTF-8 in string at offset %d", h.off)
		}
		return string(b), nil
	case kindBin:
		b, err := r.bytes(h.n)
		if err != nil {
			return nil, err
		}
		cp := make([]byte, len(b))
		copy(cp, b)
		return cp, nil
	case kindArray:
		arr := make([]any, 0, h.n)
		for i := 0; i < h.n; i++ {
			v, err := r.decodeValue(depth + 1)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		return arr, nil
	case kindMap:
		m := make(map[string]any, h.n)
		for i := 0; i < h.n; i++ {
			k, err := r.decodeValue(depth + 1)
			if err != nil {
				return nil, err
			}
			v, err := r.decodeValue(depth + 1)
			if err != nil {
				return nil, err
			}
			ks, ok := k.(string)
			if !ok {
				return nil, fmt.Errorf("msgpack: non-string map key (%T) at offset %d cannot be represented as JSON — use inspect", k, h.off)
			}
			m[ks] = v
		}
		return m, nil
	case kindExt:
		b, err := r.bytes(h.n)
		if err != nil {
			return nil, err
		}
		if h.extTyp == -1 {
			t, err := decodeTimestamp(b)
			if err != nil {
				return nil, err
			}
			return t, nil
		}
		cp := make([]byte, len(b))
		copy(cp, b)
		return Ext{Type: h.extTyp, Data: cp}, nil
	}
	return nil, fmt.Errorf("msgpack: unknown kind %d", h.kind)
}

// ToJSONValue converts a Decode result into a value encoding/json can
// render losslessly, using the same object forms Encode accepts:
//
//	{"$timestamp": "<RFC 3339>"}  for time.Time
//	{"$ext": <type>, "data": "<base64>"}  for Ext
//	{"$bin": "<base64>"}  for []byte
func ToJSONValue(v any) any {
	switch t := v.(type) {
	case time.Time:
		return map[string]any{"$timestamp": t.Format(time.RFC3339Nano)}
	case Ext:
		return map[string]any{"$ext": int(t.Type), "data": base64.StdEncoding.EncodeToString(t.Data)}
	case []byte:
		return map[string]any{"$bin": base64.StdEncoding.EncodeToString(t)}
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = ToJSONValue(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = ToJSONValue(e)
		}
		return out
	default:
		return v
	}
}
