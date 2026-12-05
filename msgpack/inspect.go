package msgpack

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// Inspect writes a typed, line-per-value dump of one MessagePack value,
// with the byte offset of every value. It is the way to look at payloads
// Decode cannot represent as JSON, such as maps with integer keys.
//
// Example output:
//
//	000000 map(1)
//	  000001 str "a"
//	  000003 int 1
func Inspect(w io.Writer, data []byte) error {
	r := &reader{data: data}
	if err := r.inspectValue(w, 0, 0); err != nil {
		return err
	}
	if r.pos != len(data) {
		return fmt.Errorf("msgpack: %d trailing byte(s) after top-level value", len(data)-r.pos)
	}
	return nil
}

func (r *reader) inspectValue(w io.Writer, depth int, indent int) error {
	if depth > MaxDepth {
		return fmt.Errorf("msgpack: nesting exceeds %d levels", MaxDepth)
	}
	h, err := r.nextHeader()
	if err != nil {
		return err
	}
	pad := strings.Repeat("  ", indent)
	off := fmt.Sprintf("%06x", h.off)
	switch h.kind {
	case kindNil:
		fmt.Fprintf(w, "%s%s nil\n", pad, off)
	case kindBool:
		fmt.Fprintf(w, "%s%s bool %v\n", pad, off, h.b)
	case kindInt:
		fmt.Fprintf(w, "%s%s int %d\n", pad, off, h.i)
	case kindUint:
		fmt.Fprintf(w, "%s%s uint %d\n", pad, off, h.u)
	case kindFloat:
		fmt.Fprintf(w, "%s%s float %v\n", pad, off, h.f)
	case kindStr:
		b, err := r.bytes(h.n)
		if err != nil {
			return err
		}
		if !validString(b) {
			return fmt.Errorf("msgpack: invalid UTF-8 in string at offset %d", h.off)
		}
		fmt.Fprintf(w, "%s%s str %q\n", pad, off, string(b))
	case kindBin:
		b, err := r.bytes(h.n)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "%s%s bin(%d) %x\n", pad, off, h.n, b)
	case kindArray:
		fmt.Fprintf(w, "%s%s array(%d)\n", pad, off, h.n)
		for i := 0; i < h.n; i++ {
			if err := r.inspectValue(w, depth+1, indent+1); err != nil {
				return err
			}
		}
	case kindMap:
		fmt.Fprintf(w, "%s%s map(%d)\n", pad, off, h.n)
		for i := 0; i < h.n; i++ {
			if err := r.inspectValue(w, depth+1, indent+1); err != nil {
				return err
			}
			if err := r.inspectValue(w, depth+1, indent+1); err != nil {
				return err
			}
		}
	case kindExt:
		b, err := r.bytes(h.n)
		if err != nil {
			return err
		}
		if h.extTyp == -1 {
			t, err := decodeTimestamp(b)
			if err != nil {
				return err
			}
			fmt.Fprintf(w, "%s%s timestamp %s\n", pad, off, t.Format(time.RFC3339Nano))
			return nil
		}
		fmt.Fprintf(w, "%s%s ext(%d, %d bytes) %x\n", pad, off, h.extTyp, h.n, b)
	}
	return nil
}
