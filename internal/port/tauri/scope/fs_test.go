// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package scope

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/glob"
)

type staticConfig struct {
	allow     []string
	forbid    []string
	requireDt *bool
}

func (c staticConfig) AllowedPaths() []string          { return c.allow }
func (c staticConfig) ForbiddenPaths() []string        { return c.forbid }
func (c staticConfig) RequireLiteralLeadingDot() *bool { return c.requireDt }

func TestPathIsEscapedUpstream(t *testing.T) {
	// Unix cases translated directly from tauri 2.12.7 src/scope/fs.rs tests::path_is_escaped.
	s := newEmptyForOS(false)
	if err := s.AllowDirectory("/home/tauri/**", false); err != nil {
		t.Fatal(err)
	}
	if !s.IsAllowed("/home/tauri/**") || !s.IsAllowed("/home/tauri/**/file") || s.IsAllowed("/home/tauri/anyfile") {
		t.Fatalf("case 1 failed")
	}

	s = newEmptyForOS(false)
	if err := s.AllowFile("/home/tauri/**"); err != nil {
		t.Fatal(err)
	}
	if !s.IsAllowed("/home/tauri/**") || s.IsAllowed("/home/tauri/**/file") || s.IsAllowed("/home/tauri/anyfile") {
		t.Fatalf("case 2 failed")
	}

	s = newEmptyForOS(false)
	if err := s.AllowDirectory("/home/tauri", true); err != nil {
		t.Fatal(err)
	}
	if err := s.ForbidDirectory("/home/tauri/**", false); err != nil {
		t.Fatal(err)
	}
	if s.IsAllowed("/home/tauri/**") || s.IsAllowed("/home/tauri/**/file") ||
		!s.IsAllowed("/home/tauri/**/inner/file") || !s.IsAllowed("/home/tauri/inner/folder/anyfile") ||
		!s.IsAllowed("/home/tauri/anyfile") {
		t.Fatalf("case 3 failed")
	}

	s = newEmptyForOS(false)
	if err := s.AllowDirectory("/home/tauri", true); err != nil {
		t.Fatal(err)
	}
	if err := s.ForbidFile("/home/tauri/**"); err != nil {
		t.Fatal(err)
	}
	if s.IsAllowed("/home/tauri/**") || !s.IsAllowed("/home/tauri/**/file") ||
		!s.IsAllowed("/home/tauri/**/inner/file") || !s.IsAllowed("/home/tauri/anyfile") {
		t.Fatalf("case 4 failed")
	}

	s = newEmptyForOS(false)
	if err := s.AllowDirectory("/home/tauri", false); err != nil {
		t.Fatal(err)
	}
	if !s.IsAllowed("/home/tauri/**") || s.IsAllowed("/home/tauri/**/file") ||
		s.IsAllowed("/home/tauri/**/inner/file") || !s.IsAllowed("/home/tauri/anyfile") {
		t.Fatalf("case 5 failed")
	}
}

func TestPushPatternGeneratedPathsAndWindowsVerbatim(t *testing.T) {
	// Unix
	m := map[string]*glob.Pattern{}
	if err := pushPattern(m, "/path/to/dir/", glob.New, false); err != nil {
		t.Fatal(err)
	}
	if err := pushPattern(m, "/path/to/dir/**", glob.New, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["/path/to/dir"]; !ok {
		t.Fatalf("missing /path/to/dir in %v", m)
	}
	if _, ok := m["/path/to/dir/**"]; !ok {
		t.Fatalf("missing /path/to/dir/** in %v", m)
	}

	// Windows verbatim disk stripping & root normalization (tested independently of host OS separator).
	if got := collectWindowsPathComponents(`\\?\C:\path\to\dir\`); got != `\\?\C:\path\to\dir` {
		t.Fatalf("collectWindowsPathComponents=%q", got)
	}
	if simplified, ok := stripVerbatimDisk(`\\?\C:\path\to\dir\**`); !ok || simplified != `C:\path\to\dir\**` {
		t.Fatalf("stripVerbatimDisk=%q ok=%v", simplified, ok)
	}
	if simplified, ok := stripVerbatimDisk(`\\?\C:`); !ok || simplified != `C:` {
		t.Fatalf("stripVerbatimDisk bare disk=%q ok=%v", simplified, ok)
	}
	if _, ok := stripVerbatimDisk(`\\?\C:foo`); ok {
		t.Fatalf("stripVerbatimDisk must NOT strip Prefix::Verbatim \\\\?\\C:foo")
	}
	if _, ok := stripVerbatimDisk(`\\?\UNC\localhost\c$\`); ok {
		t.Fatalf("stripVerbatimDisk must NOT strip verbatim UNC")
	}
	if got := ensureWindowsVerbatim(`C:\Windows\system.ini`); got != `\\?\C:\Windows\system.ini` {
		t.Fatalf("ensureWindowsVerbatim disk=%q", got)
	}
	if got := ensureWindowsVerbatim(`\\localhost\c$\Windows`); got != `\\?\UNC\localhost\c$\Windows` {
		t.Fatalf("ensureWindowsVerbatim UNC=%q", got)
	}
	// Lowercase \\?\unc\ is Prefix::Verbatim, NOT VerbatimUNC (rustc windows_prefix.rs:82).
	if p, hasRoot, rest := splitWindowsPrefix(`\\?\unc\server\share\file`); p != `\\?\unc` || !hasRoot || rest != `server\share\file` {
		t.Fatalf("splitWindowsPrefix lowercase unc = (%q, %v, %q)", p, hasRoot, rest)
	}
	// Windows glob matching tests require Windows path separator in internal/port/glob.
	if os.PathSeparator == '\\' {
		wm := map[string]*glob.Pattern{}
		if err := pushPattern(wm, `\\?\C:\path\to\dir`, glob.New, true); err != nil {
			t.Fatal(err)
		}
		if err := pushPattern(wm, `\\?\C:\path\to\dir\**`, glob.New, true); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`\\?\C:\path\to\dir`, `C:\path\to\dir`, `\\?\C:\path\to\dir\**`, `C:\path\to\dir\**`} {
			if _, ok := wm[want]; !ok {
				t.Fatalf("missing Windows pattern %q in %v", want, wm)
			}
		}
		ws := newEmptyForOS(true)
		if err := ws.AllowDirectory(`\\?\C:\`, true); err != nil {
			t.Fatal(err)
		}
		if !ws.IsAllowed(`C:\Windows`) || !ws.IsAllowed(`C:\NonExistentFile`) || ws.IsAllowed(`D:\home`) {
			t.Fatalf("windows verbatim disk root check failed")
		}
		if err := ws.AllowFile(`\\.\COM1`); err != nil {
			t.Fatal(err)
		}
		if !ws.IsAllowed(`\\.\COM1`) || ws.IsAllowed(`\\.\COM2`) {
			t.Fatalf("windows device namespace check failed")
		}
		if err := ws.AllowDirectory(`\\localhost\c$`, true); err != nil {
			t.Fatal(err)
		}
		if !ws.IsAllowed(`\\localhost\c$`) || !ws.IsAllowed(`\\localhost\c$\Windows`) || ws.IsAllowed(`\\localhost\d$`) {
			t.Fatalf("windows UNC check failed")
		}
	}
}

func TestEventNoDeadlocks(t *testing.T) {
	s := newEmptyForOS(false)
	var events []Event
	s.Once(func(ev Event) {
		events = append(events, ev)
		if err := s.AllowFile("/another-test-path"); err != nil {
			t.Error(err)
		}
	})
	if err := s.AllowFile("/test-path"); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Kind != EventPathAllowed || events[0].Path != "/test-path" {
		t.Fatalf("unexpected events: %+v", events)
	}
	if !s.IsAllowed("/another-test-path") {
		t.Fatal("queued re-entrant AllowFile did not apply")
	}
	s.listenersMu.Lock()
	remaining := len(s.listeners)
	s.listenersMu.Unlock()
	if remaining != 0 {
		t.Fatalf("Once listener was not unlistened: remaining=%d", remaining)
	}
}

func TestHiddenFilesCaseInsensitiveDotDotAndSymlinks(t *testing.T) {
	tmp := t.TempDir()
	realTmp, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		t.Fatal(err)
	}
	allowDir := filepath.Join(realTmp, "allow")
	secretDir := filepath.Join(realTmp, "secret")
	if err := os.MkdirAll(allowDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(secretDir, 0o755); err != nil {
		t.Fatal(err)
	}
	okFile := filepath.Join(allowDir, "Hello.txt")
	dotFile := filepath.Join(allowDir, ".env")
	secretFile := filepath.Join(secretDir, "key.pem")
	for _, f := range []string{okFile, dotFile, secretFile} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	linkToSecret := filepath.Join(allowDir, "escape.pem")
	if err := os.Symlink(secretFile, linkToSecret); err != nil {
		t.Fatal(err)
	}
	brokenLink := filepath.Join(allowDir, "broken")
	if err := os.Symlink(filepath.Join(allowDir, "missing.txt"), brokenLink); err != nil {
		t.Fatal(err)
	}

	s, err := New(nil, staticConfig{allow: []string{filepath.Join(allowDir, "**")}})
	if err != nil {
		t.Fatal(err)
	}
	// ASCII case-insensitive matching (glob::MatchOptions::default().case_sensitive == false).
	if !s.IsAllowed(filepath.Join(allowDir, "hello.txt")) {
		t.Fatal("expected case-insensitive match for hello.txt")
	}
	// Hidden files refused on Unix by default (require_literal_leading_dot == true).
	if runtime.GOOS != "windows" {
		if s.IsAllowed(dotFile) {
			t.Fatal("expected .env to be refused by default on Unix")
		}
	} else {
		if !s.IsAllowed(dotFile) {
			t.Fatal("expected .env to be allowed by default on Windows")
		}
	}
	// Symlink escaping to secret/ must be refused.
	if s.IsAllowed(linkToSecret) {
		t.Fatal("symlink escaping allow dir must be refused")
	}
	// Path traversal ".." must not match allowDir/** (normalizeComponents does not clean ..).
	if s.IsAllowed(filepath.Join(allowDir, "..", "secret", "key.pem")) {
		t.Fatal(".. traversal to secret must be refused")
	}
	// Explicit non-existent broken link inside allowDir matches target path (matching fs.rs:463-474).
	if !s.IsAllowed(brokenLink) {
		t.Fatal("broken symlink pointing inside allowDir matches target path in tauri fs.rs")
	}
	// Default newEmptyForOS(false) refuses dotfiles on Unix.
	sEmpty := newEmptyForOS(false)
	if err := sEmpty.AllowDirectory(allowDir, true); err != nil {
		t.Fatal(err)
	}
	if sEmpty.IsAllowed(dotFile) {
		t.Fatal("expected .env refused by default newEmptyForOS(false)")
	}
	// Invalid UTF-8 path must be refused.
	if s.IsAllowed(filepath.Join(allowDir, "bad\xffname")) {
		t.Fatal("invalid UTF-8 path must be refused")
	}

	// Explicitly allow dotfiles when RequireLiteralLeadingDot is false.
	falseVal := false
	sDot, err := New(nil, staticConfig{allow: []string{filepath.Join(allowDir, "**")}, requireDt: &falseVal})
	if err != nil {
		t.Fatal(err)
	}
	if !sDot.IsAllowed(dotFile) {
		t.Fatal("expected .env allowed when RequireLiteralLeadingDot=false")
	}

	// Managed Scopes wrapper.
	scopes := &Scopes{AssetProtocol: s}
	if err := scopes.ForbidFile(okFile); err != nil {
		t.Fatal(err)
	}
	if s.IsAllowed(okFile) || !s.IsForbidden(okFile) {
		t.Fatal("ForbidFile must override AllowDirectory")
	}
	// Ensure AllowedPatternStrings is sorted.
	pats := s.AllowedPatternStrings()
	if !slices.IsSorted(pats) {
		t.Fatalf("AllowedPatternStrings not sorted: %v", pats)
	}
}

func TestIsForbiddenReturnsTrueOnResolveError(t *testing.T) {
	s := newEmptyForOS(false)
	if err := s.AllowDirectory("/allow", true); err != nil {
		t.Fatal(err)
	}
	s.resolveFn = func(string, bool) (string, error) {
		return "", errors.New("simulated readlink/canonicalize error")
	}
	if !s.IsForbidden("/allow/file.txt") {
		t.Fatal("IsForbidden must return true when resolution fails")
	}
	if s.IsAllowed("/allow/file.txt") {
		t.Fatal("IsAllowed must return false when resolution fails")
	}
}

func TestPatternSnapshotsAreIndependent(t *testing.T) {
	s := newEmptyForOS(false)
	if err := s.AllowFile("/allow/ok.txt"); err != nil {
		t.Fatal(err)
	}
	if err := s.ForbidFile("/allow/deny.txt"); err != nil {
		t.Fatal(err)
	}
	other, err := glob.New("/unrelated/pattern")
	if err != nil {
		t.Fatal(err)
	}
	allowed := s.AllowedPatterns()
	if len(allowed) == 0 {
		t.Fatal("expected at least 1 allowed pattern, got 0")
	}
	for _, p := range allowed {
		*p = *other
	}
	if !s.IsAllowed("/allow/ok.txt") {
		t.Fatal("mutating AllowedPatterns() snapshot altered live scope decision")
	}
	forbidden := s.ForbiddenPatterns()
	if len(forbidden) == 0 {
		t.Fatal("expected at least 1 forbidden pattern, got 0")
	}
	for _, p := range forbidden {
		*p = *other
	}
	if !s.IsForbidden("/allow/deny.txt") {
		t.Fatal("mutating ForbiddenPatterns() snapshot altered live scope decision")
	}
}

func TestListenerPanicResetsEmittingFlag(t *testing.T) {
	s := newEmptyForOS(false)
	id := s.Listen(func(Event) { panic("boom") })
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected listener panic")
			}
		}()
		_ = s.AllowFile("/first")
	}()
	s.Unlisten(id)
	var seen []string
	s.Listen(func(ev Event) { seen = append(seen, ev.Path) })
	if err := s.AllowFile("/second"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] != "/second" {
		t.Fatalf("scope wedged after recovered listener panic: seen=%v", seen)
	}
}

func TestListenerSelfUnlistenAndPanicDrainsPending(t *testing.T) {
	s := newEmptyForOS(false)
	var selfID ScopeEventID
	calls := 0
	selfID = s.Listen(func(Event) {
		calls++
		s.Unlisten(selfID)
		panic("self-unlisten boom")
	})
	var seen []string
	s.Listen(func(ev Event) {
		seen = append(seen, ev.Path)
	})
	for _, p := range []string{"/first", "/second", "/third"} {
		func() {
			defer func() { _ = recover() }()
			_ = s.AllowFile(p)
		}()
	}
	s.pendingMu.Lock()
	pendingLen := len(s.pending)
	s.pendingMu.Unlock()
	if calls != 1 {
		t.Fatalf("panicking listener called %d times, want 1 (self-Unlisten must drain on unwind)", calls)
	}
	if pendingLen != 0 {
		t.Fatalf("pending actions left behind after panic: %d", pendingLen)
	}
	// Subsequent calls must continue delivering to surviving listeners.
	if len(seen) < 2 || seen[len(seen)-1] != "/third" {
		t.Fatalf("surviving listener missed events after panic: seen=%v", seen)
	}
}

func TestListenerNestedPanicDrainsPending(t *testing.T) {
	s := newEmptyForOS(false)
	var id1, id2 ScopeEventID
	calls1 := 0
	calls2 := 0
	id1 = s.Listen(func(ev Event) {
		if ev.Path == "/outer" {
			calls1++
			s.Unlisten(id1)
			_ = s.AllowFile("/inner")
			panic("outer boom")
		}
		calls1++
	})
	id2 = s.Listen(func(ev Event) {
		if ev.Path == "/inner" {
			calls2++
			s.Unlisten(id2)
			panic("inner boom")
		}
		calls2++
	})
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic from nested emit/outer listener")
			}
		}()
		_ = s.AllowFile("/outer")
	}()
	s.pendingMu.Lock()
	pendingLen := len(s.pending)
	s.pendingMu.Unlock()
	if pendingLen != 0 {
		t.Fatalf("pending queue not empty after nested panic: %d", pendingLen)
	}
	s.listenersMu.Lock()
	listenersLen := len(s.listeners)
	s.listenersMu.Unlock()
	if listenersLen != 0 {
		t.Fatalf("expected both self-unlistening listeners removed after nested panic, got %d", listenersLen)
	}
	if calls1 != 1 || calls2 < 1 || calls2 > 2 {
		t.Fatalf("unexpected call counts after nested panic: calls1=%d calls2=%d", calls1, calls2)
	}
	var after []string
	s.Listen(func(ev Event) { after = append(after, ev.Path) })
	if err := s.AllowFile("/after"); err != nil {
		t.Fatal(err)
	}
	if len(after) != 1 || after[0] != "/after" {
		t.Fatalf("scope wedged after nested panic: after=%v", after)
	}
}

type prefixParser struct {
	root string
}

func (p prefixParser) Parse(raw string) (string, error) {
	if rest, ok := strings.CutPrefix(raw, "$APP/"); ok {
		return filepath.Join(p.root, rest), nil
	}
	return "", errors.New("unknown base variable")
}

func TestCollectPathComponentsVerbatimRules(t *testing.T) {
	// Verifies collectPathComponents against rust-lang/rust 1.100.1 (20ddd0171)
	// library/std/src/path.rs:1370-1408,710-775 and windows_prefix.rs:62-120.
	winCases := []struct {
		in   string
		want string
	}{
		// Verbatim disk collapses Normal + ParentDir and removes CurDir.
		{`\\?\D:\tree\allow\..\secret\key.pem`, `\\?\D:\tree\secret\key.pem`},
		{`\\?\D:\tree\allow\sub\..\..\secret\key.pem`, `\\?\D:\tree\secret\key.pem`},
		{`\\?\D:\tree\allow\sub\..\a.txt`, `\\?\D:\tree\allow\a.txt`},
		{`\\?\C:\a\.\b`, `\\?\C:\a\b`},
		// ParentDir at verbatim root is dropped (never pushes "..").
		{`\\?\C:\..`, `\\?\C:\`},
		{`\\?\C:\a\..\..\b`, `\\?\C:\b`},
		// In verbatim paths, only an exact drive prefix (\\?\C: or \\?\C:\) is VerbatimDisk;
		// \\?\C:a is Prefix::Verbatim("C:a"), so ".." at root is dropped (windows_prefix.rs:94).
		{`\\?\C:a\..\b`, `\\?\C:a\b`},
		// Normal components with trailing dots/spaces and double dots stay verbatim.
		{`\\?\D:\tree\allow\a..b `, `\\?\D:\tree\allow\a..b `},
		{`\\?\D:\tree\allow\a.txt..`, `\\?\D:\tree\allow\a.txt..`},
		{`\\?\D:\tree\allow\miss.. `, `\\?\D:\tree\allow\miss.. `},
		{`\\?\D:\tree\allow\..double`, `\\?\D:\tree\allow\..double`},
		// Outer verbatim Components keeps '/' inside a Normal chunk, then
		// PathBuf::_push (path.rs:1373) re-parses each chunk without a verbatim
		// prefix so '/' splits inside the chunk and '..' collapses (confirmed on rustc 1.100.1).
		{`\\?\C:\a/b\..\c`, `\\?\C:\a\c`},
		{`\\?\C:\a/..\b`, `\\?\C:\b`},
		{`\\?\D:\tree\allow/..\secret\key.pem`, `\\?\D:\tree\secret\key.pem`},
		{`\\?\D:\tree\allow/sub\..\a.txt`, `\\?\D:\tree\allow\a.txt`},
		// Verbatim UNC collapses Normal + ParentDir; stops at share root.
		{`\\?\UNC\server\share\a\..\b`, `\\?\UNC\server\share\b`},
		{`\\?\UNC\server\share\..`, `\\?\UNC\server\share\`},
		// Non-verbatim paths do NOT collapse "..".
		{`//?/C:/a/../b`, `\\?\C:\a\..\b`},
		{`\\.\C:\a\..\b`, `\\.\C:\a\..\b`},
		{`C:\tree\allow\..\secret\key.pem`, `C:\tree\allow\..\secret\key.pem`},
		{`\\server\share\a\..\b`, `\\server\share\a\..\b`},
		{`D:/tree/allow/a.txt\`, `D:\tree\allow\a.txt`},
	}
	for _, tc := range winCases {
		if got := collectPathComponents(tc.in, true); got != tc.want {
			t.Errorf("collectPathComponents(%q, true) = %q, want %q", tc.in, got, tc.want)
		}
	}
	// Unix never collapses "..".
	if got := collectPathComponents("/tree/allow/../secret/key.pem", false); got != "/tree/allow/../secret/key.pem" {
		t.Fatalf("unix collectPathComponents collapsed ..: %q", got)
	}
}

func TestNewWithPathParser(t *testing.T) {
	s, err := New(prefixParser{root: "/appdir"}, staticConfig{
		allow: []string{"$APP/ok.txt", "$BAD/skip.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !s.IsAllowed("/appdir/ok.txt") {
		t.Fatal("parsed $APP/ok.txt must be allowed")
	}
	if s.IsAllowed("$BAD/skip.txt") || s.IsAllowed("/skip.txt") {
		t.Fatal("unparseable entry must be skipped")
	}
}

func TestIsNameSurrogateReparsePoint(t *testing.T) {
	cases := []struct {
		name  string
		attrs uint32
		tag   uint32
		want  bool
	}{
		{"symlink", winFileAttrReparsePoint, 0xA000000C, true},
		{"junction_mount_point", winFileAttrReparsePoint, 0xA0000003, true},
		{"custom_name_surrogate", winFileAttrReparsePoint, winReparseTagNameSurrogate, true},
		{"cloud_placeholder", winFileAttrReparsePoint, 0x9000001A, false},
		{"cloud_1", winFileAttrReparsePoint, 0x9000101A, false},
		{"dedup", winFileAttrReparsePoint, 0x80000013, false},
		{"app_exec_link", winFileAttrReparsePoint, 0x8000001B, false},
		{"zero_tag", winFileAttrReparsePoint, 0, false},
		{"not_reparse_point_even_with_tag", 0x10, 0xA0000003, false},
	}
	for _, tc := range cases {
		if got := isNameSurrogateReparsePoint(tc.attrs, tc.tag); got != tc.want {
			t.Errorf("%s: isNameSurrogateReparsePoint(%#x, %#x) = %v, want %v", tc.name, tc.attrs, tc.tag, got, tc.want)
		}
	}
}

func TestHasWildcardOutsideVerbatimPrefix(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{`\\?\C:\t\allow\j`, false},
		{`\\.\C:\t\allow\j`, false},
		{`C:\t\allow\j`, false},
		{`\\?\C:\t\allow\*`, true},
		{`\\?\C:\t\allow\a?b`, true},
		{`\\.\C:\t\allow\a?b`, true},
		{`C:\t\allow\a<b`, true},
		{`C:\t\allow\a>b`, true},
		{`C:\t\allow\a"b`, true},
	}
	for _, tc := range cases {
		if got := hasWildcardOutsideVerbatimPrefix(tc.path); got != tc.want {
			t.Errorf("hasWildcardOutsideVerbatimPrefix(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestScopeReviewAuditEdgeCases(t *testing.T) {
	// String() includes sorted allowed and forbidden patterns, and event IDs start at 0.
	s := newEmptyForOS(false)
	if id0, id1 := s.nextEventID(), s.nextEventID(); id0 != 0 || id1 != 1 {
		t.Fatalf("nextEventID = (%d, %d), want (0, 1)", id0, id1)
	}
	if err := s.AllowDirectory("/base", true); err != nil {
		t.Fatal(err)
	}
	if err := s.ForbidDirectory("/base/secret", true); err != nil {
		t.Fatal(err)
	}
	if str := s.String(); !strings.Contains(str, "/base") || !strings.Contains(str, "/base/secret/**") {
		t.Fatalf("unexpected String(): %s", str)
	}
	if s.IsAllowed("/base/secret/deep/file") || !s.IsForbidden("/base/secret/deep/file") {
		t.Fatal("recursive ForbidDirectory must deny nested path")
	}
	// Non-existent path inside allowed tree matches; outside does not.
	if !s.IsAllowed("/base/does/not/exist.txt") || s.IsAllowed("/other/does/not/exist.txt") {
		t.Fatal("non-existent path check mismatch")
	}
	// ASCII case-insensitive vs non-ASCII case-sensitive (glob 0.3.4 MatchOptions).
	if !s.IsAllowed("/BASE/file.txt") {
		t.Fatal("expected ASCII case-insensitive match")
	}
	cs := newEmptyForOS(false)
	if err := cs.AllowFile("/cafe/café.txt"); err != nil {
		t.Fatal(err)
	}
	if cs.IsAllowed("/cafe/CAFÉ.txt") {
		t.Fatal("non-ASCII case folding must NOT match under glob 0.3.4")
	}
	// Trailing separator in escapedPatternWith avoids doubling separator.
	p1, err := escapedPatternWith("/dir/", "*", false)
	if err != nil {
		t.Fatal(err)
	}
	if p1.AsStr() != "/dir/*" {
		t.Fatalf("escapedPatternWith trailing sep = %q, want /dir/*", p1.AsStr())
	}
	p2, err := escapedPatternWith("/dir", "*", false)
	if err != nil {
		t.Fatal(err)
	}
	if p2.AsStr() != "/dir/*" {
		t.Fatalf("escapedPatternWith no trailing sep = %q, want /dir/*", p2.AsStr())
	}
	// Explicit RequireLiteralLeadingDot=true overrides Windows default.
	trueVal := true
	ws, err := newForOS(nil, staticConfig{allow: []string{`/w/a.txt`}, requireDt: &trueVal}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !ws.matchOpts.RequireLiteralLeadingDot {
		t.Fatal("explicit RequireLiteralLeadingDot=true ignored in Windows mode")
	}
	// Parent symlink canonicalization for non-existent child path.
	tmp := t.TempDir()
	realTmp, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		t.Fatal(err)
	}
	realDir := filepath.Join(realTmp, "real")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(realTmp, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	ps := newEmptyForOS(false)
	if err := ps.AllowDirectory(linkDir, true); err != nil {
		t.Fatal(err)
	}
	missingViaReal := filepath.Join(realDir, "future.txt")
	if !ps.IsAllowed(missingViaReal) {
		t.Fatalf("canonicalize_parent did not allow non-existent file under real target %s", missingViaReal)
	}
	// Read-only symlink target that resolves to a forbidden file must be denied.
	secret := filepath.Join(realDir, "secret.key")
	if err := os.WriteFile(secret, []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}
	pub := filepath.Join(realTmp, "pub")
	if err := os.MkdirAll(pub, 0o755); err != nil {
		t.Fatal(err)
	}
	sneaky := filepath.Join(pub, "sneaky.key")
	if err := os.Symlink(secret, sneaky); err != nil {
		t.Fatal(err)
	}
	ss := newEmptyForOS(false)
	if err := ss.AllowDirectory(pub, true); err != nil {
		t.Fatal(err)
	}
	if err := ss.ForbidFile(secret); err != nil {
		t.Fatal(err)
	}
	if ss.IsAllowed(sneaky) || !ss.IsForbidden(sneaky) {
		t.Fatal("symlink to forbidden file must be denied")
	}
	// Broken symlink inside pub pointing to a missing path under secret must follow readlink (kills S12).
	brokenEscape := filepath.Join(pub, "broken-escape.txt")
	if err := os.Symlink(filepath.Join(realDir, "missing-secret.txt"), brokenEscape); err != nil {
		t.Fatal(err)
	}
	if ss.IsAllowed(brokenEscape) {
		t.Fatal("broken symlink pointing outside allowed dir must be denied")
	}
}
