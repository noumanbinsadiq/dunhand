// Package bridge connects the MCP process to the Dunhand Chrome extension.
//
//	Chrome extension ⇄ (native messaging, stdio) ⇄ dunhand --native-host ⇄ (unix socket) ⇄ dunhand (MCP)
//
// The socket lives in the per-user support folder (0700) and is itself 0600. There is no file mailbox.
package bridge

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Reply is what the extension sends back for one op.
type Reply struct {
	ID      int64           `json:"id"`
	OK      bool            `json:"ok"`
	Result  json.RawMessage `json:"result"`
	Error   string          `json:"error"`
	URL     string          `json:"url"`
	Dialogs []string        `json:"dialogs"`
}

// Profile is one connected Chrome profile.
type Profile struct {
	ID   string // random id the extension made for itself
	Name string // Chrome's own profile name when it can be found on disk
	Ext  string // extension version
}

func (p Profile) Label() string {
	if p.Name != "" {
		return p.Name + " (" + p.ID + ")"
	}
	return p.ID
}

// Browser is what the tools need; Bridge implements it and tests fake it.
type Browser interface {
	Call(ctx context.Context, profile string, op map[string]any) (Reply, error)
	Profiles() []Profile
}

type hand struct {
	conn    net.Conn
	prof    Profile
	wmu     sync.Mutex
	pmu     sync.Mutex
	pending map[int64]chan Reply
}

type Bridge struct {
	mu    sync.Mutex
	hands map[string]*hand
	seq   int64
	// ChromeDir is where Chrome keeps profiles, used only to find a profile's display name.
	ChromeDir string
	ExtID     string
}

func New(chromeDir, extID string) *Bridge {
	return &Bridge{hands: map[string]*hand{}, ChromeDir: chromeDir, ExtID: extID}
}

// Listen serves the unix socket at path until ctx ends.
func (b *Bridge) Listen(ctx context.Context, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	os.Remove(path) // a newer Dunhand takes over from a stale one
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return err
	}
	go func() { <-ctx.Done(); ln.Close(); os.Remove(path) }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				time.Sleep(100 * time.Millisecond)
				continue
			}
			go b.serve(c)
		}
	}()
	return nil
}

func (b *Bridge) serve(c net.Conn) {
	h := &hand{conn: c, pending: map[int64]chan Reply{}}
	defer func() {
		c.Close()
		b.mu.Lock()
		if b.hands[h.prof.ID] == h {
			delete(b.hands, h.prof.ID)
		}
		b.mu.Unlock()
		h.pmu.Lock()
		for id, ch := range h.pending {
			close(ch)
			delete(h.pending, id)
		}
		h.pmu.Unlock()
	}()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64<<10), 64<<20)
	for sc.Scan() {
		var hello struct {
			Hello   bool   `json:"hello"`
			Profile string `json:"profile"`
			Ext     string `json:"ext"`
		}
		line := sc.Bytes()
		if json.Unmarshal(line, &hello) == nil && hello.Hello {
			id := cleanID(hello.Profile)
			if id == "" {
				return
			}
			h.prof = Profile{ID: id, Ext: hello.Ext, Name: b.profileName(id)}
			b.mu.Lock()
			if old := b.hands[id]; old != nil && old != h {
				old.conn.Close()
			}
			b.hands[id] = h
			b.mu.Unlock()
			continue
		}
		var r Reply
		if json.Unmarshal(line, &r) != nil || r.ID == 0 {
			continue
		}
		h.pmu.Lock()
		ch := h.pending[r.ID]
		delete(h.pending, r.ID)
		h.pmu.Unlock()
		if ch != nil {
			ch <- r
		}
	}
}

func cleanID(s string) string {
	if len(s) == 0 || len(s) > 40 {
		return ""
	}
	for _, r := range s {
		if !(r == '-' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return ""
		}
	}
	return s
}

// profileName finds which Chrome profile folder holds this extension id in its storage and returns
// that profile's display name. Best effort; "" when unknown.
func (b *Bridge) profileName(id string) string {
	if b.ChromeDir == "" || b.ExtID == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(b.ChromeDir, "Local State"))
	if err != nil {
		return ""
	}
	var ls struct {
		Profile struct {
			InfoCache map[string]struct {
				Name string `json:"name"`
			} `json:"info_cache"`
		} `json:"profile"`
	}
	json.Unmarshal(raw, &ls)
	for dir, info := range ls.Profile.InfoCache {
		d := filepath.Join(b.ChromeDir, dir, "Local Extension Settings", b.ExtID)
		ents, _ := os.ReadDir(d)
		for _, e := range ents {
			data, err := os.ReadFile(filepath.Join(d, e.Name()))
			if err == nil && strings.Contains(string(data), id) {
				return info.Name
			}
		}
	}
	return ""
}

func (b *Bridge) Profiles() []Profile {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []Profile{}
	for _, h := range b.hands {
		out = append(out, h.prof)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ErrNoChrome is returned when no Chrome profile with the extension is connected.
var ErrNoChrome = errors.New("Chrome is not connected: open Google Chrome with the Dunhand extension loaded (chrome://extensions), then try again")

func (b *Bridge) pick(name string) (*hand, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.hands) == 0 {
		return nil, ErrNoChrome
	}
	if name == "" {
		if len(b.hands) == 1 {
			for _, h := range b.hands {
				return h, nil
			}
		}
		return nil, fmt.Errorf("several Chrome profiles are connected; pass profile= one of: %s", b.labels())
	}
	var found []*hand
	for _, h := range b.hands {
		if h.prof.ID == name || strings.EqualFold(h.prof.Name, name) {
			found = append(found, h)
		}
	}
	if len(found) == 1 {
		return found[0], nil
	}
	if len(found) > 1 {
		return nil, fmt.Errorf("profile name %q matches several profiles; use its id: %s", name, b.labels())
	}
	return nil, fmt.Errorf("no connected profile %q; connected: %s", name, b.labels())
}

func (b *Bridge) labels() string {
	v := []string{}
	for _, h := range b.hands {
		v = append(v, h.prof.Label())
	}
	sort.Strings(v)
	return strings.Join(v, ", ")
}

// Call sends one op to the extension in the chosen profile and waits for its reply.
func (b *Bridge) Call(ctx context.Context, profile string, op map[string]any) (Reply, error) {
	h, err := b.pick(profile)
	if err != nil {
		return Reply{}, err
	}
	b.mu.Lock()
	b.seq++
	id := b.seq
	b.mu.Unlock()
	msg := map[string]any{}
	for k, v := range op {
		msg[k] = v
	}
	msg["id"] = id
	data, _ := json.Marshal(msg)
	if len(data) > 900<<10 { // Chrome caps host→extension messages at 1 MB
		return Reply{}, errors.New("request too large")
	}
	ch := make(chan Reply, 1)
	h.pmu.Lock()
	h.pending[id] = ch
	h.pmu.Unlock()
	defer func() { h.pmu.Lock(); delete(h.pending, id); h.pmu.Unlock() }()
	h.wmu.Lock()
	_, err = h.conn.Write(append(data, '\n'))
	h.wmu.Unlock()
	if err != nil {
		return Reply{}, fmt.Errorf("lost Chrome: %v", err)
	}
	timeout := 60 * time.Second
	select {
	case r, ok := <-ch:
		if !ok {
			return Reply{}, errors.New("Chrome disconnected during the action")
		}
		return r, nil
	case <-ctx.Done():
		return Reply{}, context.Cause(ctx)
	case <-time.After(timeout):
		return Reply{}, errors.New("Chrome did not answer within 60 s")
	}
}

// ---------- native-messaging host mode (started by Chrome) ----------

// RunHost passes messages between Chrome (4-byte little-endian length + JSON on stdin/stdout) and the MCP
// process's socket (one JSON object per line). It exits when either side closes.
func RunHost(sock string, in io.Reader, out io.Writer) error {
	c, err := net.Dial("unix", sock)
	if err != nil {
		time.Sleep(2 * time.Second) // Dunhand's MCP server is not running; Chrome will retry later
		return fmt.Errorf("Dunhand is not running: %v", err)
	}
	defer c.Close()
	done := make(chan error, 2)
	go func() { // socket -> Chrome
		sc := bufio.NewScanner(c)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			if err := WriteFrame(out, sc.Bytes()); err != nil {
				done <- err
				return
			}
		}
		done <- sc.Err()
	}()
	go func() { // Chrome -> socket
		for {
			b, err := ReadFrame(in)
			if err != nil {
				done <- err
				return
			}
			if _, err := c.Write(append(b, '\n')); err != nil {
				done <- err
				return
			}
		}
	}()
	err = <-done
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

const maxFrame = 64 << 20

func ReadFrame(r io.Reader) ([]byte, error) {
	var l [4]byte
	if _, err := io.ReadFull(r, l[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(l[:])
	if n > maxFrame {
		return nil, fmt.Errorf("frame too large: %d", n)
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

func WriteFrame(w io.Writer, b []byte) error {
	var l [4]byte
	binary.LittleEndian.PutUint32(l[:], uint32(len(b)))
	if _, err := w.Write(append(l[:], b...)); err != nil {
		return err
	}
	return nil
}
