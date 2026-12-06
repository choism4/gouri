package ipc_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/ipc"
)

type baseMeta struct {
	CreatedAt time.Time `json:"createdAt"`
}

type dtsNode struct {
	baseMeta
	ID       string            `json:"id"`
	Label    string            `json:"label,omitempty"`
	Secret   string            `json:"-"`
	Raw      json.RawMessage   `json:"raw"`
	Bytes    []byte            `json:"bytes"`
	Tags     []string          `json:"tags"`
	Metadata map[string]int    `json:"metadata"`
	Next     *dtsNode          `json:"next,omitempty"`
	Extra    any               `json:"extra"`
	unexp    string
}

type dtsAPI struct{}

func (dtsAPI) Inspect(ctx context.Context, node dtsNode) (dtsNode, error) {
	return node, nil
}

func (dtsAPI) Add(a int, b int) int {
	return a + b
}

func (dtsAPI) Ping() string {
	return "pong"
}

func (dtsAPI) Notify(msg string) error {
	return nil
}

func TestGenerateDTSDeterministicAndComplete(t *testing.T) {
	out1, err := ipc.GenerateDTS(dtsAPI{})
	if err != nil {
		t.Fatalf("GenerateDTS failed: %v", err)
	}
	out2, err := ipc.GenerateDTS(dtsAPI{})
	if err != nil {
		t.Fatalf("GenerateDTS second call failed: %v", err)
	}
	if out1 != out2 {
		t.Fatalf("GenerateDTS output is not deterministic:\n---1---\n%s\n---2---\n%s", out1, out2)
	}

	wantSubstrings := []string{
		"export interface dtsNode {",
		"createdAt: string;",
		"id: string;",
		"label?: string;",
		"raw: unknown;",
		"bytes: Uint8Array;",
		"tags: string[];",
		"metadata: Record<string, number>;",
		"next?: dtsNode | null;",
		"extra: unknown;",
		"export interface GouriCommands {",
		`add: {`,
		`args: [number, number];`,
		`result: number;`,
		`ping: {`,
		`args: void;`,
		`result: string;`,
		`export function invoke(cmd: "add", args: [number, number]): Promise<number>;`,
		`export function invoke(cmd: "inspect", args: dtsNode): Promise<dtsNode>;`,
		`export function invoke(cmd: "notify", args: string): Promise<void>;`,
		`export function invoke(cmd: "ping"): Promise<string>;`,
		`export function invoke<T = unknown>(cmd: string, args?: unknown): Promise<T>;`,
	}
	for _, want := range wantSubstrings {
		if !strings.Contains(out1, want) {
			t.Errorf("expected generated .d.ts to contain %q\nfull output:\n%s", want, out1)
		}
	}

	// json:"-" and unexported fields must be excluded.
	if strings.Contains(out1, "Secret") || strings.Contains(out1, "unexp") {
		t.Fatalf("unexpected excluded field in .d.ts:\n%s", out1)
	}
}

func TestGenerateDTSEdgeCasesAndWriteDTS(t *testing.T) {
	emptyOut, err := ipc.GenerateDTS()
	if err != nil {
		t.Fatalf("GenerateDTS() error: %v", err)
	}
	if !strings.Contains(emptyOut, "export interface GouriCommands {") {
		t.Fatalf("unexpected empty GenerateDTS output:\n%s", emptyOut)
	}

	if _, err := ipc.GenerateDTS(123); err == nil || !strings.HasPrefix(err.Error(), ipc.ErrCodeInvalidTarget+":") {
		t.Fatalf("expected ERR_INVALID_TARGET for non-struct receiver, got %v", err)
	}

	tmpDir := t.TempDir()
	outPath := filepath.Join(tmpDir, "nested", "gouri-commands.d.ts")
	if err := ipc.WriteDTS(outPath, dtsAPI{}); err != nil {
		t.Fatalf("WriteDTS failed: %v", err)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("ReadFile(%q) failed: %v", outPath, err)
	}
	if !strings.Contains(string(data), "export interface GouriCommands {") {
		t.Fatalf("unexpected written .d.ts contents:\n%s", string(data))
	}

	if err := ipc.WriteDTS("   "); err == nil {
		t.Fatal("expected error for empty WriteDTS path")
	}
}
