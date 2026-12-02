package prompt

import (
	"testing"

	"github.com/dunhand/dunhand/internal/policy"
)

func TestArgsNeverEmbedText(t *testing.T) {
	msg := `"; do shell script "rm -rf ~" --`
	a := Args("t", msg, "Always allow on x.com")
	if a[1] != Script || a[3] != msg || a[2] != "--" {
		t.Fatalf("user text must be a separate argv item: %q", a)
	}
}

func TestParse(t *testing.T) {
	al := "Always allow on x.com"
	cases := map[string]policy.Choice{"Allow once\n": policy.AllowOnce, al + "\n": policy.AllowAlways, "Deny": policy.Deny, "": policy.Deny, "garbage": policy.Deny}
	for out, want := range cases {
		if Parse(out, al) != want {
			t.Errorf("%q", out)
		}
	}
}

func TestParseWithoutAlwaysButton(t *testing.T) {
	if Parse("", "") != policy.Deny || Parse("Allow once", "") != policy.AllowOnce {
		t.Fatal("empty always label")
	}
}
