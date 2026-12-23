// Android host for tao 0.37.3 ndk_glue.rs 267–388. The fixture below
// supplies the application and logs its events. No Go pointers enter the NDK.
package main

/*
#cgo LDFLAGS: -landroid
#include <android/looper.h>
#include <unistd.h>
static int addPipe(ALooper *loop,int fd,int ident){
 return ALooper_addFd(loop,fd,ident,ALOOPER_EVENT_INPUT,NULL,NULL);
}
static int pollOnce(int timeout){return ALooper_pollOnce(timeout,NULL,NULL,NULL);}
*/
import "C"

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"

	"time"

	"github.com/choism4/gouri/internal/port/tao"
	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
)

type androidHost struct {
	looper *C.ALooper
	pipe   func() ([2]*os.File, error)
}

func newHost() *androidHost {
	// An initial intent can arrive before First.
	return &androidHost{pipe: sync.OnceValues(func() ([2]*os.File, error) {
		r, w, err := os.Pipe()
		return [2]*os.File{r, w}, err
	})}
}
func (h *androidHost) Attach() error {
	pair, err := h.pipe()
	if err != nil {
		return err
	}
	loop := C.ALooper_prepare(C.ALOOPER_PREPARE_ALLOW_NON_CALLBACKS)
	if loop == nil {
		return errors.New("ALooper_prepare failed")
	}
	if C.addPipe(loop, C.int(pair[0].Fd()), a.PipeIdent) != 1 {
		return errors.New("ALooper_addFd failed")
	}
	C.ALooper_acquire(loop)
	h.looper = loop
	return nil
}
func (h *androidHost) Poll(timeout time.Duration) (int, error) {
	ms := int64(-1)
	if timeout >= 0 {
		ms = min(timeout.Milliseconds(), math.MaxInt32)
	}
	id := int(C.pollOnce(C.int(ms)))
	if id == C.ALOOPER_POLL_ERROR {
		return 0, errors.New("ALooper_pollOnce failed")
	}
	return id, nil
}
func (h *androidHost) Read() (a.Record, error) {
	pair, err := h.pipe()
	if err != nil {
		return a.Record{}, err
	}
	var buf [5]byte
	n, err := pair[0].Read(buf[:])
	if err != nil {
		return a.Record{}, err
	}
	if n != len(buf) {
		return a.Record{}, io.ErrUnexpectedEOF
	}
	return a.Record{Kind: a.Kind(buf[0]), ID: a.ActivityID(binary.LittleEndian.Uint32(buf[1:]))}, nil
}
func (h *androidHost) Write(r a.Record) error {
	pair, err := h.pipe()
	if err != nil {
		return err
	}
	var buf [5]byte
	buf[0] = byte(r.Kind)
	binary.LittleEndian.PutUint32(buf[1:], uint32(r.ID))
	_, err = pair[1].Write(buf[:])
	return err
}
func (h *androidHost) Wake() { C.ALooper_wake(h.looper) }
func (h *androidHost) Close() {
	pair, _ := h.pipe()
	C.ALooper_removeFd(h.looper, C.int(pair[0].Fd()))
	C.ALooper_release(h.looper)
	pair[0].Close()
	pair[1].Close()
}
func (*androidHost) WithEnv(run func(a.WindowEnv) error) error {
	return withEnv(javaVM.Load(), func(e env, _ bool) error { return run(e) })
}

func redirectLogs() error {
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer writer.Close()
	if C.dup2(C.int(writer.Fd()), 1) < 0 || C.dup2(C.int(writer.Fd()), 2) < 0 {
		reader.Close()
		return errors.New("redirecting stdout or stderr failed")
	}
	go func() {
		defer reader.Close()
		lines := bufio.NewReader(reader)
		for {
			s, err := lines.ReadString('\n')
			if len(s) > 0 && !strings.ContainsRune(s, 0) {
				logLine("RustStdoutStderr", s)
			}
			if err != nil {
				return
			}
		}
	}()
	return nil
}

var host = newHost()
var events a.Events

func (hooks) First() {
	if err := redirectLogs(); err != nil {
		panic(err)
	}
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		b := &a.Backend{Native: host, Glue: glue, Events: &events, Exit: func(code int32, err error) {
			if err != nil {
				logLine("A2", err.Error())
				os.Exit(1)
			}
			os.Exit(int(code))
		}}
		l, err := b.Attach()
		ready <- err
		if err != nil {
			return
		}
		defer l.Close()
		// Fixture only. Exercise the foreign wake path and the shared tao target.
		proxy := l.CreateProxy().Clone()
		go proxy.SendEvent("proxy-ok")
		l.Run(func(event tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
			*flow = tao.ControlFlowWait{}
			switch e := event.(type) {
			case tao.EventUser:
				logLine("A2", fmt.Sprint(e.Event))
			case tao.EventOpened:
				for _, u := range e.URLs {
					if u.String() == "https://example.org/entry" {
						logLine("A2", "opened-ok")
					}
				}
			case tao.EventWindow:
				switch e.Event.(type) {
				case tao.WindowEventStarted:
					w, err := b.NewWindow(l.WindowTarget(), tao.WindowAttributes{}, nil)
					if err == nil {
						size := w.InnerSize()
						if size.Width > 0 && size.Height > 0 {
							logLine("A2", "metrics-ok")
						}
						w.Close()
					}
				case tao.WindowEventSuspended:
					logLine("Probe", "pause")
				case tao.WindowEventResumed:
					logLine("Probe", "resume")
				case tao.WindowEventDestroyed:
					logLine("A2", "destroy")
				}
			}
		})
	}()
	if err := <-ready; err != nil {
		panic(err)
	}
}
func (hooks) Lifecycle(id a.ActivityID, kind string) {
	if err := events.Lifecycle(host, id, kind); err != nil {
		panic(err)
	}
}
