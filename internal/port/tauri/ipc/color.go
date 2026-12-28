package ipc

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Color is the serialized channel order of tauri_utils::config::Color.
type Color [4]byte

func decodeColor(v any, dst *Color, hint string) error {
	format := tauriutils.CurrentColor
	switch hint {
	case "ColorTuple":
		format = tauriutils.TupleColor
	case "ColorRadix":
		format = tauriutils.RadixColor
	}
	return DecodeColor(v, dst, format)
}

// DecodeColor is shared by native window commands and generated
// arguments. Serde buffers an untagged color before visiting its bytes.
func DecodeColor(v any, dst *Color, format tauriutils.ColorFormat) error {
	if format == tauriutils.TupleColor {
		// The original tuple reads u8 values without first buffering
		// their content. This also keeps legacy float diagnostics.
		items, ok := v.([]any)
		if !ok {
			return InvalidType(v, "tuple struct Color")
		}
		var next Color
		for i := range next {
			if i >= len(items) {
				return fmt.Errorf("invalid length %d, expected tuple struct Color with 4 elements", i)
			}
			if err := DecodeValue(items[i], &next[i]); err != nil {
				return err
			}
		}
		if len(items) > len(next) {
			return fmt.Errorf("invalid length %d, expected fewer elements in array", len(items))
		}
		*dst = next
		return nil
	}
	// InnerColor is untagged. Its variants visit Serde's buffered Content.
	raw, err := serdejson.BufferContent(v)
	if err != nil {
		return err
	}
	c, err := format.Decode(raw)
	if err != nil {
		return err
	}
	*dst = Color{c.R, c.G, c.B, c.A}
	return nil
}

func (c *Color) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return decodeColor(v, c, "")
}
