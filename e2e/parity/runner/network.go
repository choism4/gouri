package main

import (
	"bufio"
	"crypto/sha1" //nolint:gosec // The WebSocket handshake asks for it.
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// received says what a request had, without the values that differ from one run to the next.
func received(r *http.Request) string {
	body, _ := io.ReadAll(r.Body)
	lines := []string{fmt.Sprintf("%s %s %d bytes, length %d, %v", r.Method, r.URL, len(body), r.ContentLength, r.TransferEncoding)}
	for _, name := range slices.Sorted(maps.Keys(r.Header)) {
		if name != "Sec-Websocket-Key" {
			lines = append(lines, fmt.Sprintf("%s: %q", name, r.Header[name]))
		}
	}
	return strings.Join(lines, "\n")
}

// networkServer is the other side of the plugins upload, websocket and http. gone counts the answers that the client has left.
func networkServer(gone *atomic.Int32) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, received(r)) })
	mux.HandleFunc("/full", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		http.Error(w, "no room", http.StatusInsufficientStorage)
	})
	mux.HandleFunc("/echo", echo)
	mux.HandleFunc("/answer", func(w http.ResponseWriter, _ *http.Request) {
		h := w.Header()
		h["X-Two"], h["X-Bytes"] = []string{"1", "2"}, []string{"\xe4\xb8\xad\xff"}
		// Only one of them is for /ok: Tauri sends several in an order that changes.
		h["Set-Cookie"] = []string{"kept=a b; Path=/ok; Max-Age=1000; HttpOnly; SameSite=Lax", "session=1; Path=/seen", "=wrong", "far=1; Domain=example.com"}
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "차")
	})
	mux.HandleFunc("/forget", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Set-Cookie", "kept=; Path=/ok; Max-Age=0")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/hop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ok?hop#there", http.StatusFound) })
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery == "part" {
			_, _ = io.WriteString(w, "part")
			_ = http.NewResponseController(w).Flush()
		}
		select {
		case <-r.Context().Done():
			gone.Add(1)
		case <-time.After(20 * time.Second):
		}
	})
	return httptest.NewServer(mux)
}

// echo sends each message of a WebSocket back. For the text "request" it says what the handshake had, and what comes
// after a ! is a frame itself.
func echo(w http.ResponseWriter, r *http.Request) {
	request := received(r)
	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")) //nolint:gosec // as above
	fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
		base64.StdEncoding.EncodeToString(sum[:]))
	for {
		opcode, payload, err := shortFrame(rw.Reader)
		if err != nil {
			return
		}
		raw, isRaw := strings.CutPrefix(string(payload), "!")
		switch {
		case isRaw:
			_, err = io.WriteString(conn, raw)
		case string(payload) == "request":
			err = writeFrame(conn, opcode, []byte(request))
		default:
			err = writeFrame(conn, opcode, payload)
		}
		const closing = 0x88
		if err != nil || opcode == closing {
			return
		}
	}
}

// shortFrame reads a frame of a client that has less than 126 bytes.
func shortFrame(r *bufio.Reader) (byte, []byte, error) {
	head := make([]byte, 6)
	if _, err := io.ReadFull(r, head); err != nil {
		return 0, nil, err
	}
	payload := make([]byte, head[1]&0x7f)
	_, err := io.ReadFull(r, payload)
	for i := range payload {
		payload[i] ^= head[2+i%4]
	}
	return head[0], payload, err
}

func writeFrame(w net.Conn, opcode byte, payload []byte) error {
	head := []byte{opcode, byte(len(payload))}
	if len(payload) > 125 {
		head = []byte{opcode, 126, byte(len(payload) >> 8), byte(len(payload))}
	}
	_, err := w.Write(append(head, payload...))
	return err
}

// freePort is a port that nobody has, for the server of tauri-plugin-localhost.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// The numbers that Tauri puts into a page and its policy are other ones for each answer.
var nonce = regexp.MustCompile(`nonce-\d+|nonce="\d+"`)

// localhostPlugin asks the server of tauri-plugin-localhost, as a program that is not a browser.
func localhostPlugin(r *run) {
	ask := func(name, request string) {
		r.step(name, func() error {
			var port string
			for _, v := range r.app.opts.extraEnv {
				if p, ok := strings.CutPrefix(v, "PARITY_LOCALHOST="); ok {
					port = p
				}
			}
			c, err := net.DialTimeout("tcp", "localhost:"+port, 10*time.Second)
			if err != nil {
				return err
			}
			defer c.Close()
			if err := c.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
				return err
			}
			method, rest, _ := strings.Cut(request, "\n")
			if _, err := io.WriteString(c, method+" HTTP/1.1\r\nHost: localhost\r\n"+strings.ReplaceAll(rest, "\n", "\r\n")); err != nil {
				return err
			}
			req := &http.Request{Method: strings.Fields(method)[0]}
			answer, err := http.ReadResponse(bufio.NewReader(c), req)
			if err != nil {
				return err
			}
			defer answer.Body.Close()
			body, err := io.ReadAll(answer.Body)
			if err != nil {
				return err
			}
			header := map[string]any{}
			for k, v := range answer.Header {
				header[k] = strings.Join(v, "|")
			}
			if policy := answer.Header.Get("Content-Security-Policy"); policy != "" { // its parts are in no order
				parts := strings.Split(nonce.ReplaceAllString(policy, "nonce"), "; ")
				slices.Sort(parts)
				header["Content-Security-Policy"] = strings.Join(parts, "; ")
			}
			if _, err := http.ParseTime(answer.Header.Get("Date")); err == nil {
				header["Date"] = "a time"
			}
			body = nonce.ReplaceAll(body, []byte("nonce"))
			if header["Content-Type"] == "text/html" && header["Content-Length"] != nil { // It counts the digits of the numbers too.
				header["Content-Length"] = "that of the page"
			}
			r.putFactMap("localhost", map[string]any{"status": answer.Status, "header": header, "transfer": strings.Join(answer.TransferEncoding, ","),
				"size": len(body), "body": fmt.Sprintf("%x", sha256.Sum256(body))})
			return nil
		})
	}
	ask("localhost-index", "GET /\n\n")
	ask("localhost-query", "GET /index.html?keep=1\n\n")
	ask("localhost-script", "GET /app.js\n\n")
	ask("localhost-escaped", "GET /%61pp.js\n\n")
	ask("localhost-missing", "GET /no/such/page\n\n")
	ask("localhost-head", "HEAD /\n\n")
	ask("localhost-post", "POST /tray.png\nContent-Length: 3\n\nabc")
}

func networkPlugins(r *run) {
	var gone atomic.Int32
	server := networkServer(&gone)
	defer server.Close()
	r.address = server.Listener.Addr().String()
	ask := func(name, fact, op string, args map[string]any) {
		r.step(name, func() error {
			_, err := r.ask(fact, op, args)
			return err
		})
	}

	const size = 20000
	file := func(name string) string {
		if r.storage == nil { // while the steps are only counted
			return name
		}
		return filepath.Join(r.storage.root, name)
	}
	if r.storage != nil {
		if err := os.WriteFile(file("upload.txt"), []byte(strings.Repeat("0123456789", size/10)), 0o600); err != nil {
			r.step("upload-file", func() error { return err })
			return
		}
	}
	transfer := func(name, function, path, file string, size int, last any, headers map[string]string) {
		ask(name, "transfer", "transfer", map[string]any{"name": function, "url": server.URL + path, "path": file, "size": size, "last": last, "headers": headers})
	}
	transfer("upload", "upload", "/ok?a=b", file("upload.txt"), size, nil, map[string]string{"X-A": "b", "content-type": "text/plain"})
	transfer("upload-wrong-header", "upload", "/ok", file("upload.txt"), 0, nil, map[string]string{"X-A": "é"})
	transfer("upload-put", "upload", "/ok", file("upload.txt"), size, "PUT", nil)
	transfer("upload-refused", "upload", "/full", file("upload.txt"), 0, nil, nil)
	transfer("upload-missing-file", "upload", "/ok", file("missing.txt"), 0, nil, nil)
	transfer("upload-wrong-method", "upload", "/ok", file("upload.txt"), 0, "GET", nil)
	download := func(name string, body any) {
		r.step(name, func() error {
			_, err := r.ask("transfer", "transfer", map[string]any{"name": "download", "url": server.URL + "/ok", "path": file(name + ".txt"), "last": body, "headers": map[string]string{"X-A": "b"}})
			if data, err := os.ReadFile(file(name + ".txt")); err == nil {
				r.putFact("written", string(data))
			}
			return err
		})
	}
	download("download", nil)
	download("download-with-body", "a body")
	transfer("download-missing", "download", "/none", file("none.txt"), 0, nil, nil)
	transfer("download-wrong-url", "download", " x", file("none.txt"), 0, nil, nil)

	address := "ws" + strings.TrimPrefix(server.URL, "http")
	open := func(name, path string, options map[string]any) {
		ask(name, "socket", "socketOpen", map[string]any{"url": address + path, "options": options})
	}
	send := func(name string, message any, answers int) {
		ask(name, "socket", "socketSend", map[string]any{"message": message, "answers": answers})
	}
	message := func(kind string, data any) map[string]any { return map[string]any{"type": kind, "data": data} }
	bytes := func(s string) []int {
		out := []int{}
		for _, b := range []byte(s) {
			out = append(out, int(b))
		}
		return out
	}
	open("socket-not-there", "/none", nil)
	open("socket-no-socket", "/ok", nil)
	open("socket-wrong-option", "/echo", map[string]any{"maxFrameSize": "a"})
	open("socket-header-text", "/echo", map[string]any{"headers": map[string]string{"X-A": "é"}})
	open("socket-open", "/echo", map[string]any{"headers": map[string]string{"X-A": "b", "Origin": "null"}, "maxMessageSize": 1000})
	send("socket-request", "request", 1)
	send("socket-text", "한국어", 1)
	send("socket-bytes", bytes("\x00\xff"), 1)
	send("socket-ping", message("Ping", bytes("a")), 2) // the echo, and the echo of the answer to it
	send("socket-unknown", message("text", "a"), 0)
	send("socket-close", message("Close", map[string]any{"code": 1000, "reason": "bye"}), 1)
	send("socket-closed", "a", 0)
	open("socket-open-again", "/echo", map[string]any{"maxMessageSize": 3})
	send("socket-too-long", "four", 1)
	open("socket-open-third", "/echo", nil)
	send("socket-broken", bytes("!\xc1\x00"), 1)

	fetchSteps(r, server.URL, &gone, ask)
}

// cookieFile is where the plugin http keeps the cookies.
func (r *run) cookieFile() string {
	folder, _ := os.UserCacheDir()
	if d := r.storage; d != nil && d.home != "" {
		switch runtime.GOOS {
		case "darwin":
			folder = filepath.Join(d.home, "Library", "Caches")
		case "windows":
			folder = d.localAppData
		default:
			folder = filepath.Join(d.home, ".cache")
		}
	}
	return filepath.Join(folder, parityIdentifier, ".cookies")
}

func fetchSteps(r *run, server string, gone *atomic.Int32, ask func(name, fact, op string, args map[string]any)) {
	type object = map[string]any
	fetch := func(name, url string, options object) {
		ask(name, "fetched", "fetched", object{"url": url, "options": options})
	}
	// cookies waits until the file has, or has no longer, the cookie that is kept.
	cookies := func(name string, kept bool) {
		r.step(name, func() error {
			for range 100 {
				time.Sleep(50 * time.Millisecond)
				data, err := os.ReadFile(r.cookieFile())
				if err != nil || strings.Contains(string(data), "kept") != kept {
					continue
				}
				var list []map[string]any
				if err := json.Unmarshal(data, &list); err != nil {
					return err
				}
				for _, c := range list {
					at, _ := c["expires"].(map[string]any)
					_, err := time.Parse("2006-01-02T15:04:05Z", fmt.Sprint(at["AtUtc"]))
					c["expires"] = fmt.Sprint(len(at), " ", err)
				}
				r.putFactMap("cookies", list)
				r.putFact("cookies.count", len(list))
				return nil
			}
			return errors.New("the file of the cookies did not change")
		})
	}
	// left waits until the server has noticed that nobody wants its answer any more.
	left := func(name string, args object) {
		r.step(name, func() error {
			before := gone.Load()
			_, err := r.ask("fetched", "fetched", args)
			for i := 0; i < 100 && gone.Load() == before; i++ {
				time.Sleep(50 * time.Millisecond)
			}
			r.putFact("left", gone.Load() > before)
			return err
		})
	}

	fetch("fetch", server+"/ok?a=b#c", object{"headers": object{"X-A": "b", "X-Latin": "ä", "cookie": "own=1", "Sec-Own": "1", "Origin": "http://own"}})
	fetch("fetch-denied", server+"/denied", nil)
	fetch("fetch-not-allowed", "http://localhost:1/ok", nil)
	fetch("fetch-wrong-scheme", "ftp://127.0.0.1/ok", nil)
	fetch("fetch-nobody", "http://127.0.0.1:1/ok", nil)
	fetch("fetch-post", server+"/ok", object{"method": "POST"})
	fetch("fetch-post-text", server+"/ok", object{"method": "POST", "body": "한국어"})
	ask("fetch-put-bytes", "fetched", "fetched", object{"url": server + "/ok", "options": object{"method": "PUT", "headers": object{"range": "bytes=0-1"}}, "bytes": []int{0, 255, 10}})
	fetch("fetch-delete", server+"/ok", object{"method": "delete"})
	fetch("fetch-head", server+"/ok", object{"method": "HEAD"})
	fetch("fetch-answer", server+"/answer", nil)
	cookies("fetch-cookies", true)
	fetch("fetch-with-cookie", server+"/ok", nil)
	fetch("fetch-redirect", server+"/hop", object{"method": "POST", "body": "text"})
	fetch("fetch-no-redirect", server+"/hop", object{"maxRedirections": 0})
	fetch("fetch-loop", server+"/loop", object{"maxRedirections": 3})
	fetch("fetch-nothing", server+"/forget", nil)
	cookies("fetch-cookies-gone", false)
	fetch("fetch-data", "data:text/plain;charset=UTF-8;base64,7ZWc", nil)
	fetch("fetch-wrong-data", "data:text/plain;base64,7", nil)
	fetch("fetch-proxy", "http://parity.invalid/ok", object{"proxy": object{"http": object{"url": server, "basicAuth": object{"username": "me", "password": "pw"}}}})
	fetch("fetch-no-proxy", server+"/ok", object{"proxy": object{"all": object{"url": "http://127.0.0.1:1", "noProxy": "127.0.0.0/8"}}})
	fetch("fetch-wrong-proxy", server+"/ok", object{"proxy": object{"all": "http://["}})
	fetch("fetch-danger", server+"/ok", object{"danger": object{"acceptInvalidCerts": true, "acceptInvalidHostnames": false}})
	fetch("fetch-wrong-option", server+"/ok", object{"connectTimeout": "a"})
	left("fetch-abort", object{"url": server + "/slow", "abort": true})
	left("fetch-first-part", object{"url": server + "/slow?part", "first": true})

	localhostPlugin(r)
}
