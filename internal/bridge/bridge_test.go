package bridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFrames(t *testing.T) {
	var b bytes.Buffer
	WriteFrame(&b, []byte(`{"a":1}`))
	if b.Bytes()[0] != 7 || b.Bytes()[1] != 0 {
		t.Fatal("length must be little-endian")
	}
	got, err := ReadFrame(&b)
	if err != nil || string(got) != `{"a":1}` {
		t.Fatal(got, err)
	}
	if _, err := ReadFrame(bytes.NewReader([]byte{0xff, 0xff, 0xff, 0x7f})); err == nil {
		t.Fatal("huge frame accepted")
	}
}

// End to end: fake extension <-> RunHost <-> socket <-> Bridge.Call.
func TestBridgeRoundTrip(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "dh")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "hand.sock")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := New("", "")
	if err := b.Listen(ctx, sock); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(sock); fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode %v", fi.Mode().Perm())
	}
	if _, err := b.Call(ctx, "", map[string]any{"op": "ping"}); err != ErrNoChrome {
		t.Fatalf("want ErrNoChrome, got %v", err)
	}
	chromeIn, hostIn := io.Pipe()   // Chrome writes -> host stdin
	hostOut, chromeOut := io.Pipe() // host stdout -> Chrome reads
	go RunHost(sock, chromeIn, chromeOut)
	WriteFrame(hostIn, []byte(`{"hello":true,"profile":"p-abc123","ext":"0.1.0"}`))
	go func() { // the fake extension answers every op
		for {
			f, err := ReadFrame(hostOut)
			if err != nil {
				return
			}
			var m map[string]any
			json.Unmarshal(f, &m)
			r, _ := json.Marshal(map[string]any{"id": m["id"], "ok": true, "result": "did " + m["op"].(string), "url": "https://example.com/"})
			WriteFrame(hostIn, r)
		}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for len(b.Profiles()) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if p := b.Profiles(); len(p) != 1 || p[0].ID != "p-abc123" {
		t.Fatalf("profiles %v", p)
	}
	r, err := b.Call(ctx, "", map[string]any{"op": "read"})
	if err != nil || !r.OK || string(r.Result) != `"did read"` || r.URL != "https://example.com/" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := b.Call(ctx, "other", map[string]any{"op": "read"}); err == nil || !strings.Contains(err.Error(), "no connected profile") {
		t.Fatal(err)
	}
}

func TestBadHelloIsDropped(t *testing.T) {
	dir, _ := os.MkdirTemp("/tmp", "dh")
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "s")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := New("", "")
	b.Listen(ctx, sock)
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte(`{"hello":true,"profile":"../../etc"}` + "\n"))
	_, err = bufio.NewReader(c).ReadByte()
	if err == nil || len(b.Profiles()) != 0 {
		t.Fatal("bad profile id accepted")
	}
}
