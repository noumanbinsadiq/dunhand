package policy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// Entry is one line of the activity log.
type Entry struct {
	Time     string `json:"time"`
	Tool     string `json:"tool"`
	Target   string `json:"target,omitempty"` // site or folder
	Action   string `json:"action"`           // plain words
	Decision string `json:"decision"`         // allowed, denied, blocked, read-only, stopped, error
	Result   string `json:"result,omitempty"`
}

func (en Entry) Line() string {
	t := en.Target
	if t != "" {
		t = " [" + t + "]"
	}
	r := ""
	if en.Result != "" {
		r = " → " + en.Result
	}
	return fmt.Sprintf("%s %s%s %s: %s%s", en.Time, en.Tool, t, en.Decision, en.Action, r)
}

var logMu sync.Mutex

const maxLog = 5 << 20

// Record appends one entry to activity.jsonl (0600). Errors are ignored: logging never blocks work.
func (e *Engine) Record(en Entry) {
	if en.Time == "" {
		en.Time = time.Now().Format("2006-01-02 15:04:05")
	}
	en.Action = Printable(clip(en.Action, 300))
	en.Result = Printable(clip(en.Result, 300))
	b, _ := json.Marshal(en)
	logMu.Lock()
	defer logMu.Unlock()
	p := e.path("activity.jsonl")
	if fi, err := os.Stat(p); err == nil && fi.Size() > maxLog {
		os.Rename(p, p+".1")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	f.Write(append(b, '\n'))
	f.Close()
}

// Recent returns the last n entries, oldest first.
func (e *Engine) Recent(n int) []Entry {
	logMu.Lock()
	defer logMu.Unlock()
	f, err := os.Open(e.path("activity.jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	// read at most the last 1 MiB
	if fi, err := f.Stat(); err == nil && fi.Size() > 1<<20 {
		f.Seek(fi.Size()-(1<<20), io.SeekStart)
	}
	b, _ := io.ReadAll(f)
	var out []Entry
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var en Entry
		if json.Unmarshal([]byte(strings.TrimSpace(sc.Text())), &en) == nil && en.Tool != "" {
			out = append(out, en)
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}
