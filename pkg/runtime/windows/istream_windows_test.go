//go:build windows

package windows

import (
	"bytes"
	"errors"
	"testing"
)

// Regression: request bodies above 64 MiB were silently truncated and handed to the
// scheme handler as if complete; read errors were dropped the same way.
func TestIStreamReadAllRejectsOversizedStream(t *testing.T) {
	data := make([]byte, 100)
	for i := range data {
		data[i] = byte(i)
	}
	s := shCreateMemStream(data)
	if s == nil {
		t.Fatal("SHCreateMemStream returned nil")
	}
	defer s.Release()
	if _, err := s.ReadAll(50); !errors.Is(err, ErrStreamTooLarge) {
		t.Fatalf("ReadAll(50) on a 100-byte stream: err = %v, want ErrStreamTooLarge", err)
	}

	s2 := shCreateMemStream(data)
	defer s2.Release()
	got, err := s2.ReadAll(100)
	if err != nil {
		t.Fatalf("ReadAll(100): %v", err)
	}
	if !bytes.Equal(got, data) {
		t.Fatalf("ReadAll(100) = %v", got)
	}
}
