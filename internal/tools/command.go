package tools

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// CmdResult is the outcome of one command.
type CmdResult struct {
	Code   int
	Status string // "exit 0 in 1.2s", "killed: timeout after 60s", …
	Tail   string // last lines of combined output
}

const (
	keepBytes = 64 << 10
	tailLines = 80
	tailChars = 8000
)

// ring keeps only the last keepBytes written to it.
type ring struct {
	mu  sync.Mutex
	buf []byte
	cut bool
}

func (r *ring) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf = append(r.buf, p...)
	if len(r.buf) > keepBytes {
		r.buf = append([]byte(nil), r.buf[len(r.buf)-keepBytes:]...)
		r.cut = true
	}
	return len(p), nil
}

// Run runs cmd with shell (e.g. /bin/zsh -lc) in dir. The whole process group is killed on timeout
// or when ctx ends (kill switch, cancelled request).
func Run(ctx context.Context, shell []string, cmd, dir string, timeout time.Duration) CmdResult {
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	argv := append(append([]string{}, shell...), cmd)
	c := exec.CommandContext(tctx, argv[0], argv[1:]...)
	c.Dir = dir
	out := &ring{}
	c.Stdout, c.Stderr = out, out
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error {
		if c.Process != nil {
			syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	c.WaitDelay = 2 * time.Second
	start := time.Now()
	err := c.Run()
	took := time.Since(start).Round(100 * time.Millisecond)
	res := CmdResult{Tail: tail(out)}
	var ee *exec.ExitError
	switch {
	case tctx.Err() != nil && ctx.Err() == nil:
		res.Code, res.Status = -1, fmt.Sprintf("killed: timeout after %s", timeout)
	case ctx.Err() != nil:
		res.Code, res.Status = -1, "killed: "+context.Cause(ctx).Error()
	case err == nil:
		res.Status = fmt.Sprintf("exit 0 in %s", took)
	case errors.As(err, &ee):
		res.Code, res.Status = ee.ExitCode(), fmt.Sprintf("exit %d in %s", ee.ExitCode(), took)
	default:
		res.Code, res.Status = -1, "could not start: "+err.Error()
	}
	return res
}

func tail(r *ring) string {
	r.mu.Lock()
	s := strings.ToValidUTF8(string(r.buf), "?")
	cut := r.cut
	r.mu.Unlock()
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > tailLines {
		lines, cut = lines[len(lines)-tailLines:], true
	}
	s = strings.Join(lines, "\n")
	if len(s) > tailChars {
		s, cut = s[len(s)-tailChars:], true
	}
	if cut {
		s = "… (earlier output cut)\n" + s
	}
	if strings.TrimSpace(s) == "" {
		return "(no output)"
	}
	return s
}
