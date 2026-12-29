package tauricmd

import (
	"fmt"
	"runtime"

	"github.com/choism4/gouri/internal/port/tauri/event"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/pkg/ipc"
)

// Pixel is the set of component types supported by the dpi crate.
type Pixel interface {
	int8 | int16 | int32 | uint8 | uint16 | uint32 | float32 | float64
}

// LogicalPosition and PhysicalPosition retain the explicit pixel width
// in the Rust command, including when the argument is a positional pair.
type LogicalPosition[P Pixel] struct {
	X P `json:"x"`
	Y P `json:"y"`
}

type PhysicalPosition[P Pixel] struct {
	X P `json:"x"`
	Y P `json:"y"`
}

type LogicalSize[P Pixel] struct {
	Width  P `json:"width"`
	Height P `json:"height"`
}

type PhysicalSize[P Pixel] struct {
	Width  P `json:"width"`
	Height P `json:"height"`
}

// Size, Position and PixelUnit are externally tagged enums. Set exactly
// one field in a response. A pointer to zero is a supplied value.
type Size struct {
	Physical *PhysicalSize[uint32]
	Logical  *LogicalSize[float64]
}

type Position struct {
	Physical *PhysicalPosition[int32]
	Logical  *LogicalPosition[float64]
}

type PixelUnit struct {
	Physical *int32
	Logical  *float64
}

// WindowSizeConstraints uses null for each absent dimension.
type WindowSizeConstraints struct {
	MinWidth  *PixelUnit `json:"minWidth"`
	MinHeight *PixelUnit `json:"minHeight"`
	MaxWidth  *PixelUnit `json:"maxWidth"`
	MaxHeight *PixelUnit `json:"maxHeight"`
}

// EventTarget is the same tagged target as in listen and emit_to.
type EventTarget = event.EventTarget

// Color is the RGBA tuple returned by tauri::window::Color.
type Color = port.Color

// BaseDirectory is the u16 discriminant that the path plugin accepts.
type BaseDirectory uint16

func (b *BaseDirectory) UnmarshalJSON(data []byte) error { return Unmarshal(data, b) }
func (b *BaseDirectory) UnmarshalTauriValue(input Value) error {
	var dir uint16
	if err := port.DecodeValue(input.Value, &dir); err != nil {
		return err
	}
	if err := path.BaseDirectory(dir).Validate(runtime.GOOS); err != nil {
		return err
	}
	*b = BaseDirectory(dir)
	return nil
}

func decodeDPI[P, L any](name string, input Value, physical **P, logical **L) error {
	v, err := (Enum{Name: name}).DecodeValue(input, Variant{Name: "Physical"}, Variant{Name: "Logical"})
	if err != nil {
		return err
	}
	// The tag selects a required newtype payload, not an Option.
	if v.Name == "Physical" {
		var p P
		if err := v.Newtype(Field{Dest: &p}); err != nil {
			return err
		}
		*physical, *logical = &p, nil
	} else {
		var l L
		if err := v.Newtype(Field{Dest: &l}); err != nil {
			return err
		}
		*physical, *logical = nil, &l
	}
	return nil
}

func encodeDPI[P, L any](name string, physical *P, logical *L) ([]byte, error) {
	if (physical == nil) == (logical == nil) {
		return nil, fmt.Errorf("%s requires exactly one of Physical or Logical", name)
	}
	if physical != nil {
		return ipc.MarshalTauriJSON(struct{ Physical P }{*physical})
	}
	return ipc.MarshalTauriJSON(struct{ Logical L }{*logical})
}

func (s *Size) UnmarshalJSON(data []byte) error      { return Unmarshal(data, s) }
func (p *Position) UnmarshalJSON(data []byte) error  { return Unmarshal(data, p) }
func (u *PixelUnit) UnmarshalJSON(data []byte) error { return Unmarshal(data, u) }

func (s *Size) UnmarshalTauriValue(input Value) error {
	return decodeDPI("Size", input, &s.Physical, &s.Logical)
}
func (p *Position) UnmarshalTauriValue(input Value) error {
	return decodeDPI("Position", input, &p.Physical, &p.Logical)
}
func (u *PixelUnit) UnmarshalTauriValue(input Value) error {
	return decodeDPI("PixelUnit", input, &u.Physical, &u.Logical)
}

func (s Size) MarshalJSON() ([]byte, error)     { return encodeDPI("Size", s.Physical, s.Logical) }
func (p Position) MarshalJSON() ([]byte, error) { return encodeDPI("Position", p.Physical, p.Logical) }
func (u PixelUnit) MarshalJSON() ([]byte, error) {
	return encodeDPI("PixelUnit", u.Physical, u.Logical)
}
