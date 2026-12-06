package ipc_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestBinaryRegistryServeAndAssetProvider(t *testing.T) {
	reg := ipc.NewBinaryRegistry()
	var _ core.AssetProvider = reg

	// Dynamic handler reading query params.
	reg.Register("shader/lut", func(_ context.Context, query map[string]string) ([]byte, string, error) {
		size := query["size"]
		return []byte("LUT:" + size), "application/octet-stream", nil
	})

	// Static zero-copy registration with empty mimeType defaulting to octet-stream.
	rawHeader := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	reg.RegisterStatic("logo.bin", rawHeader, "")

	// Panic handler.
	reg.Register("panic", func(_ context.Context, _ map[string]string) ([]byte, string, error) {
		panic("binary panic")
	})

	// Error handler.
	reg.Register("fail", func(_ context.Context, _ map[string]string) ([]byte, string, error) {
		return nil, "", errors.New("stream closed")
	})

	names := reg.Names()
	wantNames := []string{"fail", "logo.bin", "panic", "shader/lut"}
	if strings.Join(names, ",") != strings.Join(wantNames, ",") {
		t.Fatalf("Names() = %v, want %v", names, wantNames)
	}

	t.Run("zero-copy static buffer", func(t *testing.T) {
		got, mime, err := reg.Serve(context.Background(), "logo.bin", nil)
		if err != nil {
			t.Fatalf("Serve error: %v", err)
		}
		if mime != "application/octet-stream" {
			t.Fatalf("mimeType = %q, want application/octet-stream", mime)
		}
		if !bytes.Equal(got, rawHeader) {
			t.Fatalf("data mismatch: %x vs %x", got, rawHeader)
		}
		if &got[0] != &rawHeader[0] {
			t.Fatal("expected zero-copy slice sharing the same backing array")
		}
	})

	t.Run("ServeAsset path and URL variations", func(t *testing.T) {
		paths := []string{
			"/binary/shader/lut?size=64",
			"binary/shader/lut?size=64",
			"shader/lut?size=64",
			"gouri://localhost/binary/shader/lut?size=64",
			"gouri://binary/shader/lut?size=64",
		}
		for _, p := range paths {
			got, mime, err := reg.ServeAsset(p)
			if err != nil {
				t.Fatalf("ServeAsset(%q) failed: %v", p, err)
			}
			if mime != "application/octet-stream" || string(got) != "LUT:64" {
				t.Fatalf("ServeAsset(%q) = (%q, %q), want (%q, application/octet-stream)", p, got, mime, "LUT:64")
			}
		}
	})

	t.Run("error and panic handling", func(t *testing.T) {
		if _, _, err := reg.Serve(context.Background(), "missing", nil); err == nil || !strings.HasPrefix(err.Error(), ipc.ErrCodeNotFound+":") {
			t.Fatalf("expected ERR_NOT_FOUND, got %v", err)
		}
		if _, _, err := reg.Serve(context.Background(), "", nil); err == nil || !strings.HasPrefix(err.Error(), ipc.ErrCodeInvalidArgs+":") {
			t.Fatalf("expected ERR_INVALID_ARGS, got %v", err)
		}
		if _, _, err := reg.Serve(context.Background(), "fail", nil); err == nil || err.Error() != "stream closed" {
			t.Fatalf("expected stream closed error, got %v", err)
		}
		if _, _, err := reg.Serve(context.Background(), "panic", nil); err == nil || !strings.HasPrefix(err.Error(), ipc.ErrCodeHandlerPanic+":") {
			t.Fatalf("expected ERR_HANDLER_PANIC, got %v", err)
		}
	})

	t.Run("unregister", func(t *testing.T) {
		reg.Unregister("logo.bin")
		if reg.Has("logo.bin") {
			t.Fatal("expected logo.bin to be unregistered")
		}
	})
}

func TestBinaryRegistryLargeBufferFidelity(t *testing.T) {
	const bufSize = 8 * 1024 * 1024 // 8 MiB
	payload := make([]byte, bufSize)
	for i := range payload {
		payload[i] = byte((i*31 + 7) & 0xff)
	}

	reg := ipc.NewBinaryRegistry()
	reg.RegisterStatic("frame/8mb.rgba", payload, "application/octet-stream")

	got, mime, err := reg.ServeAsset("/binary/frame/8mb.rgba")
	if err != nil {
		t.Fatalf("ServeAsset failed: %v", err)
	}
	if mime != "application/octet-stream" {
		t.Fatalf("mime = %q", mime)
	}
	if len(got) != bufSize {
		t.Fatalf("len = %d, want %d", len(got), bufSize)
	}
	if &got[0] != &payload[0] {
		t.Fatal("expected zero-copy backing array for 8 MiB payload")
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("8 MiB binary payload byte fidelity check failed")
	}
}

func TestBinaryRegistryConcurrent(t *testing.T) {
	reg := ipc.NewBinaryRegistry()
	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			name := fmt.Sprintf("buf_%d", idx%6)
			reg.RegisterStatic(name, []byte{byte(idx)}, "application/octet-stream")
			_, _, _ = reg.ServeAsset("/binary/" + name)
			_ = reg.Names()
			_ = reg.Has(name)
			if idx%4 == 0 {
				reg.Unregister(name)
			}
		}(i)
	}
	wg.Wait()
}

func BenchmarkBinaryRegistryServe8MB(b *testing.B) {
	payload := make([]byte, 8*1024*1024)
	reg := ipc.NewBinaryRegistry()
	reg.RegisterStatic("frame.rgba", payload, "application/octet-stream")

	b.SetBytes(int64(len(payload)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, _, err := reg.ServeAsset("/binary/frame.rgba")
		if err != nil || len(got) != len(payload) {
			b.Fatalf("unexpected result: len=%d err=%v", len(got), err)
		}
	}
}
