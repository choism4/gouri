//go:build darwin && !ios

package wkwebview

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/wry"
)

// TestNativeProxyObjects makes the real objects of Network.framework. It connects to nothing.
func TestNativeProxyObjects(t *testing.T) {
	major, _, _ := operatingSystemVersion()
	if loaded := nw.Load(); loaded != (major >= 14) {
		t.Fatalf("macOS %d has the functions: %v", major, loaded)
	}
	if major < 14 {
		t.Skip("macOS 14 is needed")
	}
	lib, err := purego.Dlopen("/System/Library/Frameworks/Network.framework/Network", purego.RTLD_LAZY)
	if err != nil {
		t.Fatal(err)
	}
	var hostname func(objcID) string
	var port func(objcID) uint16
	purego.RegisterLibFunc(&hostname, lib, "nw_endpoint_get_hostname")
	purego.RegisterLibFunc(&port, lib, "nw_endpoint_get_port")
	sys.AutoreleasePool(func() {
		e, err := newEndpoint(wry.ProxyEndpoint{Host: "proxy.example", Port: "3128"})
		if err != nil {
			t.Fatal(err)
		}
		defer sys.Release(e)
		if h, p := hostname(obj(e)), port(obj(e)); h != "proxy.example" || p != 3128 {
			t.Errorf("endpoint %s:%d", h, p)
		}
		count := func() uint { return get[uint](e, "retainCount") }
		before := count()
		for name, create := range map[string]func(ID) ID{"socks": nw.ProxyConfigCreateSocksv5, "http": nw.ProxyConfigCreateHTTPConnect} {
			proxy := create(e)
			if proxy == 0 {
				t.Errorf("%s: no configuration", name)
			}
			if count() <= before {
				t.Errorf("%s: the configuration does not retain the endpoint", name)
			}
			sys.Release(proxy)
			if n := count(); n != before {
				t.Errorf("%s: the endpoint has %d references, not %d", name, n, before)
			}
		}
	})
}

// TestNativeProxyOfAStore needs a data store of WebKit, on the main thread of a child process. It has no window and no
// web view.
func TestNativeProxyOfAStore(t *testing.T) {
	guitest.Require(t) // it opens no window, but starts this binary again
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), childVariable+"=proxy")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// TestE2EProxyMatchesUpstream compares what a web view sends to its proxy with what one of the unmodified
// crate sends. The workflow macos-native-compare.yml makes the reference, with testdata/upstream.
func TestE2EProxyMatchesUpstream(t *testing.T) {
	reference := os.Getenv("GOURI_NATIVE_REFERENCE")
	if reference == "" {
		t.Skip("GOURI_NATIVE_REFERENCE is not set")
	}
	guitest.Require(t)
	want, err := os.ReadFile(filepath.Join(reference, "proxy.txt"))
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), childVariable+"=proxy window")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	got, err := cmd.Output()
	if err != nil || string(got) != string(want) || len(got) == 0 {
		t.Errorf("%v\nGo:\n%s\nupstream:\n%s\n%s", err, got, want, stderr.String())
	}
	t.Logf("%s", got)
}

func init() {
	children["proxy"] = proxyChild
	children["proxy window"] = func() error { return runApplication(proxyWindowChild) }
}

// proxyWindowChild does the steps of proxy in testdata/upstream/src/main.rs. The host does not exist, and
// nothing is sent on.
func proxyWindowChild(*session) error {
	macProxy = true
	for _, kind := range []string{"http", "socks"} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		lines := make(chan string, 1)
		go func() {
			line, err := firstRequest(listener, kind)
			if err != nil {
				line = err.Error()
			}
			lines <- line
		}()
		_, port, _ := net.SplitHostPort(listener.Addr().String())
		endpoint := wry.ProxyEndpoint{Host: "127.0.0.1", Port: port}
		o := attributes(func(o *options) {
			o.Incognito, o.URL, o.ProxyConfig = true, ptr("https://proxy-test.invalid/"), wry.ProxyConfigHTTP{Endpoint: endpoint}
			if kind == "socks" {
				o.ProxyConfig = wry.ProxyConfigSocks5{Endpoint: endpoint}
			}
		})
		var w nativeWindow
		var v *InnerWebView
		onMain(func() {
			w = newNativeWindow()
			v, err = New(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
		})
		if err != nil {
			return err
		}
		select {
		case line := <-lines:
			fmt.Printf("%s: %s\n", kind, line)
		case <-time.After(time.Minute):
			return fmt.Errorf("%s: nothing came to the proxy", kind)
		}
		onMain(func() { err = v.Close(); w.close() })
		if err := errors.Join(err, listener.Close()); err != nil {
			return err
		}
	}
	return nil
}

// firstRequest is what the first connection that sends something asks for. WebKit once opened one and reset it
// before it had sent anything.
func firstRequest(listener net.Listener, kind string) (string, error) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return "", err
		}
		in := bufio.NewReader(conn)
		if _, err := in.Peek(1); err != nil {
			conn.Close()
			continue
		}
		defer conn.Close()
		return proxyRequest(conn, in, kind)
	}
}

func proxyRequest(conn net.Conn, in *bufio.Reader, kind string) (_ string, err error) {
	if kind == "http" {
		line, err := in.ReadString('\n')
		return strings.TrimRight(line, "\r\n"), err
	}
	read := func(n int) []byte {
		b := make([]byte, n)
		if err == nil {
			_, err = io.ReadFull(in, b)
		}
		return b
	}
	read(int(read(2)[1]))
	if err == nil {
		_, err = conn.Write([]byte{5, 0})
	}
	head := read(5)
	rest := read(int(head[4]) + 2)
	host, port := rest[:head[4]], rest[head[4]:]
	return fmt.Sprintf("version %d command %d type %d %s:%d", head[0], head[1], head[3], host, binary.BigEndian.Uint16(port)), err
}

func proxyChild() (err error) {
	major, _, _ := operatingSystemVersion()
	sys.AutoreleasePool(func() {
		store := sys.NonPersistentDataStore()
		defer sys.Release(store)
		if err = setProxy(store, major, socks); major < 14 {
			if !errors.Is(err, ErrProxyUnsupported) {
				err = fmt.Errorf("macOS %d: %v", major, err)
				return
			}
			err = nil
			return
		}
		if err != nil {
			return
		}
		if n := get[uint](ID(send(store, "valueForKey:", objc.NSString("proxyConfigurations"))), "count"); n != 1 {
			err = fmt.Errorf("the store has %d proxies", n)
		}
		// What upstream would run into on macOS 13: an exception for a property that is not there.
		object := ID(send(class("NSObject"), "new"))
		defer sys.Release(object)
		if nw.DataStoreSetProxyConfiguration(object, store) {
			err = errors.Join(err, errors.New("an object without the property takes a proxy"))
		}
	})
	return err
}
