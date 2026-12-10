package shell

import (
	"fmt"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
)

const (
	Bash = "bash"
	Zsh  = "zsh"
	Pwsh = "pwsh"
)

func Detect() string {
	switch os.Getenv("HOP_SHELL") {
	case Bash, Zsh, Pwsh:
		return os.Getenv("HOP_SHELL")
	}
	if runtime.GOOS == "windows" {
		return Pwsh
	}
	return Bash
}

func Valid(sh string) bool { return sh == Bash || sh == Zsh || sh == Pwsh }

func Quote(sh, s string) string {
	if sh == Pwsh {
		return "'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func Exports(sh string, set map[string]string, unset []string) string {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(set)) {
		if sh == Pwsh {
			fmt.Fprintf(&b, "$env:%s = %s\n", k, Quote(sh, set[k]))
		} else {
			fmt.Fprintf(&b, "export %s=%s\n", k, Quote(sh, set[k]))
		}
	}
	for _, k := range slices.Sorted(slices.Values(unset)) {
		if sh == Pwsh {
			fmt.Fprintf(&b, "Remove-Item Env:%s -ErrorAction SilentlyContinue\n", k)
		} else {
			fmt.Fprintf(&b, "unset %s\n", k)
		}
	}
	return b.String()
}

const posixWrapper = `hop() {
  case "$1" in
    __complete|__completeNoDesc|completion|init|prompt|--help|-h|help)
      command hop "$@"; return $? ;;
  esac
  local __hop_f __hop_rc
  __hop_f="$(mktemp "${TMPDIR:-/tmp}/hop-eval.XXXXXX")" || return 1
  HOP_SHELL=@SHELL@ HOP_EVAL_FILE="$__hop_f" command hop "$@"
  __hop_rc=$?
  if [ -s "$__hop_f" ]; then . "$__hop_f"; fi
  rm -f "$__hop_f"
  return $__hop_rc
}
`

const pwshWrapper = `function hop {
  $exe = (Get-Command hop -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
  if ($args.Count -gt 0 -and @('__complete','__completeNoDesc','completion','init','prompt','--help','-h','help') -contains $args[0]) {
    & $exe @args
    return
  }
  $f = [System.IO.Path]::GetTempFileName()
  $env:HOP_SHELL = 'pwsh'
  $env:HOP_EVAL_FILE = $f
  try { & $exe @args } finally {
    Remove-Item Env:HOP_EVAL_FILE -ErrorAction SilentlyContinue
    Remove-Item Env:HOP_SHELL -ErrorAction SilentlyContinue
  }
  $code = $LASTEXITCODE
  if ((Get-Item $f).Length -gt 0) { Invoke-Expression (Get-Content $f -Raw) }
  Remove-Item $f -ErrorAction SilentlyContinue
  $global:LASTEXITCODE = $code
}
`

func Init(sh, completion string) (string, error) {
	switch sh {
	case Bash, Zsh:
		return strings.ReplaceAll(posixWrapper, "@SHELL@", sh) + completion, nil
	case Pwsh:
		return pwshWrapper + completion, nil
	}
	return "", fmt.Errorf("unsupported shell %q (want bash, zsh or pwsh)", sh)
}
