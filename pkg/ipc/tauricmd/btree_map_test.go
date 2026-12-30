package tauricmd

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBTreeMapKeys(t *testing.T) {
	input := json.RawMessage(`{"items":{"-1":"end","-8":"middle","-21":"start","10":"ten","2":"two"},"overflow":{"-32769":""},"wide":{"-170141183460469231731687303715884105728":[],"-1":[3],"170141183460469231731687303715884105727":[1,2]}}`)
	args := NewArgs("inspect", input)
	var items BTreeMap[int, string]
	if err := args.Decode("items", "i16:", &items); err != nil {
		t.Fatal(err)
	}
	if b, err := json.Marshal(items); err != nil || string(b) != `{"-21":"start","-8":"middle","-1":"end","2":"two","10":"ten"}` {
		t.Fatal(string(b), err)
	}
	if err := args.Decode("overflow", "i16:", &items); err == nil || !strings.Contains(err.Error(), "i16") {
		t.Fatal(err)
	}
	var wide BTreeMap[Int128, []uint]
	if err := args.Decode("wide", "u16", &wide); err != nil {
		t.Fatal(err)
	}
	if b, err := json.Marshal(wide); err != nil || string(b) != `{"-170141183460469231731687303715884105728":[],"-1":[3],"170141183460469231731687303715884105727":[1,2]}` {
		t.Fatal(string(b), err)
	}
	var nilMap BTreeMap[uint, string]
	if b, err := json.Marshal(nilMap); err != nil || string(b) != "{}" {
		t.Fatal(string(b), err)
	}
}

func TestBTreeMapPaths(t *testing.T) {
	args := NewArgs("inspect", json.RawMessage(`{"paths":{"a-":"dash","a/z":"z","a//z":"last","a/b":"b","a/../b":"parent","a":"root"}}`)).WithPreserveOrder(true)
	var paths BTreeMap[PathBuf, string]
	if err := args.Decode("paths", "PathBuf:", &paths); err != nil {
		t.Fatal(err)
	}
	if b, err := json.Marshal(paths); err != nil || string(b) != `{"a":"root","a/../b":"parent","a/b":"b","a/z":"last","a-":"dash"}` {
		t.Fatal(string(b), err)
	}
	paths["a/z/."] = "duplicate"
	if _, err := json.Marshal(paths); err == nil {
		t.Fatal("sent ambiguous paths")
	}
}

func TestBTreeMapNestedOrder(t *testing.T) {
	ordered := IndexMap[string, string]{}
	ordered.Insert("z", "first")
	ordered.Insert("a", "second")
	rows := BTreeMap[int, IndexMap[string, string]]{-1: {}, -8: ordered}
	if b, err := json.Marshal(rows); err != nil || string(b) != `{"-8":{"z":"first","a":"second"},"-1":{}}` {
		t.Fatal(string(b), err)
	}
}
