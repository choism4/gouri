package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

func defaultCache() string {
	if d := os.Getenv("PORTLEDGER_CACHE"); d != "" {
		return d
	}
	d, err := os.UserCacheDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "gouri-portledger")
}

// fetchCrate returns the unpacked source of a published crate. The archive is
// cached and its checksum verified on every use.
func fetchCrate(cache string, c crateSpec) (string, error) {
	name := c.Name + "-" + c.Version
	archive := filepath.Join(cache, name+".crate")
	b, err := os.ReadFile(archive)
	if err != nil || !sumOK(b, c.SHA256) {
		if b, err = download("https://static.crates.io/crates/" + c.Name + "/" + name + ".crate"); err != nil {
			return "", err
		}
		if !sumOK(b, c.SHA256) {
			return "", fmt.Errorf("%s: downloaded archive does not match the pinned sha256", name)
		}
		if err := os.MkdirAll(cache, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(archive, b, 0o644); err != nil {
			return "", err
		}
	}
	dir := filepath.Join(cache, "src-"+c.SHA256[:16])
	if _, err := os.Stat(filepath.Join(dir, name, "src", "lib.rs")); err == nil {
		return filepath.Join(dir, name), nil
	}
	return filepath.Join(dir, name), untar(b, dir)
}

func sumOK(b []byte, want string) bool {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]) == want
}

func download(url string) ([]byte, error) {
	client := &http.Client{Timeout: 60 * time.Second}
	var last error
	for try := 0; try < 3; try++ {
		if try > 0 {
			time.Sleep(time.Duration(try) * 2 * time.Second)
		}
		resp, err := client.Get(url)
		if err != nil {
			last = err
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		resp.Body.Close()
		if err == nil && resp.StatusCode == http.StatusOK {
			return b, nil
		}
		last = fmt.Errorf("%s: %s %v", url, resp.Status, err)
	}
	return nil, last
}

func untar(b []byte, dir string) error {
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || !strings.HasSuffix(h.Name, ".rs") {
			continue
		}
		clean := path.Clean(h.Name)
		if !filepath.IsLocal(filepath.FromSlash(clean)) {
			return fmt.Errorf("unsafe path in archive: %q", h.Name)
		}
		p := filepath.Join(dir, filepath.FromSlash(clean))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return err
		}
	}
}
