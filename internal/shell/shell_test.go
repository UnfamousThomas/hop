package shell

import (
	"strings"
	"testing"
)

func TestQuote(t *testing.T) {
	tests := []struct{ sh, in, want string }{
		{Bash, "plain", "'plain'"},
		{Bash, "it's", `'it'\''s'`},
		{Zsh, "a b$c", "'a b$c'"},
		{Pwsh, "it's", "'it''s'"},
	}
	for _, tc := range tests {
		if got := Quote(tc.sh, tc.in); got != tc.want {
			t.Errorf("Quote(%s, %q) = %s, want %s", tc.sh, tc.in, got, tc.want)
		}
	}
}

func TestExports(t *testing.T) {
	set := map[string]string{"B": "2", "A": "1"}
	if got, want := Exports(Bash, set, []string{"Z"}), "export A='1'\nexport B='2'\nunset Z\n"; got != want {
		t.Errorf("bash:\n%s\nwant:\n%s", got, want)
	}
	want := "$env:A = '1'\n$env:B = '2'\nRemove-Item Env:Z -ErrorAction SilentlyContinue\n"
	if got := Exports(Pwsh, set, []string{"Z"}); got != want {
		t.Errorf("pwsh:\n%s\nwant:\n%s", got, want)
	}
}

func TestInit(t *testing.T) {
	for _, sh := range []string{Bash, Zsh, Pwsh} {
		got, err := Init(sh, "# completion\n")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got, "HOP_EVAL_FILE") || !strings.HasSuffix(got, "# completion\n") {
			t.Errorf("%s script incomplete:\n%s", sh, got)
		}
	}
	if s, _ := Init(Zsh, ""); !strings.Contains(s, "HOP_SHELL=zsh") {
		t.Error("zsh wrapper must announce zsh")
	}
	if _, err := Init("fish", ""); err == nil {
		t.Error("expected error for unsupported shell")
	}
}
