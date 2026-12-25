//go:build unix

package single_instance

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/choism4/gouri/internal/desktopowner"
)

// Guard holds the primary instance's lockfile and IPC socket listener.
// Call Close on application exit to release resources, unless Acquire says that this has happened.
type Guard struct {
	lockPath string
	sockPath string
	lockFile *os.File
	listener net.Listener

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

// SocketPath returns the Unix domain socket path bound by this Guard.
func (g *Guard) SocketPath() string {
	if g == nil {
		return ""
	}
	return g.sockPath
}

// Close shuts down the IPC listener, removes the socket file, and releases the lockfile.
func (g *Guard) Close() error {
	if g == nil {
		return nil
	}
	var firstErr error
	g.closeOnce.Do(func() {
		desktopowner.Forget(g)
		if g.listener != nil {
			if err := g.listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
				firstErr = err
			}
		}
		if g.done != nil {
			<-g.done
		}
		if g.sockPath != "" {
			_ = os.Remove(g.sockPath)
		}
		if g.lockFile != nil {
			_ = syscall.Flock(int(g.lockFile.Fd()), syscall.LOCK_UN)
			if err := g.lockFile.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	})
	return firstErr
}

func acquirePlatform(identifier string, cfg config) (*Guard, bool, error) {
	lockPath := LockPathFor(cfg.dir, identifier)
	sockPath := SocketPathFor(cfg.dir, identifier)

	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("single_instance: open lockfile %q: %w", lockPath, err)
	}

	flockErr := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if flockErr != nil {
		_ = lockFile.Close()
		if errors.Is(flockErr, syscall.EWOULDBLOCK) || errors.Is(flockErr, syscall.EAGAIN) {
			if fwdErr := forwardUnixArgs(sockPath, SecondInstancePayload{
				Args: cfg.args,
				Cwd:  cfg.cwd,
			}, cfg.dialTimeout); fwdErr != nil {
				return nil, false, fmt.Errorf("single_instance: forward args to primary: %w", fwdErr)
			}
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("single_instance: flock %q: %w", lockPath, flockErr)
	}

	// Primary instance: clean up any stale socket left by a crashed process.
	_ = os.Remove(sockPath)

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
		return nil, false, fmt.Errorf("single_instance: listen unix %q: %w", sockPath, err)
	}
	_ = os.Chmod(sockPath, 0o600)

	g := &Guard{
		lockPath: lockPath,
		sockPath: sockPath,
		lockFile: lockFile,
		listener: ln,
		done:     make(chan struct{}),
	}

	go g.acceptLoop(cfg.onSecondInstance)
	return g, true, nil
}

func (g *Guard) acceptLoop(handler Handler) {
	defer close(g.done)
	for {
		conn, err := g.listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		go handleUnixConn(conn, handler)
	}
}

func handleUnixConn(conn net.Conn, handler Handler) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	reader := bufio.NewReader(conn)
	line, err := reader.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return
	}

	var payload SecondInstancePayload
	if err := json.Unmarshal(line, &payload); err != nil {
		_, _ = conn.Write([]byte(`{"ok":false}` + "\n"))
		return
	}
	invokeHandlerSafe(handler, payload)
	_, _ = conn.Write([]byte(`{"ok":true}` + "\n"))
}

func forwardUnixArgs(sockPath string, payload SecondInstancePayload, timeout time.Duration) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')

	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			if lastErr == nil {
				lastErr = errors.New("timed out connecting to primary instance")
			}
			return lastErr
		}
		dialTimeout := remaining
		if dialTimeout > 250*time.Millisecond {
			dialTimeout = 250 * time.Millisecond
		}
		conn, err := net.DialTimeout("unix", sockPath, dialTimeout)
		if err != nil {
			lastErr = err
			time.Sleep(20 * time.Millisecond)
			continue
		}
		_ = conn.SetDeadline(deadline)
		if _, err := conn.Write(encoded); err != nil {
			_ = conn.Close()
			return err
		}
		reader := bufio.NewReader(conn)
		_, _ = reader.ReadBytes('\n')
		_ = conn.Close()
		return nil
	}
}
