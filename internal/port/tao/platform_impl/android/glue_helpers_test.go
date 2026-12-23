// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
package android

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

type javaStub struct {
	calls   []string
	pending bool
	fail    string
	source  error
	text    string
}

func (e *javaStub) step(op string) error {
	e.calls = append(e.calls, op)
	if e.fail == op {
		return errors.New("fault")
	}
	return nil
}
func (e *javaStub) NewString(s string) (Ref, error) { return 2, e.step("new " + s) }
func (e *javaStub) ExceptionCheck() (bool, error)   { return e.pending, e.step("check") }
func (e *javaStub) ExceptionOccurred() (Ref, error) { return 5, e.step("occurred") }
func (e *javaStub) ExceptionClear() error           { return e.step("clear") }
func (e *javaStub) GetString(r Ref) (string, error) { return e.text, e.step(fmt.Sprint("string ", r)) }
func (e *javaStub) CallMethod(obj Ref, name, sig string, args ...any) (any, error) {
	if err := e.step(fmt.Sprintf("%d %s%s %v", obj, name, sig, args)); err != nil {
		return nil, err
	}
	switch name {
	case "getId":
		return int32(-27), e.source
	case "getAppClass":
		return Ref(3), e.source
	case "toString":
		return Ref(6), nil
	default:
		return nil, e.source
	}
}

func TestJNICalls(t *testing.T) {
	e := new(javaStub)
	if v, err := FindClass(e, 1, "org/example/Next"); v != 3 || err != nil {
		t.Fatal(v, err)
	}
	if id, err := ActivityIDOf(e, 7); err != nil || id != -27 {
		t.Fatal(id, err)
	}
	if !slices.Equal(e.calls, []string{"new org.example.Next", "1 getAppClass(Ljava/lang/String;)Ljava/lang/Class; [2]", "7 getId()I []"}) {
		t.Fatal(e.calls)
	}
	e = &javaStub{fail: "new X"}
	if _, err := FindClass(e, 1, "X"); err == nil || err.Error() != "fault" || len(e.calls) != 1 {
		t.Fatal(err, e.calls)
	}
	e = &javaStub{source: errors.New("id")}
	if _, err := ActivityIDOf(e, 7); err != e.source || len(e.calls) != 1 {
		t.Fatal(err, e.calls)
	}
	e = new(javaStub)
	if _, err := JNICallMethod[Ref](e, 7, "getId", "()I"); err == nil || !strings.Contains(err.Error(), "expected android.Ref") || e.calls[1] != "check" {
		t.Fatal(err, e.calls)
	}
}

func TestJNIExceptionOrder(t *testing.T) {
	ops := []string{"check", "occurred", "clear", "5 toString()Ljava/lang/String; []", "string 6"}
	for fail := -3; fail < len(ops); fail++ {
		e := &javaStub{source: errors.New("original"), pending: fail != -3, text: "message"}
		want := "original: message"
		n := len(ops)
		switch fail {
		case -3:
			want = "original"
			n = 1
		case -2:
			e.text = ""
			want = "original: "
		case -1:
		default:
			e.fail = ops[fail]
			n = fail + 1
			want = "original: failed to read Java exception: fault"
		}
		_, err := JNICallMethod[Ref](e, 1, "method", "()Ljava/lang/Object;")
		if !errors.Is(err, e.source) || err.Error() != want || !slices.Equal(e.calls[1:], ops[:n]) {
			t.Fatalf("case %d: %v %v", fail, err, e.calls)
		}
	}
}

func TestGlueAccessors(t *testing.T) {
	f := &fake{live: map[Ref]bool{}}
	g := New("org.example", f)
	if err := g.OnCreate(f, 4, "main", 1, 2, 3, 0); err != nil {
		t.Fatal(err)
	}
	if r, err := g.WindowManager(f, 4); r != 3 || err != nil {
		t.Fatal(r, err)
	}
	g.OnDestroy(f, 4, false)
	if _, err := g.WindowManager(f, 4); err == nil {
		t.Fatal("retired manager")
	}
	if InputQueue() != 0 || ContentRect() != (Rect{}) {
		t.Fatal("unexpected input state")
	}
}

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestPipeFormat(t *testing.T) {
	open := NewEventPipe()
	p, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer p[0].Close()
	defer p[1].Close()
	if q, err := open(); q != p || err != nil {
		t.Fatal("new descriptors")
	}
	r := Record{Kind: Started, ID: -2}
	var buf bytes.Buffer
	if err := Wake(&buf, r); err != nil || !bytes.Equal(buf.Bytes(), []byte{6, 254, 255, 255, 255}) {
		t.Fatal(buf.Bytes(), err)
	}
	if err := Wake(p[1], r); err != nil {
		t.Fatal(err)
	}
	if got, err := PollEvents(p[0]); err != nil || got != r {
		t.Fatal(got, err)
	}
	if _, err := PollEvents(bytes.NewReader([]byte{1, 2})); err != io.ErrUnexpectedEOF {
		t.Fatal(err)
	}
	if _, err := PollEvents(bytes.NewReader(nil)); err != io.EOF {
		t.Fatal(err)
	}
	if err := Wake(shortWriter{}, r); err != io.ErrShortWrite {
		t.Fatal(err)
	}
}

type logReader struct {
	io.Reader
	done chan struct{}
}

func (r *logReader) Close() error { close(r.done); return nil }

func TestLogLines(t *testing.T) {
	var got []string
	write := func(p int32, tag, s string) { got = append(got, fmt.Sprintf("%d %s %s", p, tag, s)) }
	for level := LogError; level <= LogTrace; level++ {
		AndroidLog(write, level, "tag", "x")
	}
	r := &logReader{strings.NewReader("one\n\x00skip\n\xff\ntwo"), make(chan struct{})}
	forwardLogs(r, write)
	select {
	case <-r.done:
	default:
		t.Fatal("reader open")
	}
	if !slices.Equal(got, []string{"6 tag x", "5 tag x", "4 tag x", "3 tag x", "2 tag x", "4 RustStdoutStderr one\n", "4 RustStdoutStderr two"}) {
		t.Fatal(got)
	}
}

type stagedHost struct {
	*recorder
	entered, allow, closed chan struct{}
}

func (h *stagedHost) Attach() error { close(h.entered); <-h.allow; return h.recorder.Attach() }
func (h *stagedHost) Close() error  { defer close(h.closed); return h.recorder.Close() }
func TestFirstActivityBarrier(t *testing.T) {
	for _, fail := range []string{"", "attach", "redirect"} {
		h := &stagedHost{&recorder{failAt: fail}, make(chan struct{}), make(chan struct{}), make(chan struct{})}
		b := &Backend{Native: h}
		r := &logReader{strings.NewReader(""), make(chan struct{})}
		redirect := func() (io.ReadCloser, error) {
			if fail == "redirect" {
				return nil, errors.New(fail)
			}
			return r, nil
		}
		done := make(chan error, 1)
		mainStarted := make(chan struct{})
		mainReturn := make(chan struct{})
		deadline := time.After(5 * time.Second)
		go func() {
			done <- b.StartMain(redirect, nil, func(*EventLoop) {
				// A goroutine observed twice can run on the same thread by chance.
				// Check the Go runtime's actual lock state inside the new goroutine.
				var stack [256]byte
				header, _, _ := bytes.Cut(stack[:runtime.Stack(stack[:], false)], []byte("\n"))
				if !bytes.Contains(header, []byte("locked to thread")) {
					t.Errorf("main is not bound to the looper thread: %s", header)
				}
				close(mainStarted)
				<-mainReturn
			})
		}()
		if fail != "redirect" {
			select {
			case <-h.entered:
			case <-deadline:
				t.Fatal("no attach")
			}
			select {
			case <-done:
				t.Fatal("returned before registration")
			default:
			}
			close(h.allow)
			select {
			case <-r.done:
			case <-deadline:
				t.Fatal("log reader not closed")
			}
		}
		select {
		case err := <-done:
			if fail != "" {
				if err == nil || err.Error() != fail {
					t.Fatal(err)
				}
				select {
				case <-mainStarted:
					t.Fatal("ran after failure")
				default:
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
		case <-deadline:
			t.Fatal("waited for main")
		}
		select {
		case <-mainStarted:
		case <-deadline:
			t.Fatal("no main")
		}
		close(mainReturn)
		select {
		case <-h.closed:
		case <-deadline:
			t.Fatal("leaked registration")
		}
		if !slices.Equal(h.order, []string{"attach", "close"}) {
			t.Fatal(h.order)
		}
	}
}

func TestNamedWindowManagerLocal(t *testing.T) {
	b, n := newFakeBackend()
	g := b.Glue
	if err := g.OnCreate(n, 7, "second", 1, 2, 3, 0); err != nil {
		t.Fatal(err)
	}
	f := &localFrame{recorder: n, fail: true}
	if got, err := g.WindowManager(f, 7); err == nil || got != 0 {
		t.Fatal(got, err)
	}
	f.fail = false
	got, err := g.WindowManager(f, 7)
	if err != nil || got != 901 || f.borrowed != 3 {
		t.Fatal(got, err, f.borrowed)
	}
	g.OnDestroy(n, 7, false)
	if n.live[3] || f.local != got {
		t.Fatal("local must outlive the activity global")
	}
}
