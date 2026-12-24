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

// logWebView2Info prints the normalized msedgewebview2.exe command lines and
// matching storage folders (both overridden and real OS LocalAppData) for
// diagnostics during the Windows storage scenario.
func logWebView2Info(tag, bin string, pid int, dirs *storageDirs) {
	if pid <= 0 {
		return
	}
	script := fmt.Sprintf(`
$procs = Get-CimInstance Win32_Process | Select-Object ProcessId,ParentProcessId,Name,CommandLine
$seen = @{}
$queue = New-Object System.Collections.Queue
$queue.Enqueue(%d)
while ($queue.Count -gt 0) {
  $cur = $queue.Dequeue()
  foreach ($p in $procs) {
    if ($p.ParentProcessId -eq $cur -and -not $seen.ContainsKey($p.ProcessId)) {
      $seen[$p.ProcessId] = $true
      $queue.Enqueue($p.ProcessId)
      if ($p.Name -eq 'msedgewebview2.exe') {
        Write-Output $p.CommandLine
      }
    }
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
			// Focus on the main browser process command line (and any with user-data-dir).
			if printed == 0 || strings.Contains(line, "--user-data-dir") || !strings.Contains(line, "--type=") {
				fmt.Fprintf(os.Stderr, "storage[%s]: cmdline=%s\n", tag, redactStorageCmdline(line, dirs))
				printed++
				if printed >= 3 {
					break
				}
			}
		}
		if printed == 0 {
			fmt.Fprintf(os.Stderr, "storage[%s]: no child msedgewebview2.exe found for pid %d\n", tag, pid)
		}
	}
	// Also report real OS LocalAppData/AppData candidates (SHGetKnownFolderPath ignores LOCALAPPDATA overrides)
	// and check for WebView2's default <exe>.WebView2 fallback beside either binary.
	realLocal := os.Getenv("LOCALAPPDATA")
	realApp := os.Getenv("APPDATA")
	realHome, _ := os.UserHomeDir()
	var found []string
	for _, cand := range storageCandidates("windows", realHome, realLocal, realApp, parityIdentifier, "") {
		if _, err := os.Stat(cand); err == nil {
			n := normalizeStoragePath(cand, realHome, realLocal, realApp)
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
