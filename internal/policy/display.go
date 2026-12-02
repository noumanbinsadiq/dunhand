package policy

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// DialogMax is the most a dialog may say. A longer request is refused, never silently cut, so nothing the
// user approves can hide past the end of the dialog.
const DialogMax = 2000

// ErrTooLong is returned instead of asking when the request cannot be shown in full in one dialog.
var ErrTooLong = errors.New("this request is too long to show in full in the approval dialog, so it was not asked; " +
	"use fewer or shorter steps, or a shorter command")

var spaceRun = regexp.MustCompile(`[ \t\x{00a0}\x{2000}-\x{200a}\x{3000}]{4,}`)

func countSpaces(m string) string { return fmt.Sprintf("␣×%d", len([]rune(m))) }

// Show renders a value for a dialog: quoted, with newlines, control and invisible characters escaped, long
// runs of spaces counted (␣×40), and anything past n characters counted instead of silently dropped.
func Show(s string, n int) string {
	r := []rune(spaceRun.ReplaceAllStringFunc(s, countSpaces))
	if len(r) <= n {
		return strconv.Quote(string(r))
	}
	return strconv.Quote(string(r[:n])) + fmt.Sprintf("…(+%d more characters not shown)", len(r)-n)
}

// ShowCommand renders a shell command for the approval dialog exactly enough that nothing in it can hide:
// invisible characters are spelled out (⟦U+202E⟧), long runs of spaces and blank lines are counted.
// It returns ErrTooLong when the command cannot be shown in full.
func ShowCommand(cmd string) (string, error) {
	lines := strings.Split(cmd, "\n")
	if len(lines) > 40 {
		return "", ErrTooLong
	}
	var out []string
	blank := 0
	flush := func() {
		if blank == 1 {
			out = append(out, "")
		} else if blank > 1 {
			out = append(out, fmt.Sprintf("⟦%d blank lines⟧", blank))
		}
		blank = 0
	}
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			blank++
			continue
		}
		flush()
		out = append(out, visibleLine(l))
	}
	flush()
	s := strings.Join(out, "\n")
	if len([]rune(s)) > 1200 {
		return "", ErrTooLong
	}
	return s, nil
}

func visibleLine(l string) string {
	l = spaceRun.ReplaceAllStringFunc(l, countSpaces)
	var b strings.Builder
	for _, r := range l {
		if r == ' ' || (unicode.IsPrint(r) && r != ' ' && r != ' ') {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "⟦U+%04X⟧", r)
		}
	}
	return b.String()
}
