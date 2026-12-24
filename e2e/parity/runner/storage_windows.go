//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// logWebView2Info prints the normalized msedgewebview2.exe process tree
// (ProcessId, ParentProcessId, Name, CommandLine), relevant child environment
// variables, child stderr (checking for data-directory fallback warnings), and
// matching storage folders (both overridden and real OS LocalAppData).
func logWebView2Info(tag, bin string, pid int, dirs *storageDirs, childEnv []string, stderrText string) {
	if pid <= 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "storage[%s]: appPid=%d bin=%s\n", tag, pid, filepath.Base(bin))
	for _, key := range []string{"LOCALAPPDATA", "APPDATA", "USERPROFILE", "HOME", "CFFIXED_USER_HOME", "WEBVIEW2_USER_DATA_FOLDER"} {
		var vals []string
		for _, kv := range childEnv {
			k, v, ok := strings.Cut(kv, "=")
			if ok && strings.EqualFold(k, key) {
				vals = append(vals, redactStorageCmdline(v, dirs))
			}
		}
		if len(vals) > 0 {
			fmt.Fprintf(os.Stderr, "storage[%s]: env %s=%v\n", tag, key, vals)
		}
	}
	if s := strings.TrimSpace(stderrText); s != "" {
		hasResolveErr := strings.Contains(s, "failed to resolve the app local data directory")
		fmt.Fprintf(os.Stderr, "storage[%s]: stderrHasResolveErr=%v stderr=%s\n", tag, hasResolveErr, redactStorageCmdline(s, dirs))
	} else {
		fmt.Fprintf(os.Stderr, "storage[%s]: stderrHasResolveErr=false stderr=<empty>\n", tag)
	}
	script := fmt.Sprintf(`
$procs = Get-CimInstance Win32_Process | Select-Object ProcessId,ParentProcessId,Name,CommandLine
foreach ($p in $procs) {
  if ($p.ProcessId -eq %d -or $p.Name -eq 'msedgewebview2.exe') {
    Write-Output ("pid=" + $p.ProcessId + " ppid=" + $p.ParentProcessId + " name=" + $p.Name + " cmd=" + $p.CommandLine)
  }
}
`, pid)
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script).Output()
	if err != nil {
		fmt.Fprintf(os.Stderr, "storage[%s]: msedgewebview2 query failed: %v\n", tag, err)
	} else {
		lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
		printed := 0
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			// Always show the app process itself and main/user-data-dir browser processes.
			if strings.HasPrefix(line, fmt.Sprintf("pid=%d ", pid)) || !strings.Contains(line, "--type=") || strings.Contains(line, "--user-data-dir") {
				fmt.Fprintf(os.Stderr, "storage[%s]: proc %s\n", tag, redactStorageCmdline(line, dirs))
				printed++
				if printed >= 8 {
					break
				}
			}
		}
		if printed == 0 {
			fmt.Fprintf(os.Stderr, "storage[%s]: no msedgewebview2.exe found for pid %d\n", tag, pid)
		}
	}
	// Also report real OS LocalAppData/AppData candidates (SHGetKnownFolderPath ignores LOCALAPPDATA overrides)
	// and check for WebView2's default <exe>.WebView2 fallback beside either binary.
	realLocal := os.Getenv("LOCALAPPDATA")
	realApp := os.Getenv("APPDATA")
	realHome, _ := os.UserHomeDir()
	var found []string
	for _, cand := range storageCandidates("windows", realHome, realLocal, realApp, parityIdentifier, "") {
		if info, err := os.Stat(cand); err == nil {
			n := fmt.Sprintf("%s(mtime=%s)", normalizeStoragePath(cand, realHome, realLocal, realApp), info.ModTime().UTC().Format("15:04:05"))
			if !slices.Contains(found, n) {
				found = append(found, n)
			}
		}
	}
	slices.Sort(found)
	fmt.Fprintf(os.Stderr, "storage[%s]: realDirs=%v\n", tag, found)
	if bin != "" {
		dir := filepath.Dir(bin)
		if entries, err := os.ReadDir(dir); err == nil {
			var fallback []string
			for _, e := range entries {
				if strings.HasSuffix(strings.ToLower(e.Name()), ".webview2") {
					fallback = append(fallback, e.Name())
				}
			}
			if len(fallback) > 0 {
				fmt.Fprintf(os.Stderr, "storage[%s]: exeFallback=%v\n", tag, fallback)
			}
		}
	}
	if dirs != nil {
		fmt.Fprintf(os.Stderr, "storage[%s]: overrideDirs=%v\n", tag, existingStorageDirs("", dirs))
	}
	_ = filepath.Separator
}

func redactStorageCmdline(line string, dirs *storageDirs) string {
	s := line
	if dirs != nil {
		for _, pair := range [][2]string{
			{dirs.localAppData, "<override-localappdata>"},
			{dirs.appData, "<override-appdata>"},
			{dirs.home, "<override-home>"},
		} {
			if pair[0] != "" {
				s = strings.ReplaceAll(s, pair[0], pair[1])
				s = strings.ReplaceAll(s, strings.ReplaceAll(pair[0], "\\", "/"), pair[1])
			}
		}
	}
	realLocal := os.Getenv("LOCALAPPDATA")
	realApp := os.Getenv("APPDATA")
	realHome, _ := os.UserHomeDir()
	for _, pair := range [][2]string{
		{realLocal, "<real-localappdata>"},
		{realApp, "<real-appdata>"},
		{realHome, "<real-home>"},
	} {
		if pair[0] != "" {
			s = strings.ReplaceAll(s, pair[0], pair[1])
			s = strings.ReplaceAll(s, strings.ReplaceAll(pair[0], "\\", "/"), pair[1])
		}
	}
	return s
}
