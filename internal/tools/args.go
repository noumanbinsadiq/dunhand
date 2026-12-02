package tools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/dunhand/dunhand/internal/policy"
)

// decode parses tool arguments strictly: unknown fields are an error, not ignored.
func decode(raw json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("invalid arguments: %v", err)
	}
	return nil
}

func checkLen(name, s string, max int) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("%s is not valid text", name)
	}
	if strings.ContainsRune(s, 0) {
		return fmt.Errorf("%s contains a NUL byte", name)
	}
	if len([]rune(s)) > max {
		return fmt.Errorf("%s is longer than %d characters", name, max)
	}
	return nil
}

func inRange(name string, v, lo, hi int) error {
	if v != 0 && (v < lo || v > hi) {
		return fmt.Errorf("%s must be between %d and %d", name, lo, hi)
	}
	return nil
}

type ReadArgs struct {
	Profile string `json:"profile,omitempty"`
	URL     string `json:"url,omitempty"`
	Filter  string `json:"filter,omitempty"`
	Find    string `json:"find,omitempty"`
	Max     int    `json:"max,omitempty"`
	All     bool   `json:"all,omitempty"`
}

func (a *ReadArgs) Validate() error {
	if a.URL != "" {
		if _, err := policy.SiteOf(a.URL); err != nil {
			return err
		}
	}
	return errors.Join(checkLen("profile", a.Profile, 80), checkLen("url", a.URL, 2000),
		checkLen("filter", a.Filter, 200), checkLen("find", a.Find, 200), inRange("max", a.Max, 1, 300))
}

type Step struct {
	Op       string  `json:"op"`
	URL      string  `json:"url,omitempty"`
	Ref      string  `json:"ref,omitempty"`
	Text     string  `json:"text,omitempty"`
	Selector string  `json:"selector,omitempty"`
	Value    *string `json:"value,omitempty"`
	Option   string  `json:"option,omitempty"`
	On       *bool   `json:"on,omitempty"`
	Key      string  `json:"key,omitempty"`
	Repeat   int     `json:"repeat,omitempty"`
	Dir      string  `json:"dir,omitempty"`
	To       string  `json:"to,omitempty"`
	Amount   int     `json:"amount,omitempty"`
	Clear    bool    `json:"clear,omitempty"`
	Submit   bool    `json:"submit,omitempty"`
	Gone     bool    `json:"gone,omitempty"`
	URLHas   string  `json:"urlhas,omitempty"`
	Timeout  int     `json:"timeout,omitempty"` // milliseconds
	Ms       int     `json:"ms,omitempty"`
	Max      int     `json:"max,omitempty"`
}

type ActArgs struct {
	Profile string `json:"profile,omitempty"`
	Tab     int    `json:"tab,omitempty"`
	Steps   []Step `json:"steps"`
}

var (
	refRe = regexp.MustCompile(`^e\d{1,7}$`)
	keyRe = regexp.MustCompile(`^((alt|option|ctrl|control|cmd|command|meta|shift)\+){0,3}([A-Za-z]+|[0-9]|F[0-9]{1,2}|[!-~])$`)
)

func (s Step) targets() int {
	n := 0
	for _, v := range []string{s.Ref, s.Text, s.Selector} {
		if v != "" {
			n++
		}
	}
	return n
}

// Validate checks one step's fields for its op.
func (s Step) Validate() error {
	if _, ok := policy.StepClass(s.Op); !ok {
		return fmt.Errorf("unknown op %q (use open, nav, back, click, type, select, check, scroll, key, wait, text, load or sleep)", s.Op)
	}
	if s.Ref != "" && !refRe.MatchString(s.Ref) {
		return fmt.Errorf("ref must look like e12 (from browser_read), got %q", s.Ref)
	}
	if err := errors.Join(checkLen("text", s.Text, 200), checkLen("selector", s.Selector, 300), checkLen("option", s.Option, 200),
		checkLen("urlhas", s.URLHas, 300), inRange("timeout", s.Timeout, 100, 30000), inRange("max", s.Max, 1, 20000),
		inRange("amount", s.Amount, 1, 5000), inRange("repeat", s.Repeat, 1, 20)); err != nil {
		return err
	}
	if s.targets() > 1 {
		return errors.New("give only one of ref, text or selector")
	}
	need := func(ok bool, msg string) error {
		if !ok {
			return errors.New(s.Op + " needs " + msg)
		}
		return nil
	}
	switch s.Op {
	case "open", "nav":
		if err := need(s.URL != "", "url"); err != nil {
			return err
		}
		if err := checkLen("url", s.URL, 2000); err != nil {
			return err
		}
		_, err := policy.SiteOf(s.URL)
		return err
	case "click", "select", "check":
		if err := need(s.targets() == 1, "a target: ref, text or selector"); err != nil {
			return err
		}
		if s.Op == "select" {
			return need(s.Option != "", "option")
		}
	case "type":
		if err := need(s.Value != nil, "value"); err != nil {
			return err
		}
		return checkLen("value", *s.Value, 5000)
	case "key":
		if err := need(s.Key != "", "key, e.g. \"Enter\" or \"cmd+a\""); err != nil {
			return err
		}
		if !keyRe.MatchString(s.Key) {
			return fmt.Errorf("key %q is not a key name or combo like cmd+a", s.Key)
		}
	case "scroll":
		if s.Dir != "" && s.Dir != "up" && s.Dir != "down" && s.Dir != "left" && s.Dir != "right" {
			return errors.New("scroll dir must be up, down, left or right")
		}
		if s.To != "" && s.To != "top" && s.To != "bottom" {
			return errors.New("scroll to must be top or bottom")
		}
	case "wait":
		return need(s.targets() == 1 || s.URLHas != "", "a target (ref, text, selector) or urlhas")
	case "sleep":
		if s.Ms < 1 || s.Ms > 10000 {
			return errors.New("sleep needs ms between 1 and 10000")
		}
	}
	return nil
}

func (a *ActArgs) Validate() error {
	if len(a.Steps) == 0 || len(a.Steps) > 25 {
		return errors.New("steps must hold 1 to 25 steps")
	}
	if a.Tab < 0 {
		return errors.New("tab must be a positive tab id")
	}
	for i, s := range a.Steps {
		if err := s.Validate(); err != nil {
			return fmt.Errorf("step %d: %v", i+1, err)
		}
	}
	return checkLen("profile", a.Profile, 80)
}

// Describe says what a step does, in plain words, for the approval dialog. Every value from the model is
// quoted with invisible characters escaped, and anything too long to show is counted, never silently cut.
func Describe(s Step) string { return describe(s, true) }

// LogDescribe is Describe for the activity log: it never writes the text that was typed, only its length.
func LogDescribe(s Step) string { return describe(s, false) }

func describe(s Step, showValue bool) string {
	tgt := s.Ref
	if s.Text != "" {
		tgt = policy.Show(s.Text, 80)
	} else if s.Selector != "" {
		tgt = "element " + policy.Show(s.Selector, 120)
	}
	switch s.Op {
	case "open", "nav":
		return "open " + policy.Show(s.URL, 300)
	case "back":
		return "go back one page"
	case "click":
		return "click " + tgt
	case "type":
		v := ""
		if s.Value != nil {
			v = *s.Value
		}
		shown := policy.Show(v, 300)
		if !showValue {
			shown = fmt.Sprintf("%d characters", len([]rune(v)))
		}
		where := "the focused field"
		if tgt != "" {
			where = tgt
		}
		x := fmt.Sprintf("type %s into %s", shown, where)
		if s.Clear {
			x = "clear and " + x
		}
		if s.Submit {
			x += ", then press Enter"
		}
		return x
	case "select":
		return fmt.Sprintf("choose %s in %s", policy.Show(s.Option, 80), tgt)
	case "check":
		if s.On != nil && !*s.On {
			return "uncheck " + tgt
		}
		return "check " + tgt
	case "key":
		x := "press " + s.Key
		if s.Repeat > 1 {
			x += fmt.Sprintf(" %d times", s.Repeat)
		}
		return x
	case "scroll":
		return "scroll " + firstOf(s.To, s.Dir, tgt, "down")
	case "wait":
		if s.URLHas != "" {
			return "wait until the address contains " + policy.Show(s.URLHas, 80)
		}
		if s.Gone {
			return "wait until " + tgt + " is gone"
		}
		return "wait for " + tgt
	case "text":
		return "read the page text"
	case "load":
		return "wait for the page to load"
	case "sleep":
		return fmt.Sprintf("pause %d ms", s.Ms)
	}
	return s.Op
}

func firstOf(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

type ShotArgs struct {
	Profile  string `json:"profile,omitempty"`
	Target   string `json:"target,omitempty"` // tab (default) | screen
	MaxWidth int    `json:"max_width,omitempty"`
}

func (a *ShotArgs) Validate() error {
	if a.Target != "" && a.Target != "tab" && a.Target != "screen" {
		return errors.New("target must be tab or screen")
	}
	return errors.Join(checkLen("profile", a.Profile, 80), inRange("max_width", a.MaxWidth, 320, 2000))
}

type CmdArgs struct {
	Cmd      string `json:"cmd"`
	Cwd      string `json:"cwd"`
	TimeoutS int    `json:"timeout_s,omitempty"`
}

func (a *CmdArgs) Validate() error {
	if strings.TrimSpace(a.Cmd) == "" {
		return errors.New("cmd is empty")
	}
	if a.Cwd == "" || !filepath.IsAbs(a.Cwd) {
		return errors.New("cwd must be an absolute folder path")
	}
	return errors.Join(checkLen("cmd", a.Cmd, 4000), checkLen("cwd", a.Cwd, 1000), inRange("timeout_s", a.TimeoutS, 1, 600))
}

type LogArgs struct {
	N int `json:"n,omitempty"`
}

type TabsArgs struct {
	Profile string `json:"profile,omitempty"`
}
