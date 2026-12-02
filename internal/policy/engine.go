package policy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Choice is the user's answer to an approval dialog.
type Choice int

const (
	Deny Choice = iota
	AllowOnce
	AllowAlways // "Always allow on <site>" or "Allow for this folder"
)

// Prompter shows an approval dialog. It must return Deny on timeout, error or cancelled ctx.
type Prompter interface {
	Ask(ctx context.Context, title, message, alwaysLabel string) Choice
}

// Engine holds Dunhand's safety state, all of it in one per-user folder.
type Engine struct {
	Dir    string
	Prompt Prompter
	ask    sync.Mutex // one dialog at a time
	file   sync.Mutex // allowances.json read-modify-write
}

func New(dir string, p Prompter) (*Engine, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	os.Chmod(dir, 0o700)
	return &Engine{Dir: dir, Prompt: p}, nil
}

func (e *Engine) path(name string) string { return filepath.Join(e.Dir, name) }

// ---------- kill switch ----------

// ErrStopped is returned by every tool while the STOP file exists.
var ErrStopped = errors.New("Dunhand is stopped (kill switch on). Run `dunhand resume` in Terminal to allow actions again")

func (e *Engine) Stopped() bool { _, err := os.Stat(e.path("STOP")); return err == nil }

func (e *Engine) Stop(reason string) error {
	if reason == "" {
		reason = "stopped by user"
	}
	return os.WriteFile(e.path("STOP"), []byte(time.Now().Format(time.RFC3339)+" "+reason+"\n"), 0o600)
}

func (e *Engine) Resume() error {
	err := os.Remove(e.path("STOP"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Guard returns a context that is cancelled as soon as the kill switch turns on.
func (e *Engine) Guard(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if e.Stopped() {
					cancel(ErrStopped)
					return
				}
			}
		}
	}()
	return ctx, func() { cancel(context.Canceled) }
}

// ---------- allowances ----------

type Allowances struct {
	Sites   map[string]string `json:"sites"`            // site -> when allowed
	Folders map[string]string `json:"folders"`          // absolute, symlink-resolved folder -> when allowed
	Screen  string            `json:"screen,omitempty"` // when whole-screen captures were always allowed
}

func (e *Engine) load() Allowances {
	a := Allowances{Sites: map[string]string{}, Folders: map[string]string{}}
	b, err := os.ReadFile(e.path("allowances.json"))
	if err == nil {
		json.Unmarshal(b, &a)
	}
	if a.Sites == nil {
		a.Sites = map[string]string{}
	}
	if a.Folders == nil {
		a.Folders = map[string]string{}
	}
	return a
}

func (e *Engine) save(a Allowances) error {
	b, _ := json.MarshalIndent(a, "", "  ")
	tmp := e.path(".allowances.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, e.path("allowances.json"))
}

func (e *Engine) Allowances() Allowances { e.file.Lock(); defer e.file.Unlock(); return e.load() }

func (e *Engine) SiteAllowed(site string) bool {
	if site == "" {
		return false
	}
	_, ok := e.Allowances().Sites[site]
	return ok
}

func (e *Engine) AllowSite(site string) error {
	e.file.Lock()
	defer e.file.Unlock()
	a := e.load()
	a.Sites[site] = time.Now().Format(time.RFC3339)
	return e.save(a)
}

// FolderAllowed reports whether dir is inside a folder the user allowed.
func (e *Engine) FolderAllowed(dir string) bool {
	d := ResolveDir(dir)
	for f := range e.Allowances().Folders {
		if d == f || strings.HasPrefix(d, strings.TrimSuffix(f, "/")+"/") {
			return true
		}
	}
	return false
}

func (e *Engine) AllowFolder(dir string) error {
	e.file.Lock()
	defer e.file.Unlock()
	a := e.load()
	a.Folders[ResolveDir(dir)] = time.Now().Format(time.RFC3339)
	return e.save(a)
}

// ScreenAllowed reports whether the user chose "Always allow screen captures".
func (e *Engine) ScreenAllowed() bool { return e.Allowances().Screen != "" }

func (e *Engine) allowScreen() error {
	e.file.Lock()
	defer e.file.Unlock()
	a := e.load()
	a.Screen = time.Now().Format(time.RFC3339)
	return e.save(a)
}

// Forget removes every allowance.
func (e *Engine) Forget() error {
	e.file.Lock()
	defer e.file.Unlock()
	return e.save(Allowances{Sites: map[string]string{}, Folders: map[string]string{}})
}

// ResolveDir cleans a folder path and resolves symlinks, so /tmp and /private/tmp are one folder.
func ResolveDir(dir string) string {
	d := filepath.Clean(dir)
	if r, err := filepath.EvalSymlinks(d); err == nil {
		d = r
	}
	return d
}

// ---------- approval ----------

// AskSites asks once for a batch of browser actions on the given sites. On "Always", every listed
// site is remembered. Returns false on deny, timeout or kill switch, and ErrTooLong (without asking)
// when the request cannot be shown in full.
func (e *Engine) AskSites(ctx context.Context, sites []string, plain string) (bool, error) {
	sort.Strings(sites)
	always := "Always allow on " + clip(strings.Join(sites, ", "), 40)
	if len(sites) > 1 {
		always = fmt.Sprintf("Always allow on these %d sites", len(sites))
	}
	msg := "Claude wants Dunhand to do this in Chrome on " + strings.Join(sites, ", ") + ":\n\n" + plain
	c, err := e.askOnce(ctx, "Dunhand — allow browser action?", msg, always)
	switch c {
	case AllowAlways:
		for _, s := range sites {
			e.AllowSite(s)
		}
		return true, nil
	case AllowOnce:
		return true, nil
	}
	return false, err
}

// AskFolder asks before running a command in dir. "Allow for this folder" is not offered for the
// whole disk, the home folder or its parents, or top-level system folders: those can only be allowed once.
func (e *Engine) AskFolder(ctx context.Context, dir, cmd string) (bool, error) {
	shown, err := ShowCommand(cmd)
	if err != nil {
		return false, err
	}
	always := "Allow for this folder"
	if BroadFolder(dir) {
		always = ""
	}
	msg := "Claude wants Dunhand to run this command in\n" + Show(dir, 300) + "\n\n" + shown +
		"\n\n(The command runs as you and is not limited to this folder.)"
	c, err := e.askOnce(ctx, "Dunhand — allow command?", msg, always)
	switch c {
	case AllowAlways:
		e.AllowFolder(dir)
		return true, nil
	case AllowOnce:
		return true, nil
	}
	return false, err
}

// AskScreen asks before capturing the whole screen, which can show any app, not only Chrome.
func (e *Engine) AskScreen(ctx context.Context) bool {
	msg := "Claude wants Dunhand to take a screenshot of your whole screen.\n\nIt can include every window that is visible now, not only Chrome."
	c, _ := e.askOnce(ctx, "Dunhand — allow screen capture?", msg, "Always allow screen captures")
	if c == AllowAlways {
		e.allowScreen()
	}
	return c != Deny
}

// BroadFolder reports folders too broad for "Allow for this folder": /, the home folder and its parents,
// and macOS top-level folders.
func BroadFolder(dir string) bool {
	d := ResolveDir(dir)
	if d == "/" {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil {
		h := ResolveDir(home)
		if d == h || strings.HasPrefix(h, d+"/") {
			return true
		}
	}
	return strings.Count(d, "/") == 1 || d == "/private/tmp" || d == "/private/var" || d == "/private/etc"
}

func (e *Engine) askOnce(ctx context.Context, title, msg, always string) (Choice, error) {
	msg = Printable(msg)
	if len([]rune(msg)) > DialogMax {
		return Deny, ErrTooLong
	}
	e.ask.Lock()
	defer e.ask.Unlock()
	if e.Stopped() || ctx.Err() != nil || e.Prompt == nil {
		return Deny, nil
	}
	c := e.Prompt.Ask(ctx, title, msg, always)
	if c == AllowAlways && always == "" {
		c = AllowOnce
	}
	if e.Stopped() || ctx.Err() != nil { // the kill switch went on while the dialog was open
		return Deny, nil
	}
	return c, nil
}

// Printable drops control characters (except newlines and tabs) so a dialog shows what it says.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, s)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// Clip shortens s to at most n runes, ending with "…" when cut.
func Clip(s string, n int) string { return clip(s, n) }
