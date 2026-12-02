// Package policy decides what Dunhand may do: which actions are read-only, which need the user's
// approval, which are never allowed, and whether the kill switch is on. Every check here runs in the
// Go process; nothing in a tool's arguments can switch a check off.
package policy

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
)

// Class says how much an action can change.
type Class int

const (
	ReadOnly Class = iota // looks, waits or scrolls; never asks
	SiteAct               // changes something on the page that is open now (click, type …)
	Navigate              // loads a URL; needs approval for the target site
)

// StepClass returns the class of a browser_act step op, and false for an unknown op.
func StepClass(op string) (Class, bool) {
	switch op {
	case "text", "wait", "load", "sleep", "scroll":
		return ReadOnly, true
	case "click", "type", "select", "check", "key", "back":
		return SiteAct, true
	case "open", "nav":
		return Navigate, true
	}
	return 0, false
}

// ErrBlocked marks an action that is on the hard block list. No dialog is shown and no allowance helps.
var ErrBlocked = errors.New("blocked")

type blockRule struct {
	re  *regexp.Regexp
	why string
}

// commandBlocks is a short, honest list of patterns that are refused outright. It is NOT complete:
// a determined command can still do harm, which is why every command also needs the user's approval.
var commandBlocks = []blockRule{
	{regexp.MustCompile(`(^|[;&|(\s/'"])sudo['"]?(\s|$)`), "uses sudo"},
	{regexp.MustCompile(`(^|[;&|(\s])su(\s+-|\s+root|\s*$)`), "switches user"},
	{regexp.MustCompile(`(^|[;&|(\s])doas(\s|$)`), "uses doas"},
	{regexp.MustCompile(`\brm\s+(-[a-zA-Z]*\s+)*-[a-zA-Z]*[rR][a-zA-Z]*\s+(-[a-zA-Z]*\s+)*("|')?(/|~|\$HOME|\$\{HOME\}|/\*|~/\*|/Users|/System|/Library|/Applications)("|')?(/?\*?)?(\s|$|;|&|\|)`), "deletes a whole system or home folder"},
	{regexp.MustCompile(`\b(curl|wget|fetch)\b[^|;&]*\|\s*(sudo\s+)?(ba|z|da|k|fi)?sh\b`), "pipes a download into a shell"},
	{regexp.MustCompile(`\b(curl|wget)\b[^|;&]*\|\s*(python3?|perl|ruby|node)\b`), "pipes a download into an interpreter"},
	{regexp.MustCompile(`(ba|z)?sh\s+(-c\s+)?["']?\$\(\s*(curl|wget)`), "runs a downloaded script"},
	{regexp.MustCompile(`\bmkfs(\.\w+)?\b`), "formats a disk"},
	{regexp.MustCompile(`\bdiskutil\s+(erase\w*|zeroDisk|randomDisk|secureErase|partitionDisk)\b`), "erases a disk"},
	{regexp.MustCompile(`\bdd\b[^;&|]*\bof=/dev/`), "writes straight to a device"},
	{regexp.MustCompile(`:\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;\s*:`), "is a fork bomb"},
	{regexp.MustCompile(`\bchmod\s+(-[a-zA-Z]*\s+)*-[a-zA-Z]*R[a-zA-Z]*\s+[0-7]*7{2,3}\s+/(\s|$)`), "opens up the whole disk"},
	{regexp.MustCompile(`\bcsrutil\s+disable\b`), "turns off System Integrity Protection"},
	{regexp.MustCompile(`\bspctl\s+--master-disable\b`), "turns off Gatekeeper"},
	{regexp.MustCompile(`(security\s+(find|dump)-(generic|internet)-password|dump-keychain)`), "reads saved passwords"},
	{regexp.MustCompile(`\bdunhand\b[^;&|]*\b(resume|forget)\b`), "changes Dunhand's own safety settings"},
	{regexp.MustCompile(`(?i)Application(\\?\s|%20|['"]\s['"])?Support['"]?/+['"]?Dunhand`), "touches Dunhand's own settings folder"},
}

// CheckCommand returns an error wrapping ErrBlocked if cmd matches the hard block list.
func CheckCommand(cmd string) error {
	c := strings.Join(strings.Fields(cmd), " ")
	for _, r := range commandBlocks {
		if r.re.MatchString(c) {
			return fmt.Errorf("%w: this command %s", ErrBlocked, r.why)
		}
	}
	return nil
}

// SafeKeysOnSecret are the keys that may be pressed while a password or one-time-code field has focus:
// they move or submit, they never put characters into the field.
var safeKeysOnSecret = map[string]bool{"enter": true, "tab": true, "shift+tab": true, "escape": true, "esc": true,
	"arrowup": true, "arrowdown": true, "arrowleft": true, "arrowright": true, "up": true, "down": true, "left": true, "right": true}

// CheckKeyOnSecret refuses any key that could put text into a secret field.
func CheckKeyOnSecret(key string) error {
	if safeKeysOnSecret[strings.ToLower(strings.TrimSpace(key))] {
		return nil
	}
	return fmt.Errorf("%w: a password or one-time-code field has focus; Dunhand never types into those", ErrBlocked)
}

// ErrSecretField is returned for any type step that targets a password or one-time-code field.
var ErrSecretField = fmt.Errorf("%w: that is a password or one-time-code field, or a field inside an embedded frame Dunhand cannot check; you type those yourself", ErrBlocked)

// SiteOf validates a URL Dunhand may load and returns its site key (lowercase host without "www.").
// Only http and https are allowed; about:blank returns site "".
func SiteOf(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "about:blank" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("bad url: %v", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("%w: only http and https pages can be opened (got %q)", ErrBlocked, u.Scheme+":")
	}
	if u.User != nil {
		return "", fmt.Errorf("%w: URLs with a user name or password in them are refused", ErrBlocked)
	}
	h := u.Hostname()
	if h == "" {
		return "", errors.New("bad url: no host")
	}
	if err := plainHost(h); err != nil {
		return "", err
	}
	return SiteKey(h), nil
}

// plainHost refuses host names that could show one site in the approval dialog and load another:
// non-ASCII names (look-alike letters, invisible characters) and numbers Chrome would read as a
// different IP address (0x7f.1, 2130706433, 010.0.0.1).
func plainHost(h string) error {
	if net.ParseIP(h) != nil {
		return nil
	}
	for _, r := range h {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.') {
			return fmt.Errorf("%w: write the host name in plain ASCII (international names in their xn-- form)", ErrBlocked)
		}
	}
	labels := strings.Split(strings.TrimSuffix(h, "."), ".")
	last := strings.ToLower(labels[len(labels)-1])
	if last != "" && (last[0] >= '0' && last[0] <= '9') {
		return fmt.Errorf("%w: write IP addresses as four plain decimal numbers, like 192.168.1.10", ErrBlocked)
	}
	return nil
}

// SiteKey normalises a host name for allowances.
func SiteKey(host string) string {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	return strings.TrimPrefix(h, "www.")
}

// SiteFromPageURL is SiteOf for URLs reported by the browser; non-web pages map to "".
func SiteFromPageURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return SiteKey(u.Hostname())
}
