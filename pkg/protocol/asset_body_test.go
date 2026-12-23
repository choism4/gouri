package protocol_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
)

func TestAssetContentDetectionPreservesBody(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes")
	body := strings.Repeat("plain text line\n", 80)
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	scope := plugin.NewFSScope(core.FsScopeConfig{Allow: []string{filepath.Join(root, "*")}}, nil)
	handler := protocol.NewAssetHandler(scope)
	resp := handler.Handle(context.Background(), http.MethodGet, tauriConvertFileSrc(path), nil, nil)
	if resp.StatusCode != http.StatusOK || string(resp.Data) != body {
		t.Fatalf("status %d, read %d bytes, want %d", resp.StatusCode, len(resp.Data), len(body))
	}
}
