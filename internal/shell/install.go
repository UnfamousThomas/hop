package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	markerStart = "# >>> hop shell integration >>>"
	markerEnd   = "# <<< hop shell integration <<<"
)

// DetectLogin guesses the interactive shell: $SHELL on unix, pwsh on Windows.
func DetectLogin(getenv func(string) string) string {
	if runtime.GOOS == "windows" {
		return Pwsh
	}
	switch filepath.Base(getenv("SHELL")) {
	case "zsh":
		return Zsh
	case "pwsh":
		return Pwsh
	}
	return Bash
}

// RCFile returns the startup file that should load the integration.
func RCFile(sh, home string) (string, error) {
	switch sh {
	case Bash:
		return filepath.Join(home, ".bashrc"), nil
	case Zsh:
		return filepath.Join(home, ".zshrc"), nil
	case Pwsh:
		if runtime.GOOS == "windows" {
			return filepath.Join(home, "Documents", "PowerShell", "Microsoft.PowerShell_profile.ps1"), nil
		}
		return filepath.Join(home, ".config", "powershell", "Microsoft.PowerShell_profile.ps1"), nil
	}
	return "", fmt.Errorf("unsupported shell %q (want bash, zsh or pwsh)", sh)
}

// Block returns the marked snippet to put in the startup file.
func Block(sh string) string {
	var body string
	switch sh {
	case Zsh:
		body = "(( $+functions[compdef] )) || { autoload -Uz compinit && compinit; }\n" +
			"command -v hop >/dev/null 2>&1 && eval \"$(hop init zsh)\"\n"
	case Pwsh:
		body = "if (Get-Command hop -CommandType Application -ErrorAction SilentlyContinue) {\n" +
			"  hop init pwsh | Out-String | Invoke-Expression\n}\n"
	default:
		body = "command -v hop >/dev/null 2>&1 && eval \"$(hop init bash)\"\n"
	}
	return markerStart + "\n" + body + markerEnd + "\n"
}

// Install puts the block into the file, replacing an earlier hop block.
// It reports whether the file changed.
func Install(path, block string) (bool, error) {
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	content := string(old)
	var updated string
	if start, end, ok := findBlock(content); ok {
		updated = content[:start] + block + content[end:]
	} else {
		if content != "" && !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		if content != "" {
			content += "\n"
		}
		updated = content + block
	}
	if updated == string(old) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	return true, os.WriteFile(path, []byte(updated), mode)
}

// Installed reports whether the file contains the hop block.
func Installed(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	_, _, ok := findBlock(string(data))
	return ok
}

// Uninstall removes the hop block. It reports whether the file changed.
func Uninstall(path string) (bool, error) {
	old, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	content := string(old)
	start, end, ok := findBlock(content)
	if !ok {
		return false, nil
	}
	updated := strings.TrimRight(content[:start], "\n")
	if rest := content[end:]; rest != "" {
		updated += "\n" + strings.TrimLeft(rest, "\n")
	}
	if updated != "" && !strings.HasSuffix(updated, "\n") {
		updated += "\n"
	}
	return true, os.WriteFile(path, []byte(updated), 0o644)
}

// findBlock returns the byte range of the marked block including its last newline.
func findBlock(content string) (start, end int, ok bool) {
	start = strings.Index(content, markerStart)
	if start < 0 {
		return 0, 0, false
	}
	e := strings.Index(content[start:], markerEnd)
	if e < 0 {
		return 0, 0, false
	}
	end = start + e + len(markerEnd)
	if end < len(content) && content[end] == '\n' {
		end++
	}
	return start, end, true
}
