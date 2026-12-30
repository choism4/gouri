package tauricmd

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestHashSetAndIndexSet(t *testing.T) {
	args := NewArgs("inspect", json.RawMessage(`{"ids":[3,3,7,3,4],"invalid":[2,2,256],"zero":[1,1,0],"tags":["한","글","한","z"],"nested":[[false,true,false],[true,true]],"plain":[1,1,2],"other":false}`))
	var ids HashSet[uint]
	if err := args.Decode("ids", "u8", &ids); err != nil || !slices.Equal(ids, []uint{3, 7, 4}) {
		t.Fatal(ids, err)
	}
	if err := args.Decode("invalid", "u8", &ids); err == nil || !strings.HasSuffix(err.Error(), "expected u8") || !slices.Equal(ids, []uint{3, 7, 4}) {
		t.Fatal(ids, err)
	}
	if err := args.Decode("zero", "NonZeroU8", &ids); err == nil || !strings.Contains(err.Error(), "nonzero u8") {
		t.Fatal(ids, err)
	}
	var tags IndexSet[string]
	if err := args.Decode("tags", "char", &tags); err != nil || !slices.Equal(tags, []string{"한", "글", "z"}) {
		t.Fatal(tags, err)
	}
	var nested []IndexSet[bool]
	if err := args.Decode("nested", "", &nested); err != nil || len(nested) != 2 || !slices.Equal(nested[0], []bool{false, true}) || !slices.Equal(nested[1], []bool{true}) {
		t.Fatal(nested, err)
	}
	var plain []uint
	if err := args.Decode("plain", "u16", &plain); err != nil || !slices.Equal(plain, []uint{1, 1, 2}) {
		t.Fatal(plain, err)
	}
	if err := args.Decode("other", "", &tags); err == nil || !strings.HasSuffix(err.Error(), "expected a set") {
		t.Fatal(err)
	}
	if err := args.Decode("other", "", &ids); err == nil || !strings.HasSuffix(err.Error(), "expected a sequence") {
		t.Fatal(err)
	}
}

func TestIndexSetAddress(t *testing.T) {
	args := NewArgs("inspect", json.RawMessage(`{"ip":["::1","0:0:0:0:0:0:0:1","127.0.0.1"],"socket":["[::1]:8","[0:0:0:0:0:0:0:1]:8"]}`))
	var ip IndexSet[IPAddress]
	var ports HashSet[SocketAddress]
	if err := args.Decode("ip", "IpAddr", &ip); err != nil || len(ip) != 2 || ip[0].String() != "::1" {
		t.Fatal(ip, err)
	}
	if err := args.Decode("socket", "SocketAddr", &ports); err != nil || len(ports) != 1 || ports[0].String() != "[::1]:8" {
		t.Fatal(ports, err)
	}
	if data, err := json.Marshal(ip); err != nil || string(data) != `["::1","127.0.0.1"]` {
		t.Fatal(string(data), err)
	}
}

func TestSetReplies(t *testing.T) {
	data := []byte{255, 1, 255, 3}
	for _, tc := range []struct {
		v    any
		want string
	}{
		{HashSet[byte](data), "[255,1,3]"},
		{IndexSet[byte](data), "[255,1,3]"},
		{HashSet[int](nil), "[]"},
		{IndexSet[bool](nil), "[]"},
		{IndexSet[string]{"c", "a", "b", "c", "a"}, `["c","a","b"]`},
		{IndexSet[int64]{-1, 7, -1, 10}, "[-1,7,10]"},
		{HashSet[bool]{true, false, true}, "[true,false]"},
	} {
		if got, err := json.Marshal(tc.v); err != nil || string(got) != tc.want {
			t.Errorf("%T: %s %v", tc.v, got, err)
		}
	}
	if !slices.Equal(data, []byte{255, 1, 255, 3}) {
		t.Fatal("reply changed the caller's slice")
	}
}

func TestPathSets(t *testing.T) {
	args := NewArgs("inspect", json.RawMessage(`{"values":["z/file","z//file","a-","a/z","a/","a","a/.hidden","a/../b","a/./z","./a"]}`))
	var index IndexSet[PathBuf]
	var hash HashSet[PathBuf]
	var tree BTreeSet[PathBuf]
	if err := args.Decode("values", "PathBuf", &index); err != nil {
		t.Fatal(err)
	}
	if err := args.Decode("values", "PathBuf", &hash); err != nil {
		t.Fatal(err)
	}
	if err := args.Decode("values", "PathBuf", &tree); err != nil {
		t.Fatal(err)
	}
	first := []PathBuf{"z/file", "a-", "a/z", "a/", "a/.hidden", "a/../b", "./a"}
	if !slices.Equal(index, first) || !slices.Equal(hash, first) {
		t.Fatal(index, hash)
	}
	if !slices.Equal(tree, []PathBuf{"./a", "a/", "a/../b", "a/.hidden", "a/z", "a-", "z/file"}) {
		t.Fatal(tree)
	}
	names := IndexSet[PathBuf]{"b/", "b", "a", "a/./", "a"}
	got, err := json.Marshal(names)
	if err != nil || string(got) != `["b/","a"]` || names[1] != "b" {
		t.Fatal(string(got), names, err)
	}
	if got, err = json.Marshal(BTreeSet[PathBuf](names)); err != nil || string(got) != `["a","b/"]` {
		t.Fatal(string(got), err)
	}
}
