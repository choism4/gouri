package core

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// DebCompression is the tagged compression setting in Tauri 2.13.
// An omitted setting uses gzip level 6. A compressed variant needs
// an explicit level, including when the requested level is zero.
type DebCompression RpmCompression

// Validate checks the source integer widths before the bundler clamps
// a level to the compressor's supported range.
func (c DebCompression) Validate() error {
	const field = "bundle.linux.deb.compression"
	switch c.Type {
	case RpmCompressionNone:
		if c.Level != nil {
			return fmt.Errorf("%s: none takes no level", field)
		}
		return nil
	case RpmCompressionGzip, RpmCompressionXz, RpmCompressionBzip2, RpmCompressionZstd:
	default:
		return fmt.Errorf("%s.type %q is invalid (gzip, zstd, xz, bzip2 or none)", field, c.Type)
	}
	if c.Level == nil {
		return fmt.Errorf("%s.level is required for %s", field, c.Type)
	}
	n := int64(*c.Level)
	if c.Type == RpmCompressionZstd {
		if n < -1<<31 || n >= 1<<31 {
			return fmt.Errorf("%s.level must fit in a signed 32-bit integer", field)
		}
	} else if n < 0 || n >= 1<<32 {
		return fmt.Errorf("%s.level must fit in an unsigned 32-bit integer", field)
	}
	return nil
}

// UnmarshalJSON checks the selected variant before a migrated project
// can silently lose an invalid setting.
func (c *DebCompression) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return fmt.Errorf("bundle.linux.deb.compression: %w", err)
	}
	var decoded DebCompression
	for key, value := range fields {
		switch key {
		case "type":
			if err := json.Unmarshal(value, &decoded.Type); err != nil {
				return fmt.Errorf("bundle.linux.deb.compression.type: %w", err)
			}
		case "level":
			if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				return fmt.Errorf("bundle.linux.deb.compression.level must be an integer")
			}
			if err := json.Unmarshal(value, &decoded.Level); err != nil {
				return fmt.Errorf("bundle.linux.deb.compression.level: %w", err)
			}
		default:
			return fmt.Errorf("bundle.linux.deb.compression: unknown field %q", key)
		}
	}
	if err := decoded.Validate(); err != nil {
		return err
	}
	*c = decoded
	return nil
}
