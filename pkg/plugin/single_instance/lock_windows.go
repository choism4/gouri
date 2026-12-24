//go:build windows

package single_instance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/desktopowner"
)

const (
	winLockfileExclusiveLock   = 0x00000002
	winLockfileFailImmediately = 0x00000001

	winPipeAccessDuplex     = 0x00000003
	winPipeTypeByte         = 0x00000000
	winPipeReadmodeByte     = 0x00000000
	winPipeWait             = 0x00000000
	winPipeUnlimitedInst    = 255
	winErrorPipeConnected   = syscall.Errno(535)
	winErrorPipeBusy        = syscall.Errno(231)
	winErrorFileNotFound    = syscall.Errno(2)
	winErrorLockViolation   = syscall.Errno(33)
	winErrorSharingViol     = syscall.Errno(32)
	winPipeBufferSize       = 64 * 1024
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx           = kernel32.NewProc("LockFileEx")
	procUnlockFileEx         = kernel32.NewProc("UnlockFileEx")
	procCreateNamedPipeW     = kernel32.NewProc("CreateNamedPipeW")
	procConnectNamedPipe     = kernel32.NewProc("ConnectNamedPipe")
	procDisconnectNamedPipe  = kernel32.NewProc("DisconnectNamedPipe")
	procWaitNamedPipeW       = kernel32.NewProc("WaitNamedPipeW")
)

// Guard holds the primary instance's lockfile and Windows Named Pipe listener.
type Guard struct {
	lockPath string
	pipePath string
	lockFile *os.File

	closed    atomic.Bool
	closeOnce sync.Once
	done      chan struct{}
}

// LockPath returns the path to the lockfile held by this Guard.
func (g *Guard) LockPath() string {
	if g == nil {
		return ""
	}
	return g.lockPath
}

// SocketPath returns the Windows named pipe path bound by this Guard.
func (g *Guard) SocketPath() string {
	if g == nil {
		return ""
	}
	return g.pipePath
}

// Close shuts down the named pipe listener and releases the lockfile.
func (g *Guard) Close() error {
	if g == nil {
		return nil
	}
	var firstErr error
	g.closeOnce.Do(func() {
		desktopowner.Forget(g)
		g.closed.Store(true)
		// Wake the listener blocked in ConnectNamedPipe. A single dial is not
		// enough: while a second instance is being served every pipe instance is
		// busy (the dial fails with ERROR_PIPE_BUSY), and the listener then opens a
		// fresh instance and blocks again. Keep dialing until it has exited.
		if g.done != nil && !g.wakeListener(closeListenerTimeout) {
			firstErr = fmt.Errorf("single_instance: named pipe listener %q did not stop within %s", g.pipePath, closeListenerTimeout)
		}
		if g.lockFile != nil {
			var ov syscall.Overlapped
			_, _, _ = procUnlockFileEx.Call(
				g.lockFile.Fd(),
				0,
				1,
				0,
				uintptr(unsafe.Pointer(&ov)),
			)
			if err := g.lockFile.Close(); err != nil {
				firstErr = err
			}
		}
	})
	return firstErr
}

const closeListenerTimeout = 5 * time.Second

func (g *Guard) wakeListener(timeout time.Duration) bool {
	namePtr, err := syscall.UTF16PtrFromString(g.pipePath)
	if err != nil {
		return false
	}
	deadline := time.After(timeout)
	for {
		h, err := syscall.CreateFile(namePtr, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, 0, 0)
		if err == nil {
			_ = syscall.CloseHandle(h)
		}
		select {
		case <-g.done:
			return true
		case <-deadline:
			return false
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func acquirePlatform(identifier string, cfg config) (*Guard, bool, error) {
	lockPath := LockPathFor(cfg.dir, identifier)
	pipePath := SocketPathFor(cfg.dir, identifier)

	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("single_instance: open lockfile %q: %w", lockPath, err)
	}

	var ov syscall.Overlapped
	r1, _, lockErr := procLockFileEx.Call(
		lockFile.Fd(),
		winLockfileExclusiveLock|winLockfileFailImmediately,
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ov)),
	)
	if r1 == 0 {
		_ = lockFile.Close()
		if errors.Is(lockErr, winErrorLockViolation) || errors.Is(lockErr, winErrorSharingViol) {
			if fwdErr := forwardNamedPipeArgs(pipePath, SecondInstancePayload{
				Args: cfg.args,
				Cwd:  cfg.cwd,
			}, cfg.dialTimeout); fwdErr != nil {
				return nil, false, fmt.Errorf("single_instance: forward args to primary: %w", fwdErr)
			}
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("single_instance: LockFileEx %q: %w", lockPath, lockErr)
	}

	firstPipe, err := createNamedPipe(pipePath)
	if err != nil {
		_, _, _ = procUnlockFileEx.Call(lockFile.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&ov)))
		_ = lockFile.Close()
		return nil, false, fmt.Errorf("single_instance: CreateNamedPipe %q: %w", pipePath, err)
	}

	g := &Guard{
		lockPath: lockPath,
		pipePath: pipePath,
		lockFile: lockFile,
		done:     make(chan struct{}),
	}
	go g.servePipes(firstPipe, cfg.onSecondInstance)
	return g, true, nil
}

func createNamedPipe(pipePath string) (syscall.Handle, error) {
	namePtr, err := syscall.UTF16PtrFromString(pipePath)
	if err != nil {
		return syscall.InvalidHandle, err
	}
	h, _, callErr := procCreateNamedPipeW.Call(
		uintptr(unsafe.Pointer(namePtr)),
		winPipeAccessDuplex,
		winPipeTypeByte|winPipeReadmodeByte|winPipeWait,
		winPipeUnlimitedInst,
		winPipeBufferSize,
		winPipeBufferSize,
		0,
		0,
	)
	handle := syscall.Handle(h)
	if handle == syscall.InvalidHandle {
		return syscall.InvalidHandle, callErr
	}
	return handle, nil
}

func (g *Guard) servePipes(initial syscall.Handle, handler Handler) {
	defer close(g.done)
	h := initial
	for {
		if h == syscall.InvalidHandle {
			var err error
			h, err = createNamedPipe(g.pipePath)
			if err != nil {
				if g.closed.Load() {
					return
				}
				time.Sleep(25 * time.Millisecond)
				continue
			}
		}

		r1, _, connErr := procConnectNamedPipe.Call(uintptr(h), 0)
		if g.closed.Load() {
			_, _, _ = procDisconnectNamedPipe.Call(uintptr(h))
			_ = syscall.CloseHandle(h)
			return
		}
		if r1 == 0 && !errors.Is(connErr, winErrorPipeConnected) {
			_ = syscall.CloseHandle(h)
			h = syscall.InvalidHandle
			continue
		}

		handlePipeClient(h, handler)
		_, _, _ = procDisconnectNamedPipe.Call(uintptr(h))
		_ = syscall.CloseHandle(h)
		h = syscall.InvalidHandle
	}
}

func handlePipeClient(h syscall.Handle, handler Handler) {
	var buf bytes.Buffer
	tmp := make([]byte, 4096)
	for {
		var n uint32
		err := syscall.ReadFile(h, tmp, &n, nil)
		if n > 0 {
			buf.Write(tmp[:n])
			if bytes.IndexByte(tmp[:n], '\n') >= 0 {
				break
			}
		}
		if err != nil || n == 0 {
			break
		}
	}
	if buf.Len() == 0 {
		return
	}
	var payload SecondInstancePayload
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &payload); err != nil {
		var written uint32
		_ = syscall.WriteFile(h, []byte(`{"ok":false}`+"\n"), &written, nil)
		return
	}
	invokeHandlerSafe(handler, payload)
	var written uint32
	_ = syscall.WriteFile(h, []byte(`{"ok":true}`+"\n"), &written, nil)
}

func forwardNamedPipeArgs(pipePath string, payload SecondInstancePayload, timeout time.Duration) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')

	namePtr, err := syscall.UTF16PtrFromString(pipePath)
	if err != nil {
		return err
	}

	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			if lastErr == nil {
				lastErr = errors.New("timed out connecting to primary named pipe")
			}
			return lastErr
		}
		h, err := syscall.CreateFile(
			namePtr,
			syscall.GENERIC_READ|syscall.GENERIC_WRITE,
			0,
			nil,
			syscall.OPEN_EXISTING,
			0,
			0,
		)
		if err != nil {
			lastErr = err
			if errors.Is(err, winErrorPipeBusy) {
				ms := uint32(remaining.Milliseconds())
				if ms > 200 {
					ms = 200
				}
				_, _, _ = procWaitNamedPipeW.Call(uintptr(unsafe.Pointer(namePtr)), uintptr(ms))
				continue
			}
			if errors.Is(err, winErrorFileNotFound) {
				time.Sleep(20 * time.Millisecond)
				continue
			}
			time.Sleep(20 * time.Millisecond)
			continue
		}

		var written uint32
		writeErr := syscall.WriteFile(h, encoded, &written, nil)
		if writeErr == nil {
			ack := make([]byte, 64)
			var n uint32
			_ = syscall.ReadFile(h, ack, &n, nil)
		}
		_ = syscall.CloseHandle(h)
		return writeErr
	}
}
