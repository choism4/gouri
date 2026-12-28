package reqwest

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	nethttp "net/http"
	"strings"
	"testing"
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
	c := chunkReader{next: initialRead}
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
