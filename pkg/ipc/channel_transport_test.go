package ipc_test

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/ipc"
)

type channelTransport struct {
	ipc.ChannelSenderFunc
	send func(uint32, uint32, []byte, bool) error
}

func (t channelTransport) SendChannelMessage(id, index uint32, data []byte, raw bool) error {
	return t.send(id, index, data, raw)
}

func TestTauriChannelTransportJSON(t *testing.T) {
	var got []string
	ch := ipc.NewTauriChannel[any](0, channelTransport{
		send: func(id, index uint32, data []byte, raw bool) error {
			if id != 0 || index != uint32(len(got)) || raw {
				t.Errorf("id=%d index=%d raw=%v", id, index, raw)
			}
			got = append(got, string(data))
			return nil
		},
	})
	for _, bad := range []any{json.RawMessage(`{"x":`), make(chan int)} {
		if err := ch.Send(bad); err == nil {
			t.Errorf("invalid value %T", bad)
		}
	}
	sep := "\u2028\u2029"
	var empty map[string]bool
	for i, tc := range []struct {
		input any
		want  string
	}{
		{nil, "null"},
		{[]byte{0, 197, 255}, "[0,197,255]"},
		{&empty, "{}"},
		{[]float64{1, math.Copysign(0, -1), math.NaN()}, "[1.0,-0.0,null]"},
		{json.RawMessage(` { "n": 1 } `), `{ "n": 1 }`},
		{map[string]string{"a": "<b>&", "b": sep, "c": `\u003c`}, `{"a":"<b>&","b":"` + sep + `","c":"\\u003c"}`},
		{strings.Repeat("a", 8186) + "\u2028", `"` + strings.Repeat("a", 8186) + "\u2028\""},
	} {
		formatted, err := ch.FormatJS(tc.input)
		if err != nil || strings.ContainsAny(formatted, sep) {
			t.Fatalf("unsafe format at %d: %v", i, err)
		}
		if err := ch.Send(tc.input); err != nil {
			t.Fatal(err)
		}
		if len(got) != i+1 || got[i] != tc.want {
			t.Fatalf("message %d: %.125q", i, got)
		}
	}
}

func TestTauriChannelInterceptorCanSendAndClose(t *testing.T) {
	var log []uint32
	var ch *ipc.Channel[string]
	end := errors.New("end marker failed")
	ch = ipc.NewTauriChannel[string](42, channelTransport{
		ChannelSenderFunc: func(js string) error {
			if !strings.Contains(js, "runCallback(42,{end:true,index:2})") {
				t.Errorf("end %s", js)
			}
			log = append(log, 2)
			return end
		},
		send: func(id, index uint32, data []byte, raw bool) error {
			if index == 0 {
				if err := ch.Send("next"); err != nil {
					return err
				}
			} else if err := ch.Close(); err != nil {
				return err
			}
			log = append(log, index)
			return nil
		},
	})
	done := make(chan error, 1)
	go func() { done <- ch.Send("first") }()
	select {
	case err := <-done:
		if err != end {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("channel lock held across interceptor")
	}
	if err := ch.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ch.Send("late"); err == nil {
		t.Fatal("send after close")
	}
	if !slices.Equal(log, []uint32{1, 0, 2}) {
		t.Fatalf("send order %v", log)
	}
}

func TestTauriChannelLastConcurrentSendDeliversEnd(t *testing.T) {
	const n = 12
	var wg sync.WaitGroup
	seen := make(chan uint32, n)
	release := make(chan struct{})
	var once sync.Once
	drain := func() { once.Do(func() { close(release) }) }
	defer drain()
	ends := make(chan string, n)
	ch := ipc.NewTauriChannel[string](7, channelTransport{
		ChannelSenderFunc: func(js string) error { ends <- js; return nil },
		send: func(id, index uint32, data []byte, raw bool) error {
			seen <- index
			<-release
			return nil
		},
	})
	for range n {
		wg.Go(func() {
			if err := ch.Send("progress"); err != nil {
				t.Error(err)
			}
		})
	}
	indices := map[uint32]bool{}
	timeout := time.After(5 * time.Second)
	for range n {
		select {
		case i := <-seen:
			if i >= n || indices[i] {
				t.Fatalf("index %d", i)
			}
			indices[i] = true
		case <-timeout:
			t.Fatal("serialized interceptors")
		}
	}
	if err := ch.Close(); err != nil {
		t.Fatal(err)
	}
	if len(ends) > 0 {
		t.Fatal("early end")
	}
	drain()
	wg.Wait()
	if len(ends) != 1 || !strings.Contains(<-ends, "{end:true,index:12}") {
		t.Fatal("wrong end marker")
	}
}
