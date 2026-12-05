package msgpack

import "fmt"

// Validate reports whether data is exactly one well-formed MessagePack
// value. Unlike Decode it accepts maps with non-string keys, and it does
// not build any values, so it is the cheapest way to check a payload.
func Validate(data []byte) error {
	r := &reader{data: data}
	if err := r.skipValue(0); err != nil {
		return err
	}
	if r.pos != len(data) {
		return fmt.Errorf("msgpack: %d trailing byte(s) after top-level value", len(data)-r.pos)
	}
	return nil
}

func (r *reader) skipValue(depth int) error {
	if depth > MaxDepth {
		return fmt.Errorf("msgpack: nesting exceeds %d levels", MaxDepth)
	}
	h, err := r.nextHeader()
	if err != nil {
		return err
	}
	switch h.kind {
	case kindStr:
		b, err := r.bytes(h.n)
		if err != nil {
			return err
		}
		if !validString(b) {
			return fmt.Errorf("msgpack: invalid UTF-8 in string at offset %d", h.off)
		}
		return nil
	case kindBin, kindExt:
		_, err := r.bytes(h.n)
		return err
	case kindArray:
		for i := 0; i < h.n; i++ {
			if err := r.skipValue(depth + 1); err != nil {
				return err
			}
		}
		return nil
	case kindMap:
		for i := 0; i < h.n; i++ {
			if err := r.skipValue(depth + 1); err != nil {
				return err
			}
			if err := r.skipValue(depth + 1); err != nil {
				return err
			}
		}
		return nil
	default:
		return nil
	}
}
