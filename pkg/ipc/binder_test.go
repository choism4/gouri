package ipc_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type greetArgs struct {
	Name string `json:"name"`
}

type greetResult struct {
	Message string `json:"message"`
}

type sampleService struct {
	prefix string
}

type ctxKey struct{}

func (s *sampleService) Greet(ctx context.Context, args greetArgs) (greetResult, error) {
	if args.Name == "" {
		return greetResult{}, errors.New("name is required")
	}
	trace, _ := ctx.Value(ctxKey{}).(string)
	msg := s.prefix + args.Name
	if trace != "" {
		msg += " [" + trace + "]"
	}
	return greetResult{Message: msg}, nil
}

func (s *sampleService) Ping(msg string) string {
	return "pong:" + msg
}

func (s *sampleService) Add(a int, b int) int {
	return a + b
}

func (s *sampleService) Touch() {
	// Zero-arg, zero-return method.
}

func (s *sampleService) FailOnly(shouldFail bool) error {
	if shouldFail {
		return errors.New("failed as requested")
	}
	return nil
}

func (s *sampleService) Sum(nums []int) int {
	total := 0
	for _, n := range nums {
		total += n
	}
	return total
}

func (s *sampleService) ReadTextFile(path string) (string, error) {
	return "contents:" + path, nil
}

func (s *sampleService) HTTPGet(url string) string {
	return "GET " + url
}

type badReturnService struct{}

func (badReturnService) InvalidReturn() (int, string) {
	return 1, "not-an-error"
}

type valueService struct{}

func (valueService) Version() string {
	return "0.1.0"
}

func TestBindStructAndInvocation(t *testing.T) {
	r := ipc.NewRouter()
	svc := &sampleService{prefix: "Hello, "}
	if err := ipc.BindStruct(r, svc); err != nil {
		t.Fatalf("BindStruct failed: %v", err)
	}

	// Verify command naming conversion.
	for _, cmd := range []string{"greet", "ping", "add", "touch", "failOnly", "sum", "readTextFile", "httpGet"} {
		if !r.Has(cmd) {
			t.Fatalf("expected command %q to be bound; got %v", cmd, r.Commands())
		}
	}

	t.Run("struct arg with context propagation", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), ctxKey{}, "trace-42")
		resp := r.HandleRaw(ctx, []byte(`{"id":"1","cmd":"greet","args":{"name":"Alice"}}`))
		if !resp.OK {
			t.Fatalf("expected OK, got error: %s", resp.Error)
		}
		res, ok := resp.Data.(greetResult)
		if !ok || res.Message != "Hello, Alice [trace-42]" {
			t.Fatalf("unexpected Greet result: %#v", resp.Data)
		}
	})

	t.Run("Go error return propagation", func(t *testing.T) {
		resp := r.HandleRaw(context.Background(), []byte(`{"id":"2","cmd":"greet","args":{"name":""}}`))
		if resp.OK || resp.Error != "name is required" {
			t.Fatalf("expected Go error propagation, got: %+v", resp)
		}

		respFail := r.HandleRaw(context.Background(), []byte(`{"id":"2b","cmd":"failOnly","args":true}`))
		if respFail.OK || respFail.Error != "failed as requested" {
			t.Fatalf("expected FailOnly error, got: %+v", respFail)
		}

		respPass := r.HandleRaw(context.Background(), []byte(`{"id":"2c","cmd":"failOnly","args":false}`))
		if !respPass.OK || respPass.Data != nil {
			t.Fatalf("expected FailOnly(false) OK nil, got: %+v", respPass)
		}
	})

	t.Run("single primitive arg accepts direct, 1-elem array, and single-field object", func(t *testing.T) {
		cases := []struct {
			name string
			raw  string
		}{
			{"direct primitive", `{"id":"p1","cmd":"ping","args":"hello"}`},
			{"single-element array", `{"id":"p2","cmd":"ping","args":["hello"]}`},
			{"single-field object", `{"id":"p3","cmd":"ping","args":{"msg":"hello"}}`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				resp := r.HandleRaw(context.Background(), []byte(tc.raw))
				if !resp.OK || resp.Data != "pong:hello" {
					t.Fatalf("unexpected response for %s: %+v", tc.name, resp)
				}
			})
		}

		// Multi-field object for single primitive arg should fail deterministically.
		respBad := r.HandleRaw(context.Background(), []byte(`{"id":"p4","cmd":"ping","args":{"a":"1","b":"2"}}`))
		if respBad.OK || !strings.HasPrefix(respBad.Error, ipc.ErrCodeInvalidArgs+":") {
			t.Fatalf("expected ERR_INVALID_ARGS for multi-field object, got: %+v", respBad)
		}

		// Missing argument for 1-arg method should fail deterministically.
		respMissing := r.HandleRaw(context.Background(), []byte(`{"id":"p5","cmd":"ping"}`))
		if respMissing.OK || !strings.HasPrefix(respMissing.Error, ipc.ErrCodeInvalidArgs+":") {
			t.Fatalf("expected ERR_INVALID_ARGS for missing arg, got: %+v", respMissing)
		}
	})

	t.Run("single slice arg", func(t *testing.T) {
		resp := r.HandleRaw(context.Background(), []byte(`{"id":"s1","cmd":"sum","args":[1,2,3,4]}`))
		if !resp.OK || resp.Data != 10 {
			t.Fatalf("expected Sum=10, got: %+v", resp)
		}
		respObj := r.HandleRaw(context.Background(), []byte(`{"id":"s2","cmd":"sum","args":{"nums":[5,6]}}`))
		if !respObj.OK || respObj.Data != 11 {
			t.Fatalf("expected Sum=11 from single-field object, got: %+v", respObj)
		}
	})

	t.Run("multi-arg positional JSON array", func(t *testing.T) {
		resp := r.HandleRaw(context.Background(), []byte(`{"id":"a1","cmd":"add","args":[3,4]}`))
		if !resp.OK || resp.Data != 7 {
			t.Fatalf("expected Add=7, got: %+v", resp)
		}

		respWrongArity := r.HandleRaw(context.Background(), []byte(`{"id":"a2","cmd":"add","args":[3]}`))
		if respWrongArity.OK || !strings.HasPrefix(respWrongArity.Error, ipc.ErrCodeInvalidArgs+":") {
			t.Fatalf("expected ERR_INVALID_ARGS for wrong arity, got: %+v", respWrongArity)
		}
	})

	t.Run("zero-arg methods accept omitted, null, empty object, empty array", func(t *testing.T) {
		for _, args := range []string{``, `,"args":null`, `,"args":{}`, `,"args":[]`} {
			raw := `{"id":"t1","cmd":"touch"` + args + `}`
			resp := r.HandleRaw(context.Background(), []byte(raw))
			if !resp.OK || resp.Data != nil {
				t.Fatalf("Touch failed for args %q: %+v", args, resp)
			}
		}

		respExtra := r.HandleRaw(context.Background(), []byte(`{"id":"t2","cmd":"touch","args":{"x":1}}`))
		if respExtra.OK || !strings.HasPrefix(respExtra.Error, ipc.ErrCodeInvalidArgs+":") {
			t.Fatalf("expected ERR_INVALID_ARGS for non-empty args to 0-arg method, got: %+v", respExtra)
		}
	})
}

func TestBindStructWithPrefixAndErrors(t *testing.T) {
	r := ipc.NewRouter()
	if err := r.BindStructWithPrefix("plugin:fs|", &sampleService{}); err != nil {
		t.Fatalf("BindStructWithPrefix failed: %v", err)
	}
	if !r.Has("plugin:fs|readTextFile") {
		t.Fatalf("expected prefixed command plugin:fs|readTextFile, got %v", r.Commands())
	}

	resp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "fs1",
		Cmd:  "plugin:fs|readTextFile",
		Args: []byte(`"/tmp/hello.txt"`),
	})
	if !resp.OK || resp.Data != "contents:/tmp/hello.txt" {
		t.Fatalf("unexpected prefixed response: %+v", resp)
	}

	// Value struct receiver works.
	rVal := ipc.NewRouter()
	if err := rVal.BindStruct(valueService{}); err != nil {
		t.Fatalf("BindStruct(valueService{}) failed: %v", err)
	}
	if !rVal.Has("version") {
		t.Fatal("expected version command on value struct receiver")
	}

	// Invalid receivers return deterministic ERR_INVALID_TARGET.
	var nilPtr *sampleService
	n := 123
	for _, target := range []any{nil, nilPtr, 42, &n} {
		err := r.BindStruct(target)
		if err == nil || !strings.HasPrefix(err.Error(), ipc.ErrCodeInvalidTarget+":") {
			t.Fatalf("expected ERR_INVALID_TARGET for %T, got %v", target, err)
		}
	}

	// Invalid method signature does not partially bind.
	rBad := ipc.NewRouter()
	if err := rBad.BindStruct(badReturnService{}); err == nil || !strings.HasPrefix(err.Error(), ipc.ErrCodeInvalidTarget+":") {
		t.Fatalf("expected ERR_INVALID_TARGET for badReturnService, got %v", err)
	}
}
