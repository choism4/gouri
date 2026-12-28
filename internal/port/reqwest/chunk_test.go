package reqwest

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/url"
)

func TestChunkWithBufferedHead(t *testing.T) {
	// The loopback server sent the head and 50,000 body bytes in
	// a single write. Pin the read boundary without relying on TCP timing.
	const size = 50000
	head := fmt.Sprintf("HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Length: %d\r\n\r\n", size)
	payload := strings.Repeat("0123456789", size/10)
	b := bufio.NewReaderSize(strings.NewReader(head+payload), initialRead)
	res, err := nethttp.ReadResponse(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	r := Response{Response: res}
	var reuse []byte
	for i, want := range []int{8131, 16384, 25485} {
		reuse, err = r.ReadChunk(reuse)
		if err != nil || len(reuse) != want || string(reuse) != payload[:want] {
			t.Fatalf("chunk %d: %d bytes, %v, want %d bytes", i, len(reuse), err, want)
		}
		payload = payload[want:]
	}
	if data, err := r.ReadChunk(reuse); err != io.EOF || data != nil {
		t.Fatalf("after body: %d bytes, %v", len(data), err)
	}
}

func TestChunkReadSize(t *testing.T) {
	c := readSize{next: initialRead}
	for _, tc := range []struct{ n, want int }{
		{8192, 16384}, {16384, 32768},
		{80, 32768}, {16384, 32768}, // a normal read interrupts a decrease
		{80, 32768}, {0, 16384}, {5, 16384}, {8, 8192},
		{1, 8192}, {3, 8192},
		{8192, 16384}, {16384, 32768}, {32768, 65536},
		{65536, 131072}, {131072, 262144}, {262144, maxRead}, {maxRead, maxRead},
		{5, maxRead}, {5, 131072},
	} {
		c.record(tc.n)
		if c.next != tc.want {
			t.Fatalf("after reading %d: next = %d, want %d", tc.n, c.next, tc.want)
		}
	}
}

type lastRead struct{ calls int }

func (r *lastRead) Read(b []byte) (int, error) {
	r.calls++
	if r.calls == 1 {
		return 0, nil
	}
	if r.calls == 2 {
		return copy(b, "tail"), io.ErrUnexpectedEOF
	}
	return 0, errors.New("read past error")
}

func TestChunkKeepsLastError(t *testing.T) {
	src := new(lastRead)
	r := Response{Response: &nethttp.Response{ProtoMajor: 1, Body: io.NopCloser(src)}}
	b, err := r.ReadChunk(nil)
	if err != nil || string(b) != "tail" {
		t.Fatalf("last data: %q, %v", b, err)
	}
	if b, err = r.ReadChunk(b); b != nil || err != io.ErrUnexpectedEOF || src.calls != 2 {
		t.Fatalf("last error: %q, %v (calls: %d)", b, err, src.calls)
	}
}

func TestChunkedProgress(t *testing.T) {
	s := newServer(t, func(path string) string {
		if path == "/redirect" {
			return redirect(302, "/chunks")
		}
		return "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nTrailer: X-End\r\n\r\n" +
			"1\r\na\r\n2;note=xx\r\nbc\r\n3\r\ndef\r\n5\r\nghijk\r\n7\r\nlmnopqr\r\n0\r\nX-End: yes\r\n\r\n"
	})
	for _, path := range []string{"/chunks", "/redirect"} {
		u, err := url.Parse("http://" + s.address + path)
		if err != nil {
			t.Fatal(err)
		}
		c := Client{NoProxy: true, HTTP2: true}
		r, err := c.Do(t.Context(), Request{Method: "GET", URL: u})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		for _, want := range []string{"a", "bc", "def", "ghijk", "lmnopqr"} {
			b, err := r.ReadChunk(nil)
			if string(b) != want || err != nil {
				t.Fatalf("%s: %q, %v, want %q", path, b, err, want)
			}
		}
		if _, err := r.ReadChunk(nil); err != io.EOF || r.Trailer.Get("X-End") != "yes" {
			t.Fatalf("%s: %v, trailers %v", path, err, r.Trailer)
		}
	}
}

func TestChunkBufferReuse(t *testing.T) {
	for _, tc := range []struct{ reads, room []int }{
		{[]int{8192, 10841, 24576, 25424}, []int{8192, 16384, 24576, 32768}},
		{[]int{8150, 5080, 3003, 8192, 16384, 15424}, []int{8192, 8192, 8192, 8192, 16384, 32768}},
		{[]int{8192, 9000, 100, 24476, 25524}, []int{8192, 16384, 24576, 24476, 32768}},
	} {
		c := readSize{next: initialRead}
		for i, n := range tc.reads {
			if got := c.room(); got != tc.room[i] {
				t.Fatalf("after %v: room %d, want %d", tc.reads[:i], got, tc.room[i])
			}
			c.record(n)
		}
	}
}

func TestChunkedPartial(t *testing.T) {
	// A size line doesn't guarantee that the corresponding bytes are
	// available. The JS client must see "ab" before asking for the rest.
	proceed := make(chan struct{}, 1)
	s := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		c, rw, err := nethttp.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		fmt.Fprint(rw, "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n9\r\nab")
		if err := rw.Flush(); err != nil {
			t.Error(err)
			return
		}
		select {
		case <-proceed:
		case <-time.After(5 * time.Second):
			t.Error("blocked waiting for the rest of the chunk")
			return
		}
		fmt.Fprint(c, "cdefghi\r\n1\r\nj\r\n0\r\n\r\n")
	}))
	defer s.Close()
	defer close(proceed)
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	r, err := (&Client{NoProxy: true}).Do(t.Context(), Request{Method: "GET", URL: u})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	data, err := r.ReadChunk(nil)
	if string(data) != "ab" || err != nil {
		t.Fatalf("first read: %q, %v", data, err)
	}
	proceed <- struct{}{}
	for _, want := range []string{"cdefghi", "j"} {
		data, err = r.ReadChunk(data)
		if string(data) != want || err != nil {
			t.Fatalf("read %q, %v, want %q", data, err, want)
		}
	}
	if _, err := r.ReadChunk(data); err != io.EOF {
		t.Fatalf("after body: %v", err)
	}
}

func TestChunkedReadModes(t *testing.T) {
	payload := strings.Repeat("abcdefg\r\n", 1<<15)
	s := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		c, _, err := nethttp.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		const head = "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n"
		switch r.URL.Path {
		case "/short":
			fmt.Fprint(c, head+"100\r\nabc")
		case "/early":
			fmt.Fprint(c, "HTTP/1.1 103 Early Hints\r\n\r\n"+head+"3\r\nabc\r\n0\r\n\r\n")
		default:
			fmt.Fprintf(c, "%s%x\r\n%s\r\n0\r\n\r\n", head, len(payload), payload)
		}
	}))
	defer s.Close()
	for _, path := range []string{"/chunks", "/body", "/early", "/short"} {
		t.Run(path[1:], func(t *testing.T) {
			u, err := url.Parse(s.URL + path)
			if err != nil {
				t.Fatal(err)
			}
			c := Client{NoProxy: true}
			r, err := c.Do(t.Context(), Request{Method: "GET", URL: u})
			if err != nil {
				t.Fatal(err)
			}
			defer r.Body.Close()
			if path == "/body" {
				b, err := io.ReadAll(r.Body)
				if err != nil || string(b) != payload {
					t.Fatalf("Body: %d bytes, %v", len(b), err)
				}
				return
			}
			var got strings.Builder
			var buf []byte
			for {
				buf, err = r.ReadChunk(buf)
				got.Write(buf)
				if err != nil {
					break
				}
			}
			want, wantErr := payload, io.EOF
			if path == "/short" {
				want, wantErr = "abc", io.ErrUnexpectedEOF
			}
			if path == "/early" {
				want = "abc"
			}
			if got.String() != want || !errors.Is(err, wantErr) {
				t.Fatalf("chunks: %d bytes, %v; want %d, %v", got.Len(), err, len(want), wantErr)
			}
		})
	}
}
