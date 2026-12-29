package tauricmd

import (
	"errors"
	"fmt"
	"math"
	"runtime"

	"github.com/choism4/gouri/internal/port/serdejson"
)

// Duration is the two-field Serde representation of std::time::Duration.
// Keeping seconds separate avoids the signed nanosecond limit of time.Duration.
type Duration struct {
	Secs  uint64 `json:"secs"`
	Nanos uint32 `json:"nanos"`
}

// SystemTime is the elapsed time since the Unix epoch, as serialized by Serde.
type SystemTime struct {
	SecsSinceEpoch  uint64 `json:"secs_since_epoch"`
	NanosSinceEpoch uint32 `json:"nanos_since_epoch"`
}

func (d *Duration) UnmarshalJSON(data []byte) error {
	v, err := decodeTime(data, "Duration", "secs", "nanos")
	if err != nil {
		return err
	}
	*d = v
	return nil
}

func (t *SystemTime) UnmarshalJSON(data []byte) error {
	v, err := decodeTime(data, "SystemTime", "secs_since_epoch", "nanos_since_epoch")
	if err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		// Rust stores Windows system times as signed 100 ns ticks since 1601.
		const ticksPerSec = 10_000_000
		const maxTicks = math.MaxInt64 - 11_644_473_600*ticksPerSec
		v.Nanos -= v.Nanos % 100
		if v.Secs > maxTicks/ticksPerSec || (v.Secs == maxTicks/ticksPerSec && v.Nanos/100 > maxTicks%ticksPerSec) {
			return errors.New("overflow deserializing SystemTime")
		}
	} else if v.Secs > math.MaxInt64 {
		return errors.New("overflow deserializing SystemTime")
	}
	*t = SystemTime{SecsSinceEpoch: v.Secs, NanosSinceEpoch: v.Nanos}
	return nil
}

func decodeTime(data []byte, name, seconds, nanos string) (Duration, error) {
	var d Duration
	v, err := serdejson.Parse(data)
	if err != nil {
		return d, err
	}
	fields := []Field{{Name: seconds, Dest: &d.Secs}, {Name: nanos, Dest: &d.Nanos}}
	// Serde's time visitor accepts positional input, but reports a short
	// sequence using just the struct name, after checking earlier elements.
	if seq, ok := v.([]any); ok && len(seq) < len(fields) {
		for i, item := range seq {
			if err := fields[i].decode(item); err != nil {
				return d, err
			}
		}
		return d, fmt.Errorf("invalid length %d, expected struct %s", len(seq), name)
	}
	if err := decodeStruct(v, "struct "+name, true, fields, false); err != nil {
		return d, err
	}
	const billion = 1_000_000_000
	carry := uint64(d.Nanos / billion)
	if d.Secs > math.MaxUint64-carry {
		if name == "SystemTime" {
			name += " epoch offset"
		}
		return d, fmt.Errorf("overflow deserializing %s", name)
	}
	d.Secs += carry
	d.Nanos %= billion
	return d, nil
}
