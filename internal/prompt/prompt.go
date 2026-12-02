// Package prompt shows Dunhand's approval dialog. On macOS it uses osascript's `display dialog`;
// the message and button labels are passed as separate argv items, never pasted into a script.
package prompt

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/dunhand/dunhand/internal/policy"
)

const allowOnce = "Allow once"

// Script is fixed text; user-visible strings arrive only through argv.
const Script = `on run argv
	set theMsg to item 1 of argv
	set theTitle to item 2 of argv
	set b1 to item 3 of argv
	set b2 to item 4 of argv
	activate
	if b2 is "" then
		set theButtons to {"Deny", b1}
	else
		set theButtons to {"Deny", b2, b1}
	end if
	try
		set r to display dialog theMsg with title theTitle buttons theButtons default button "Deny" cancel button "Deny" with icon caution giving up after 60
	on error
		return "Deny"
	end try
	if gave up of r then return "Deny"
	return button returned of r
end run`

// Dialog is the real prompter. Timeout is 60 s inside the dialog plus a little slack here.
type Dialog struct{}

// Args returns the exact osascript argument list for one dialog (exported for tests).
func Args(title, message, always string) []string {
	return []string{"-e", Script, "--", message, title, allowOnce, always}
}

func (Dialog) Ask(ctx context.Context, title, message, always string) policy.Choice {
	if runtime.GOOS != "darwin" {
		return policy.Deny // approval needs macOS; deny everywhere else
	}
	ctx, cancel := context.WithTimeout(ctx, 70*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", Args(title, message, always)...).Output()
	if err != nil {
		return policy.Deny
	}
	return Parse(string(out), always)
}

// Parse maps osascript's output to a Choice. Anything unexpected is Deny. An empty always label means
// the dialog had no "always" button.
func Parse(out, always string) policy.Choice {
	o := strings.TrimSpace(out)
	switch {
	case o == allowOnce:
		return policy.AllowOnce
	case always != "" && o == always:
		return policy.AllowAlways
	}
	return policy.Deny
}
