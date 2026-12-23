package plugin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

func TestFSPluginExtendedCommands(t *testing.T) {
	dir := t.TempDir()
	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	p := NewFSPlugin(WithFSAllowedDirs(dir))
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter: %v", err)
	}

	fileA := filepath.Join(dir, "sample.bin")
	fileB := filepath.Join(dir, "renamed.bin")
	content := []byte{0x00, 0x01, 0x02, 0x41, 0x42, 0x43, 0xff}

	call := func(cmd string, args any) any {
		t.Helper()
		rawArgs, _ := json.Marshal(args)
		rawReq, _ := json.Marshal(map[string]any{"id": "1", "cmd": cmd, "args": json.RawMessage(rawArgs)})
		resp := r.HandleRaw(context.Background(), rawReq)
		if !resp.OK {
			t.Fatalf("%s failed: %s", cmd, resp.Error)
		}
		return resp.Data
	}

	call(CmdFSWriteFile, map[string]any{
		"path":       fileA,
		"dataBase64": base64.StdEncoding.EncodeToString(content),
	})

	readData := call(CmdFSReadFile, map[string]any{"path": fileA}).(map[string]string)
	gotBytes, err := base64.StdEncoding.DecodeString(readData[ipc.BinaryResponseKey])
	if err != nil || !bytes.Equal(gotBytes, content) {
		t.Fatalf("readFile mismatch: got %v, err=%v", gotBytes, err)
	}

	info := call(CmdFSStat, map[string]any{"path": fileA}).(FSFileInfo)
	if !info.IsFile || info.Size != int64(len(content)) {
		t.Fatalf("unexpected stat: %+v", info)
	}

	call(CmdFSRename, map[string]any{"oldPath": fileA, "newPath": fileB})
	if _, err := os.Stat(fileA); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be moved", fileA)
	}

	linfo := call(CmdFSLstat, map[string]any{"path": fileB}).(FSFileInfo)
	if !linfo.IsFile || linfo.Size != int64(len(content)) {
		t.Fatalf("unexpected lstat: %+v", linfo)
	}

	rid := call(CmdFSOpen, map[string]any{"path": fileB, "read": true}).(uint64)
	finfo := call(CmdFSFstat, map[string]any{"rid": rid}).(FSFileInfo)
	if finfo.Size != int64(len(content)) {
		t.Fatalf("unexpected fstat size: %d", finfo.Size)
	}
	pos := call(CmdFSSeek, map[string]any{"rid": rid, "offset": 3, "whence": 0}).(int64)
	if pos != 3 {
		t.Fatalf("expected seek pos 3, got %d", pos)
	}
	chunk := call(CmdFSRead, map[string]any{"rid": rid, "len": 3}).(map[string]any)
	chunkBytes, _ := base64.StdEncoding.DecodeString(chunk["bytesBase64"].(string))
	if string(chunkBytes) != "ABC" {
		t.Fatalf("expected ABC, got %q", string(chunkBytes))
	}
	call(CmdFSClose, map[string]any{"rid": rid})
}
