package ipc_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type customTextTag struct {
	raw string
}

func (c customTextTag) MarshalText() ([]byte, error) {
	return []byte("tag:" + c.raw), nil
}

type customJSONObj struct {
	Items []string
}

func (c customJSONObj) MarshalJSON() ([]byte, error) {
	return []byte(`{"custom":"preserved"}`), nil
}

func TestNormalizeNilSlices(t *testing.T) {
	t.Run("top-level nil slice serializes as []", func(t *testing.T) {
		var items []string
		norm := ipc.NormalizeNilSlices(items)
		b, err := json.Marshal(norm)
		if err != nil {
			t.Fatalf("json.Marshal failed: %v", err)
		}
		if string(b) != "[]" {
			t.Fatalf("got %s, want []", b)
		}
	})

	t.Run("nested struct nil slices serialize as [] and Option<Vec<T>> nil pointer stays null", func(t *testing.T) {
		type Item struct {
			Tags []string `json:"tags"`
		}
		type Container struct {
			Items      []Item    `json:"items"`
			Nested     *Item     `json:"nested"`
			MaybeItems *[]string `json:"maybeItems,omitempty"`
			SetToNil   *[]string `json:"setToNil"`
		}

		var nilSlice []string
		in := Container{
			Items:      nil,
			Nested:     &Item{Tags: nil},
			MaybeItems: nil,
			SetToNil:   &nilSlice,
		}
		b, err := json.Marshal(ipc.NormalizeNilSlices(in))
		if err != nil {
			t.Fatalf("json.Marshal failed: %v", err)
		}
		got := string(b)
		want := `{"items":[],"nested":{"tags":[]},"setToNil":[]}`
		if got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	})

	t.Run("map containing nil slice serializes as [] and keeps nil interface entries", func(t *testing.T) {
		var list []int
		in := map[string]any{
			"list":  list,
			"empty": nil,
		}
		b, err := json.Marshal(ipc.NormalizeNilSlices(in))
		if err != nil {
			t.Fatalf("json.Marshal failed: %v", err)
		}
		got := string(b)
		if !strings.Contains(got, `"list":[]`) {
			t.Fatalf("expected \"list\":[], got %s", got)
		}
		if !strings.Contains(got, `"empty":null`) {
			t.Fatalf("expected \"empty\":null, got %s", got)
		}
	})

	t.Run("byte slices, json.RawMessage, time.Time, and custom marshalers are preserved", func(t *testing.T) {
		ts := time.Date(2026, 5, 1, 12, 30, 0, 0, time.UTC)
		type Payload struct {
			NilBytes   []byte            `json:"nilBytes"`
			DataBytes  []byte            `json:"dataBytes"`
			NilRaw     json.RawMessage   `json:"nilRaw"`
			Raw        json.RawMessage   `json:"raw"`
			RawList    []json.RawMessage `json:"rawList"`
			CreatedAt  time.Time         `json:"createdAt"`
			Tag        customTextTag     `json:"tag"`
			CustomJSON customJSONObj     `json:"customJson"`
		}

		in := Payload{
			NilBytes:   nil,
			DataBytes:  []byte("ok"),
			NilRaw:     nil,
			Raw:        json.RawMessage(`{"a":1}`),
			RawList:    nil,
			CreatedAt:  ts,
			Tag:        customTextTag{raw: "v1"},
			CustomJSON: customJSONObj{Items: nil},
		}

		b, err := json.Marshal(ipc.NormalizeNilSlices(in))
		if err != nil {
			t.Fatalf("json.Marshal failed: %v", err)
		}
		got := string(b)
		for _, wantSub := range []string{
			`"nilBytes":null`,
			`"dataBytes":"b2s="`,
			`"nilRaw":null`,
			`"raw":{"a":1}`,
			`"rawList":[]`,
			`"createdAt":"2026-05-01T12:30:00Z"`,
			`"tag":"tag:v1"`,
			`"customJson":{"custom":"preserved"}`,
		} {
			if !strings.Contains(got, wantSub) {
				t.Fatalf("expected %s in JSON %s", wantSub, got)
			}
		}
	})

	t.Run("pointer, slice, and map cycles do not overflow stack", func(t *testing.T) {
		type Node struct {
			Tags []string `json:"tags"`
			Next *Node    `json:"next"`
		}
		n := &Node{}
		n.Next = n
		normPtr, ok := ipc.NormalizeNilSlices(n).(*Node)
		if !ok || normPtr == nil || normPtr.Tags == nil || normPtr.Next != normPtr {
			t.Fatalf("unexpected pointer cycle result: %#v", normPtr)
		}

		type SelfSlice []SelfSlice
		ss := make(SelfSlice, 1)
		ss[0] = ss
		normSlice, ok := ipc.NormalizeNilSlices(ss).(SelfSlice)
		if !ok || len(normSlice) != 1 || len(normSlice[0]) != 1 {
			t.Fatalf("unexpected slice cycle result: %#v", normSlice)
		}

		type SelfMap map[string]SelfMap
		sm := make(SelfMap)
		sm["self"] = sm
		normMap, ok := ipc.NormalizeNilSlices(sm).(SelfMap)
		if !ok || normMap["self"] == nil {
			t.Fatalf("unexpected map cycle result: %#v", normMap)
		}
	})
}

func TestRouterAndFormatJSNormalizeNilSlices(t *testing.T) {
	type Account struct {
		ID string `json:"id"`
	}
	type ListResult struct {
		Items []Account `json:"items"`
	}

	r := ipc.NewRouter()
	r.Bind("list_items", func(_ context.Context, _ json.RawMessage) (any, error) {
		return ListResult{Items: nil}, nil
	})
	r.Bind("list_strings", func(_ context.Context, _ json.RawMessage) (any, error) {
		var items []string
		return items, nil
	})

	resp := r.Handle(context.Background(), core.InvokeRequest{ID: "req_struct", Cmd: "list_items"})
	if !resp.OK {
		t.Fatalf("Handle(list_items) failed: %s", resp.Error)
	}
	js, err := ipc.FormatResolveJS(resp)
	if err != nil {
		t.Fatalf("FormatResolveJS error: %v", err)
	}
	if !strings.Contains(js, `"data":{"items":[]}`) {
		t.Fatalf("expected non-null empty array in FormatResolveJS output, got %s", js)
	}

	respSlice := r.Handle(context.Background(), core.InvokeRequest{ID: "req_slice", Cmd: "list_strings"})
	jsSlice, err := ipc.FormatResolveJS(respSlice)
	if err != nil {
		t.Fatalf("FormatResolveJS slice error: %v", err)
	}
	if !strings.Contains(jsSlice, `"data":[]`) {
		t.Fatalf("expected \"data\":[] in FormatResolveJS output, got %s", jsSlice)
	}

	// FormatResolveJS called directly without Router.Handle also normalizes nil slices.
	directJS, err := ipc.FormatResolveJS(core.NewInvokeResponse("req_direct", ListResult{Items: nil}))
	if err != nil {
		t.Fatalf("direct FormatResolveJS error: %v", err)
	}
	if !strings.Contains(directJS, `"data":{"items":[]}`) {
		t.Fatalf("expected direct FormatResolveJS to normalize nil slices, got %s", directJS)
	}

	emitJS, err := ipc.FormatEmitJS("items:updated", ListResult{Items: nil})
	if err != nil {
		t.Fatalf("FormatEmitJS error: %v", err)
	}
	if !strings.Contains(emitJS, `{"items":[]}`) {
		t.Fatalf("expected FormatEmitJS to normalize nil slices, got %s", emitJS)
	}
}

type generatedStyleService struct{}

type generatedRecord struct {
	ID         string   `json:"id"`
	Tags       []string `json:"tags"`
	MaybeItems *[]int   `json:"maybeItems,omitempty"`
}

func (s *generatedStyleService) ListRecords() []generatedRecord {
	var records []generatedRecord
	return records
}

func (s *generatedStyleService) GetRecordWithNilSlices() generatedRecord {
	return generatedRecord{ID: "rec-1", Tags: nil, MaybeItems: nil}
}

func (s *generatedStyleService) NullablePayload(raw json.RawMessage) json.RawMessage {
	return raw
}

func (s *generatedStyleService) OptionalPointer(arg *generatedRecord) *generatedRecord {
	return arg
}

func TestBindStructNilSliceAndExplicitNullPreservation(t *testing.T) {
	r := ipc.NewRouter()
	if err := r.BindStruct(&generatedStyleService{}); err != nil {
		t.Fatalf("BindStruct failed: %v", err)
	}

	// Nil slice returned from BindStruct method serializes as [].
	respList := r.HandleRaw(context.Background(), []byte(`{"id":"b1","cmd":"listRecords"}`))
	if !respList.OK {
		t.Fatalf("listRecords failed: %s", respList.Error)
	}
	jsList, err := ipc.FormatResolveJS(respList)
	if err != nil {
		t.Fatalf("FormatResolveJS(listRecords) error: %v", err)
	}
	if !strings.Contains(jsList, `"data":[]`) {
		t.Fatalf("expected nil slice from BindStruct to serialize as [], got %s", jsList)
	}

	// Struct nil slice field returned from BindStruct method serializes as [].
	respRec := r.HandleRaw(context.Background(), []byte(`{"id":"b2","cmd":"getRecordWithNilSlices"}`))
	if !respRec.OK {
		t.Fatalf("getRecordWithNilSlices failed: %s", respRec.Error)
	}
	jsRec, err := ipc.FormatResolveJS(respRec)
	if err != nil {
		t.Fatalf("FormatResolveJS(getRecordWithNilSlices) error: %v", err)
	}
	if !strings.Contains(jsRec, `"data":{"id":"rec-1","tags":[]}`) {
		t.Fatalf("expected struct nil slice field to serialize as [], got %s", jsRec)
	}

	// Explicit JSON null payload in request and response is preserved verbatim.
	respNull := r.HandleRaw(context.Background(), []byte(`{"id":"b3","cmd":"nullablePayload","args":null}`))
	if !respNull.OK {
		t.Fatalf("nullablePayload failed: %s", respNull.Error)
	}
	jsNull, err := ipc.FormatResolveJS(respNull)
	if err != nil {
		t.Fatalf("FormatResolveJS(nullablePayload) error: %v", err)
	}
	if !strings.Contains(jsNull, `"data":null`) {
		t.Fatalf("expected explicit JSON null payload preserved as \"data\":null, got %s", jsNull)
	}

	// Explicit JSON null passed to pointer parameter yields nil without error.
	respOpt := r.HandleRaw(context.Background(), []byte(`{"id":"b4","cmd":"optionalPointer","args":null}`))
	if !respOpt.OK || respOpt.Data != (*generatedRecord)(nil) {
		t.Fatalf("optionalPointer(null) = %+v", respOpt)
	}

	// Explicit JSON null emitted as event payload preserves detail: null.
	emitNullJS, err := ipc.FormatEmitJS("session:cleared", json.RawMessage("null"))
	if err != nil {
		t.Fatalf("FormatEmitJS(json.RawMessage(null)) error: %v", err)
	}
	if !strings.Contains(emitNullJS, `detail: null`) {
		t.Fatalf("expected explicit JSON null in FormatEmitJS, got %s", emitNullJS)
	}
}

func TestNormalizeTauriCollections(t *testing.T) {
	var empty map[string]int
	type payload struct {
		Map      map[string][]int
		List     []map[string]int
		Optional *map[string]int
		None     *map[string]int
		Bytes    []byte
		Raw      json.RawMessage
	}
	input := payload{List: []map[string]int{nil, {"n": 1}}, Optional: &empty}
	b, err := json.Marshal(ipc.NormalizeTauriCollections(input))
	if err != nil || string(b) != `{"Map":{},"List":[{},{"n":1}],"Optional":{},"None":null,"Bytes":null,"Raw":null}` {
		t.Fatalf("%s %v", b, err)
	}
	if input.List[0] != nil || *input.Optional != nil {
		t.Fatal("changed the caller's collections")
	}
	b, err = json.Marshal(ipc.NormalizeNilSlices(input))
	if err != nil || string(b) != `{"Map":null,"List":[null,{"n":1}],"Optional":null,"None":null,"Bytes":null,"Raw":null}` {
		t.Fatalf("native Go response changed: %s %v", b, err)
	}
}
