package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestRepositoryLedger validates every committed row and Go reference. It needs no
// network, so it runs with the normal tests; CI also compares with the sources.
func TestRepositoryLedger(t *testing.T) {
	l, err := openLedger("../..")
	if err != nil {
		t.Fatal(err)
	}
	if l.count() == 0 {
		t.Fatal("the ledger is empty")
	}
	for i, p := range l.checkRows() {
		if i == 20 {
			t.Fatal("more problems follow")
		}
		t.Error(p)
	}
}

func write(t *testing.T, root, file, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func scan(t *testing.T, files map[string]string) []upstreamEntry {
	t.Helper()
	root := t.TempDir()
	for f, src := range files {
		write(t, root, f, src)
	}
	entries, errs := scanCrate(root)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	return entries
}

func TestScanCrate(t *testing.T) {
	entries := scan(t, map[string]string{
		"src/lib.rs": `
#[cfg(target_os = "macos")]
mod mac;
#[cfg(windows)]
#[path = "win.rs"]
mod imp;
#[cfg(any(target_os = "ios", target_os = "android"))]
mod mobile { pub fn plugin() {} }
pub trait Run { fn run(&self); }
impl<T> Run for Vec<T> { fn run(&self) { fn nested() {} } }
#[cfg(not(feature = "x"))]
fn always_possible() {}
#[cfg(test)]
mod tests { fn helper() {} #[test] fn works() {} }
`,
		"src/mac.rs": `fn a() {} #[cfg(windows)] fn never() {}`,
		"src/win.rs": `
struct W;
impl W { fn new() {} }
fn wndproc(msg: u32) { match msg { win32wm::WM_SIZE => {} WM_CLOSE | WM_DESTROY => {} _ => {} } }
`,
	})
	got := map[string]string{}
	for _, e := range entries {
		got[strings.TrimPrefix(e.File, "src/")+" "+e.ID] = e.Kind + " " + e.OS.String()
	}
	all := osAll.String()
	want := map[string]string{
		"lib.rs mobile::plugin":            "fn ios,android",
		"lib.rs trait Run::run":            "trait-fn " + all,
		"lib.rs <Vec as Run>":              "impl " + all,
		"lib.rs <Vec as Run>::run":         "method " + all,
		"lib.rs <Vec as Run>::run::nested": "fn " + all,
		"lib.rs always_possible":           "fn " + all,
		"lib.rs tests::works":              "test " + all,
		"mac.rs a":                         "fn macos",
		"win.rs W::new":                    "method windows",
		"win.rs wndproc":                   "fn windows",
		"win.rs wndproc::on WM_SIZE":       "branch windows",
		"win.rs wndproc::on WM_CLOSE":      "branch windows",
		"win.rs wndproc::on WM_DESTROY":    "branch windows",
	}
	if !reflect.DeepEqual(got, want) {
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s = %q, want %q", k, got[k], v)
			}
			delete(got, k)
		}
		for k, v := range got {
			t.Errorf("unexpected %s = %q", k, v)
		}
	}
}

// ids lists the entries of src/lib.rs as "kind id os".
func ids(entries []upstreamEntry) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Kind+" "+e.ID+" "+e.OS.String())
	}
	return out
}

func TestScanTupleAndNestedPatterns(t *testing.T) {
	got := ids(scan(t, map[string]string{"src/lib.rs": `
fn proc() {
  match (data, msg) {
    (0, WM_NCCREATE) => {}
    (0, win32wm::WM_CREATE) => return,
    (_, WM_CREATE) => {}
    (0, _) => {}
  }
  match event {
    Event::User(Message::Webview(id, WebviewMessage::Close)) if id == WM_NOT_A_PATTERN => {}
    Event::WindowEvent { event: WindowEvent::Focused(true), .. } => {}
  }
}`}))
	all := " " + osAll.String()
	want := []string{
		"fn proc" + all,
		"branch proc::on WM_NCCREATE" + all,
		"branch proc::on WM_CREATE" + all,
		"branch proc::on WM_CREATE#2" + all,
		"branch proc::on Event::User" + all,
		"branch proc::on Message::Webview" + all,
		"branch proc::on WebviewMessage::Close" + all,
		"branch proc::on Event::WindowEvent" + all,
		"branch proc::on WindowEvent::Focused" + all,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestScanMacroGeneratedFunctions(t *testing.T) {
	got := ids(scan(t, map[string]string{"src/lib.rs": `
macro_rules! getter {
  ($cmd: ident, $ret: ty) => { getter!($cmd, $cmd, $ret) };
  ($fn: ident, $cmd: ident, $ret: ty) => {
    #[command]
    pub async fn $fn<R: Runtime>(w: Window<R>) -> crate::Result<$ret> { w.$cmd().map_err(Into::into) }
  };
}
mod commands {
  getter!(title, String);
  getter!(webview_size, size, Pair<u32, u32>);
  #[cfg(target_os = "macos")]
  getter!(badge, Option<String>);
}
macro_rules! wrappers {
  ($($type:ident($inner:ident$(, $kind:ident)?)),* $(,)?) => {
    $( impl<R> Drop for $inner<R> { fn drop(&mut self) {} }
       $( impl $type { fn kind() { Kind::$kind } } )? )*
  };
}
wrappers!(Menu(MenuInner), Item(ItemInner, Check),);
macro_rules! property {
  ($decl:ident, $setter:ident: $ok:expr, |$o:ident| $after:expr) => {
    extern "C" fn $setter($o: &mut Object) { $after }
    $decl.add_method(sel!($setter:), $setter);
  };
}
fn class() { property! { decl, setHidden: caps.hidden, |object| { unsafe { f(object, 1) } } } }
macro_rules! unused { () => { fn helper() {} } }
#[cfg(test)]
mod tests { fn t() { unused!(); } }
`}))
	all := " " + osAll.String()
	want := []string{
		"macro getter!" + all,
		"fn commands::title" + all,
		"fn commands::webview_size" + all,
		"fn commands::badge macos",
		"macro wrappers!" + all,
		"impl <MenuInner as Drop>" + all,
		"method <MenuInner as Drop>::drop" + all,
		"impl <ItemInner as Drop>" + all,
		"method <ItemInner as Drop>::drop" + all,
		"method Item::kind" + all,
		"macro property!" + all,
		"fn class" + all,
		"fn class::setHidden" + all,
		"selector class::[setHidden:]" + all,
		// Only a test calls it, so its function is listed at the definition.
		"macro unused!" + all,
		"fn unused!::helper" + all,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestScanCompletionClosures(t *testing.T) {
	got := ids(scan(t, map[string]string{"src/lib.rs": `
fn init(w: &WebView) {
  AddScriptCompletedHandler::wait_for_async_operation(
    Box::new(move |handler| unsafe { w.AddScript(&handler) }),
    Box::new(|e, _| e),
  );
  w.ExecuteScript(&ExecuteScriptCompletedHandler::create(Box::new(|_, _| Ok(()))));
  w.add_Closing(&ClosingEventHandler::create(Box::new(|_, _| Ok(()))), &mut token);
  DispatchQueue::main().exec_async(move || { a(); });
  glib::idle_add_local_once(move || b());
  toggle_async(w);
  let b = b.with_navigation_handler(move |url| go(url)).with_ipc_handler(create(ipc));
  let b = b.on_webview_created(move |ctx| c(ctx));
  thread::spawn(move || wait());
  thread::Builder::new().spawn({ let h = h.clone(); move || watch(h) });
  spawn(async move { poll().await });
  dispatch_on_main_thread(move || d());
}
fn run_elsewhere(&self) {
  self.thread_executor.execute_in_thread(move || { set(1); });
  self.window.get_on_main(|w| w.show());
  handle.run_on_main_thread(move || e())?;
  handle.listen(NAME, move |event| f(event));
  proxy.send_event(Message::CreateWindow(id, Box::new(move |target| create(target, 1))));
  self.run_on_main_thread(f);
  update(list.iter().map(|x| x + 1));
}
fn stored() -> Attributes {
  Attributes { load: Some(Box::new(move |url| { Arc::new(|| inner()); })), block: Some(&RcBlock::new(|| g())), n: Some(1) }
}
pub fn spawn(f: F) {}`}))
	all := " " + osAll.String()
	want := []string{
		"fn init" + all,
		"handler init::AddScriptCompletedHandler" + all,
		"handler init::ExecuteScriptCompletedHandler" + all,
		"handler init::add_Closing" + all,
		"handler init::exec_async" + all,
		"handler init::idle_add_local_once" + all,
		"handler init::with_navigation_handler" + all,
		"handler init::on_webview_created" + all,
		"handler init::spawn" + all,
		"handler init::spawn#2" + all,
		"handler init::spawn#3" + all,
		"handler init::dispatch_on_main_thread" + all,
		"fn run_elsewhere" + all,
		"handler run_elsewhere::execute_in_thread" + all,
		"handler run_elsewhere::get_on_main" + all,
		"handler run_elsewhere::run_on_main_thread" + all,
		"handler run_elsewhere::listen" + all,
		"handler run_elsewhere::Box::new" + all,
		"fn stored" + all,
		"handler stored::Some" + all,
		"handler stored::Arc::new" + all,
		"block stored::RcBlock" + all,
		"fn spawn" + all,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestScanComputedStatics(t *testing.T) {
	got := ids(scan(t, map[string]string{"src/lib.rs": `
pub(crate) static MSG: LazyLock<u32> = LazyLock::new(|| unsafe { RegisterWindowMessageA(s!("x")) });
static COUNT: AtomicU32 = AtomicU32::new(0);
static ref_: u32 = A | B;
fn f() { static INNER: Lazy<u32> = Lazy::new(|| 1); }
`}))
	all := " " + osAll.String()
	want := []string{"static MSG" + all, "fn f" + all}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestReviewsFollowTheBody changes upstream under a reviewed row.
func TestReviewsFollowTheBody(t *testing.T) {
	prev := legacyPkgCap
	legacyPkgCap = map[string]int{}
	t.Cleanup(func() { legacyPkgCap = prev })
	const v1 = `
#[cfg(feature = "a")]
fn size() { one() }
#[cfg(not(feature = "a"))]
fn size() { two() }
fn show(m: u32) { match m { WM_SIZE => resize(), WM_CLOSE => close(), } }
`
	up := func(src string) map[string][]upstreamEntry {
		return map[string][]upstreamEntry{"c/src/lib.rs": scan(t, map[string]string{"src/lib.rs": src})}
	}
	root := t.TempDir()
	write(t, root, "port/upstream.json", `[{"name":"c","version":"1.0.0"}]`)
	l, err := openLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.update(up(v1)); err != nil {
		t.Fatal(err)
	}
	const f = "c/src/lib.rs"
	if err := l.mark(strings.NewReader(f + "\tsize\tmissing\tread\t\tone\n" + f + "\tsize#2\tmissing\tread\t\ttwo\n" +
		f + "\tshow\tmissing\tread\t\tshow\n" + f + "\tshow::on*\tmissing\tread\t\tarm\n")); err != nil {
		t.Fatal(err)
	}
	notes := func(src string) map[string]string {
		t.Helper()
		l, err := openLedger(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := l.update(up(src)); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, r := range l.rows[f] {
			out[r.ID] = r.Note
		}
		if err := l.update(up(v1)); err != nil { // back, for the next case
			t.Fatal(err)
		}
		return out
	}

	comments := strings.ReplaceAll(v1, "fn show", "// moved\n\n/// docs\nfn   show")
	if got, want := notes(comments), map[string]string{"size": "one", "size#2": "two", "show": "show", "show::on WM_SIZE": "arm", "show::on WM_CLOSE": "arm"}; !reflect.DeepEqual(got, want) {
		t.Errorf("only comments moved: %v, want %v", got, want)
	}

	one, two := "#[cfg(feature = \"a\")]\nfn size() { one() }", "#[cfg(not(feature = \"a\"))]\nfn size() { two() }"
	reordered := strings.NewReplacer(one, two, two, one).Replace(v1)
	if got := notes(reordered); got["size"] != "two" || got["size#2"] != "one" {
		t.Errorf("reordered variants keep the wrong reviews: %v", got)
	}

	swapped := strings.NewReplacer("one()", "two()", "two()", "one()").Replace(v1)
	if got := problems(t, root, up(swapped)); len(got) != 2 {
		t.Errorf("swapped variants: problems = %q, want two", got)
	}
	if got := notes(swapped); got["size"] != "" || got["size#2"] != "" {
		t.Errorf("a body under another cfg keeps its review: %v", got)
	}

	changed := strings.Replace(v1, "resize()", "resize_later()", 1)
	if got := problems(t, root, up(changed)); len(got) != 2 {
		t.Errorf("changed arm: problems = %q, want the arm and its function", got)
	}
	if got := notes(changed); got["show"] != "" || got["show::on WM_SIZE"] != "" || got["show::on WM_CLOSE"] != "arm" {
		t.Errorf("changed arm: %v, want only WM_CLOSE to keep its review", got)
	}
}

// TestHashCoversTheWholeEntry changes one thing at a time and names the entries whose
// review must end.
func TestHashCoversTheWholeEntry(t *testing.T) {
	const src = `
#[cfg(feature = "abc")]
unsafe extern "system" fn wndproc(msg: u32) {
  match msg {
    WM_SIZE if wide() => resize(),
    _ if msg == *EXEC_MSG_ID => { exec() }
    _ if msg == *USER_EVENT_MSG_ID => user(),
    _ => {
      #[cfg(feature = "drag")]
      if msg == *DRAG_MSG_ID { drag() }
    }
  }
}
#[cfg(feature = "menu")]
mod menu { impl Menu { fn show(&self) { self.queue.exec_async(move || pop()); } } }
`
	hashes := func(src string) map[string]string {
		m := map[string]string{}
		for _, e := range scan(t, map[string]string{"src/lib.rs": src}) {
			m[e.ID] = e.Hash
		}
		return m
	}
	before := hashes(src)
	const exec, user, drag = "wndproc::on EXEC_MSG_ID", "wndproc::on USER_EVENT_MSG_ID", "wndproc::on DRAG_MSG_ID"
	inWndproc := []string{"wndproc", "wndproc::on WM_SIZE", exec, user, drag}
	for _, tc := range []struct {
		old, new string
		want     []string
	}{
		{"exec()", "other()", []string{"wndproc", exec}},
		{"user()", "other()", []string{"wndproc", user}},
		{"wide()", "narrow()", []string{"wndproc", "wndproc::on WM_SIZE"}},
		{`feature = "abc"`, `feature = "def"`, inWndproc},
		{`extern "system"`, `extern "C"`, []string{"wndproc"}},
		{`feature = "drag"`, `feature = "drop"`, []string{"wndproc", drag}},
		{`feature = "menu"`, `feature = "tray"`, []string{"menu::Menu::show", "menu::Menu::show::exec_async"}},
		{"pop()", "other()", []string{"menu::Menu::show", "menu::Menu::show::exec_async"}},
	} {
		after := hashes(strings.Replace(src, tc.old, tc.new, 1))
		if len(after) != 7 || len(before) != 7 {
			t.Fatalf("entries: %v", after)
		}
		changed := map[string]bool{}
		for _, id := range tc.want {
			changed[id] = true
		}
		for id := range before {
			if got := after[id] != before[id]; got != changed[id] {
				t.Errorf("%s -> %s: hash of %s changed: %v, want %v", tc.old, tc.new, id, got, changed[id])
			}
		}
	}
}

// The cfg of a module counts for everything in its file and in the files below it.
func TestHashFollowsModulesIntoFiles(t *testing.T) {
	files := map[string]string{
		"src/lib.rs":        "#[cfg(feature = \"abc\")]\nmod proxy;\nmod other;\nfn top() {}",
		"src/proxy/mod.rs":  "#![cfg(target_os = \"macos\")]\nmod deep;\nfn one() {}",
		"src/proxy/deep.rs": "fn two(m: u32) { match m { WM_SIZE => {} } }",
		"src/other.rs":      "fn three() {}",
	}
	with := func(file, from, to string) map[string]upstreamEntry {
		t.Helper()
		m := map[string]string{}
		for k, v := range files {
			m[k] = v
		}
		if from != "" {
			if !strings.Contains(m[file], from) {
				t.Fatalf("%s has no %q", file, from)
			}
			m[file] = strings.Replace(m[file], from, to, 1)
		}
		out := map[string]upstreamEntry{}
		for _, e := range scan(t, m) {
			out[e.ID] = e
		}
		return out
	}
	changed := func(a, b map[string]upstreamEntry) string {
		var ids []string
		for id := range a {
			if a[id].Hash != b[id].Hash {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		return strings.Join(ids, ", ")
	}
	base := with("", "", "")
	for _, c := range []struct{ file, from, to, want string }{
		{"src/lib.rs", `"abc"`, `"def"`, "one, two, two::on WM_SIZE"},
		{"src/proxy/mod.rs", `target_os = "macos"`, `all(target_os = "macos", feature = "x")`, "one, two, two::on WM_SIZE"},
		{"src/proxy/mod.rs", "mod deep", "#[cfg(feature = \"x\")] mod deep", "two, two::on WM_SIZE"},
		{"src/lib.rs", "mod other", "// moved\n\nmod other", ""},
	} {
		if got := changed(base, with(c.file, c.from, c.to)); got != c.want {
			t.Errorf("%s: %s -> %s changes %q, want %q", c.file, c.from, c.to, got, c.want)
		}
	}
	if e := base["two"]; e.OS != osMacOS {
		t.Errorf("two is compiled for %v, want macOS only", e.OS)
	}
}

// One file can be the source of two modules. Each entry is listed once, for the systems
// of both, and its hash depends on both.
func TestFileIncludedTwice(t *testing.T) {
	entries := func(mods string) []upstreamEntry {
		t.Helper()
		return scan(t, map[string]string{
			"src/lib.rs":          mods,
			"src/shared/mod.rs":   "mod below;\nfn a() {}\n#[cfg(windows)]\nfn b() {}\n#[cfg(not(windows))]\nfn b() {}",
			"src/shared/below.rs": "fn c() {}",
		})
	}
	const (
		mac  = "#[cfg(target_os = \"macos\")]\n#[path = \"shared/mod.rs\"]\nmod m;\n"
		win  = "#[cfg(target_os = \"windows\")]\n#[path = \"shared/mod.rs\"]\nmod w;\n"
		winX = "#[cfg(all(target_os = \"windows\", feature = \"x\"))]\n#[path = \"shared/mod.rs\"]\nmod w;\n"
	)
	both := entries(mac + win)
	var got []string
	for _, e := range both {
		got = append(got, fmt.Sprintf("%s:%d %s %v", e.File, e.Line, e.ID, e.OS))
	}
	want := []string{
		fmt.Sprintf("src/shared/below.rs:1 c %v", osMacOS|osWindows),
		fmt.Sprintf("src/shared/mod.rs:2 a %v", osMacOS|osWindows),
		fmt.Sprintf("src/shared/mod.rs:4 b %v", osWindows),
		fmt.Sprintf("src/shared/mod.rs:6 b#2 %v", osMacOS),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("entries = %q, want %q", got, want)
	}
	if !reflect.DeepEqual(both, entries(win+mac)) {
		t.Error("the order of the modules matters")
	}
	if !reflect.DeepEqual(entries(mac), entries(mac+strings.Replace(mac, "mod m", "mod n", 1))) {
		t.Error("a second module under the same cfg matters")
	}
	// c, a and the Windows b see the changed gate, the macOS b does not.
	for i, e := range entries(mac + winX) {
		if same := e.Hash == both[i].Hash; same != (e.ID == "b#2") {
			t.Errorf("%s: hash unchanged = %v after a change of one gate", e.ID, same)
		}
	}
	for i, e := range entries(mac) {
		if i < 2 && e.Hash == both[i].Hash {
			t.Errorf("%s: the second module does not change the hash", e.ID)
		}
	}

	root := t.TempDir()
	write(t, root, "src/lib.rs", "mod a;")
	write(t, root, "src/a.rs", "#[cfg(windows)]\n#[path = \"a.rs\"]\nmod a;")
	if _, errs := scanCrate(root); len(errs) != 1 || !strings.Contains(errs[0].Error(), "includes itself") {
		t.Errorf("a file that includes itself: %v", errs)
	}
}

func TestScanCrateReportsUnreachedFiles(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/lib.rs", "fn a() {}")
	write(t, root, "src/orphan.rs", "fn b() {}")
	if _, errs := scanCrate(root); len(errs) != 1 || !strings.Contains(errs[0].Error(), "orphan.rs") {
		t.Fatalf("errors = %v, want one about orphan.rs", errs)
	}
}

// fixture is a repository with two reviewed rows and matching upstream entries.
func fixture(t *testing.T) (string, map[string][]upstreamEntry) {
	t.Helper()
	prev := legacyPkgCap
	legacyPkgCap = map[string]int{}
	t.Cleanup(func() { legacyPkgCap = prev })
	root := t.TempDir()
	write(t, root, "port/upstream.json", `[{"name":"c","version":"1.0.0"}]`)
	write(t, root, "internal/port/w.go", "package port\n\ntype W struct{}\n\nfunc (w *W) Show(m int) {\n\tswitch m {\n\tcase WM_SIZE:\n\t}\n}\n")
	write(t, root, "port/ledger/c/src/lib.tsv", header+"\n"+
		"1\twindows\tfn\tshow\th1\tcovered\tread\t\tinternal/port/w.go#W.Show@WM_SIZE\t\n"+
		"2\tmacos,windows\tfn\thide\th2\tmissing\tread:windows\t\t\tNothing hides.\n")
	return root, map[string][]upstreamEntry{"c/src/lib.rs": {
		{File: "src/lib.rs", Line: 1, OS: osWindows, Kind: kindFn, ID: "show", Hash: "h1"},
		{File: "src/lib.rs", Line: 2, OS: osMacOS | osWindows, Kind: kindFn, ID: "hide", Hash: "h2"},
	}}
}

func problems(t *testing.T, root string, up map[string][]upstreamEntry) []string {
	t.Helper()
	l, err := openLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	return append(l.checkUpstream(up), l.checkRows()...)
}

func wantProblem(t *testing.T, got []string, want string) {
	t.Helper()
	if len(got) != 1 || !strings.Contains(got[0], want) {
		t.Errorf("problems = %q, want exactly one with %q", got, want)
	}
}

func TestCheck(t *testing.T) {
	root, up := fixture(t)
	if got := problems(t, root, up); len(got) != 0 {
		t.Fatalf("clean fixture has problems: %q", got)
	}

	const f = "c/src/lib.rs"
	extra := map[string][]upstreamEntry{f: append(append([]upstreamEntry(nil), up[f]...), upstreamEntry{File: "src/lib.rs", Line: 9, OS: osLinux, Kind: kindFn, ID: "new_one"})}
	wantProblem(t, problems(t, root, extra), "new_one is not in the ledger")
	wantProblem(t, problems(t, root, map[string][]upstreamEntry{f: up[f][:1]}), "hide has no upstream entry")

	write(t, root, "internal/port/w.go", "package port\n\ntype W struct{}\n\nfunc (w *W) Display() {}\n")
	wantProblem(t, problems(t, root, up), "has no symbol W.Show")
	write(t, root, "internal/port/w.go", "package port\n\ntype W struct{}\n\nfunc (w *W) Show(m int) {}\n")
	wantProblem(t, problems(t, root, up), "does not mention WM_SIZE")
	if err := os.Remove(filepath.Join(root, "internal", "port", "w.go")); err != nil {
		t.Fatal(err)
	}
	if got := problems(t, root, up); len(got) != 1 {
		t.Errorf("deleted Go file: problems = %q, want one", got)
	}
}

func TestCheckCoverage(t *testing.T) {
	prev := legacyPkgCap
	legacyPkgCap = map[string]int{}
	t.Cleanup(func() { legacyPkgCap = prev })
	root := t.TempDir()
	write(t, root, "port/upstream.json", `[{"name":"c","version":"1.0.0"}]`)
	write(t, root, "internal/port/w.go", `package port

func Ran(m int) {
	switch m {
	case WM_SIZE:
		a()
	case WM_CLOSE:
		b()
	}
}

func NotRun() { a() }

type T struct{}

var computed = func() int { return 1 }

var table = map[string]func() int{
	"hit":    func() int { return 1 },
	"miss":   func() int { return 2 },
	"helper": helperFn,
}

func helperFn() int { return 3 }
`)
	write(t, root, "internal/port/w_test.go", "package port\n\nfunc TestUpstream(t *testing.T) {}\n\nfunc helper() {}\n")
	write(t, root, "pkg/user.go", "package pkg\n\nfunc Use() {}\n")
	// As two test binaries report it: the second did not run anything.
	const profile = `mode: set
example.com/m/internal/port/w.go:3.17,4.11 1 1
example.com/m/internal/port/w.go:5.15,6.6 1 1
example.com/m/internal/port/w.go:7.16,8.6 1 0
example.com/m/internal/port/w.go:12.15,12.20 1 0
example.com/m/internal/port/w.go:16.28,16.38 1 1
example.com/m/internal/port/w.go:19.23,19.35 1 1
example.com/m/internal/port/w.go:20.23,20.35 1 0
example.com/m/internal/port/w.go:24.21,24.33 1 1
example.com/m/internal/port/w.go:5.15,6.6 1 0
`
	c, err := readCoverage(strings.NewReader(profile), "example.com/m")
	if err != nil {
		t.Fatal(err)
	}
	const p = "internal/port/w.go#"
	for _, tc := range []struct{ evidence, refs, want string }{
		{"unit", p + "Ran", ""},
		{"unit", p + "Ran,pkg/user.go#Use", ""},
		{"unit", p + "Ran@WM_SIZE", ""},
		{"unit", p + "Ran@WM_CLOSE", "no test runs " + p + "Ran@WM_CLOSE"},
		{"unit", p + "NotRun", "no test runs " + p + "NotRun"},
		{"unit:windows", p + "NotRun", "no test runs"},
		{"unit", p + "Ran," + p + "NotRun", "no test runs " + p + "NotRun"},
		{"unit", p + "T", "no test runs"},
		{"unit", p + "table", "no test runs " + p + "table"},
		{"unit", p + "table@hit", ""},
		{"unit", p + "table@miss", "no test runs " + p + "table@miss"},
		{"unit", p + "table@helper", "no test runs " + p + "table@helper"},
		{"unit", "internal/port/w_test.go#TestUpstream", ""},
		{"unit", "internal/port/w_test.go#helper", "needs a function"},
		{"unit", "pkg/user.go#Use", "needs a function"},
		{"read", p + "NotRun", ""},
		{"live", p + "NotRun", ""},
	} {
		write(t, root, "port/ledger/c/src/lib.tsv", header+"\n1\twindows\tfn\tf\th\tdivergent\t"+tc.evidence+"\t\t"+tc.refs+"\tnote\n")
		l, err := openLedger(root)
		if err != nil {
			t.Fatal(err)
		}
		if got := l.checkRows(); len(got) != 0 && tc.refs != "pkg/user.go#Use" {
			t.Fatalf("%s: %q", tc.refs, got)
		}
		got := l.checkCoverage(c)
		if tc.want == "" && len(got) != 0 || tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)) {
			t.Errorf("%s %s: problems = %q, want %q", tc.evidence, tc.refs, got, tc.want)
		}
	}
	if _, err := readCoverage(strings.NewReader("mode: set\nnonsense\n"), "m"); err == nil {
		t.Error("no error for a broken profile")
	}
}

func TestRowProblem(t *testing.T) {
	both := osMacOS | osWindows
	for _, tc := range []struct {
		name string
		row  row
		want string
	}{
		{"unreviewed", row{OS: both, Status: stUnreviewed}, ""},
		{"ported", row{OS: both, Status: stPorted, Evidence: "unit", Go: "pkg/a.go#A,internal/port/a.go#B", Checker: "x"}, ""},
		{"translated", row{OS: both, Status: stTranslated, Evidence: "unit", Go: "internal/port/a.go#B", Note: "not checked"}, ""},
		{"covered", row{OS: both, Status: stCovered, Evidence: "read", Go: "pkg/a.go#B"}, ""},
		{"partial evidence", row{OS: both | osLinux, Status: stMissing, Evidence: "read:macos,windows", Note: "x"}, ""},
		{"guessed", row{OS: both, Status: stCovered, Go: "a.go#B"}, "needs evidence"},
		{"evidence without review", row{OS: both, Status: stUnreviewed, Evidence: "read"}, "cannot have evidence"},
		{"checker without review", row{OS: both, Status: stUnreviewed, Checker: "x"}, "cannot have a checker"},
		{"ported handwritten code", row{OS: both, Status: stPorted, Evidence: "read", Go: "pkg/a.go#B", Checker: "x"}, "into internal/port/"},
		{"ported unchecked", row{OS: both, Status: stPorted, Evidence: "read", Go: "internal/port/a.go#B"}, "needs a checker"},
		{"ported with a difference", row{OS: both, Status: stPorted, Evidence: "read", Go: "internal/port/a.go#B", Checker: "x", Note: "but"}, "cannot have a note"},
		{"translated without saying what is left", row{OS: both, Status: stTranslated, Evidence: "read", Go: "internal/port/a.go#B"}, "needs a note"},
		{"covered by nothing", row{OS: both, Status: stCovered, Evidence: "read"}, "needs a Go reference"},
		{"checked but not ported", row{OS: both, Status: stCovered, Evidence: "read", Go: "a.go#B", Checker: "x"}, "only a ported row"},
		{"unexplained", row{OS: both, Status: stMissing, Evidence: "read"}, "needs a note"},
		{"evidence for another system", row{OS: both, Status: stMissing, Evidence: "read:linux", Note: "x"}, "must name systems"},
		{"unknown status", row{OS: both, Status: "done"}, "unknown status"},
	} {
		if got := tc.row.problem(); (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: problem = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPkgRefRequiresInternalPort(t *testing.T) {
	prev := legacyPkgCap
	legacyPkgCap = map[string]int{}
	t.Cleanup(func() { legacyPkgCap = prev })

	root := t.TempDir()
	write(t, root, "port/upstream.json", `[{"name":"c","version":"1.0.0"}]`)
	write(t, root, "pkg/old.go", "package pkg\n\nfunc Old() {}\n")
	write(t, root, "internal/port/new.go", "package port\n\nfunc New() {}\n")

	for _, tc := range []struct {
		name string
		line string
		want string
	}{
		{"covered pkg only", "1\twindows\tfn\ta\th1\tcovered\tread\t\tpkg/old.go#Old\t\n", "requires a reference into internal/port/"},
		{"divergent pkg only", "1\twindows\tfn\ta\th1\tdivergent\tread\t\tpkg/old.go#Old\tdiff\n", "requires a reference into internal/port/"},
		{"not-applicable pkg only", "1\twindows\tfn\ta\th1\tnot-applicable\tread\t\tpkg/old.go#Old\treason\n", "requires a reference into internal/port/"},
		{"covered pkg plus port", "1\twindows\tfn\ta\th1\tcovered\tread\t\tpkg/old.go#Old,internal/port/new.go#New\t\n", ""},
		{"not-applicable empty go", "1\twindows\tfn\ta\th1\tnot-applicable\tread\t\t\treason\n", ""},
		{"missing empty go", "1\twindows\tfn\ta\th1\tmissing\tread\t\t\tnot ported\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			write(t, root, "port/ledger/c/src/lib.tsv", header+"\n"+tc.line)
			l, err := openLedger(root)
			if err != nil {
				t.Fatal(err)
			}
			got := l.checkRows()
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("unexpected problems: %q", got)
				}
				return
			}
			wantProblem(t, got, tc.want)
		})
	}

	// Exact cap passes.
	write(t, root, "port/ledger/c/src/lib.tsv", header+"\n1\twindows\tfn\ta\th1\tcovered\tread\t\tpkg/old.go#Old\t\n")
	l, err := openLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	legacyPkgCap = map[string]int{"c/src/lib.rs": 1}
	if got := l.checkRows(); len(got) != 0 {
		t.Fatalf("exact cap rejected: %q", got)
	}
	// Exceeding cap fails.
	write(t, root, "port/ledger/c/src/lib.tsv", header+"\n"+
		"1\twindows\tfn\ta\th1\tcovered\tread\t\tpkg/old.go#Old\t\n"+
		"2\twindows\tfn\tb\th2\tcovered\tread\t\tpkg/old.go#Old\t\n")
	l, _ = openLedger(root)
	wantProblem(t, l.checkRows(), "exceeding legacy cap 1")
	// Under cap fails (must lower cap).
	legacyPkgCap = map[string]int{"c/src/lib.rs": 3}
	wantProblem(t, l.checkRows(), "lower the cap")
	// Zero cap fails (must remove entry).
	legacyPkgCap = map[string]int{"c/src/lib.rs": 0}
	wantProblem(t, l.checkRows(), "remove the entry")
}

func TestUpdateKeepsReviews(t *testing.T) {
	root, up := fixture(t)
	const f = "c/src/lib.rs"
	up[f][0].Line = 40
	up[f] = append(up[f], upstreamEntry{File: "src/lib.rs", Line: 50, OS: osLinux, Kind: kindFn, ID: "new_one"})
	l, err := openLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.update(up); err != nil {
		t.Fatal(err)
	}
	if got := problems(t, root, up); len(got) != 0 {
		t.Fatalf("after update: %q", got)
	}
	l, _ = openLedger(root)
	if r := l.rows[f][0]; r.Line != 40 || r.Status != stCovered {
		t.Errorf("reviewed row = %+v, want line 40 and still covered", r)
	}
	if r := l.rows[f][2]; r.Status != stUnreviewed {
		t.Errorf("new row status = %s, want unreviewed", r.Status)
	}
}
