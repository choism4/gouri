package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestDebCompressionLevels(t *testing.T) {
	if k, l, x, e := debCompression(nil); e != nil || k != "gzip" || l != 6 || x != ".gz" {
		t.Fatalf("default compression = %s %d %q %v", k, l, x, e)
	}
	for _, tc := range []struct {
		kind             string
		configured, want int
	}{
		{"gzip", 0, 0}, {"gzip", 33, 9}, {"zstd", -300000, -131072}, {"zstd", 28, 22},
		{"xz", 10, 9}, {"bzip2", 0, 1}, {"zstd", -2, -2},
	} {
		n := tc.configured
		k, l, _, err := debCompression(&core.DebCompression{Type: tc.kind, Level: &n})
		if err != nil || k != tc.kind || l != tc.want || n != tc.configured {
			t.Errorf("%s(%d) => %s(%d) %v", tc.kind, tc.configured, k, l, err)
		}
	}
	if n, e := strconv.Atoi("4294967295"); e == nil {
		if _, l, _, err := debCompression(&core.DebCompression{Type: "xz", Level: &n}); err != nil || l != 0 {
			t.Errorf("wrapped xz level => %d, %v", l, err)
		}
	}
}

func TestDebCompressionArchives(t *testing.T) {
	dir, app := newInstallerFixture(t, "demo-app", "libx.so")
	n := 1
	for _, tc := range []struct {
		kind, ext string
		level     *int
	}{
		{"gzip", ".gz", &n}, {"none", "", nil}, {"xz", ".xz", &n}, {"zstd", ".zst", &n}, {"bzip2", ".bz2", &n},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			cfg := installerTestConfig()
			cfg.Bundle.Linux.Deb.Compression = &core.DebCompression{Type: tc.kind, Level: tc.level}
			external := tc.kind != "none" && tc.kind != "gzip"
			_, toolErr := exec.LookPath(tc.kind)
			deb, err := buildDeb(dir, t.TempDir(), cfg, app, "amd64")
			if external && toolErr != nil {
				if err == nil || !bytes.Contains([]byte(err.Error()), []byte("bundle.linux.deb.compression")) {
					t.Fatalf("missing compressor: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(deb)
			if err != nil {
				t.Fatal(err)
			}
			members := readAr(t, raw)
			if len(members) != 3 {
				t.Fatalf("%d members", len(members))
			}
			for i, name := range []string{"control.tar", "data.tar"} {
				m := members[i+1]
				if m.name != name+tc.ext {
					t.Fatalf("member %q, want %q", m.name, name+tc.ext)
				}
				var stream io.Reader = bytes.NewReader(m.data)
				if external {
					cmd := exec.Command(tc.kind, "-dc")
					cmd.Stdin = stream
					plain, err := cmd.Output()
					if err != nil {
						t.Fatal(err)
					}
					stream = bytes.NewReader(plain)
				} else if tc.kind == "gzip" {
					gz, err := gzip.NewReader(stream)
					if err != nil {
						t.Fatal(err)
					}
					defer gz.Close()
					stream = gz
				}
				tr := tar.NewReader(stream)
				var regular bool
				for {
					h, err := tr.Next()
					if errors.Is(err, io.EOF) {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
					if h.Typeflag == tar.TypeReg && h.Size > 0 {
						regular = true
					}
				}
				if !regular {
					t.Fatalf("empty %s", name)
				}
			}
		})
	}
}
