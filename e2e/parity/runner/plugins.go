package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/e2e/parity/oracle"
)

// filesFolder is the folder that the capability of the page opens: $TEMP/parity-files.
func filesFolder(d *storageDirs) string { return filepath.Join(d.root, "tmp", "parity-files") }

// ask calls op of the page and records the answer as the fact name.
func (r *run) ask(name, op string, args map[string]any) (any, error) {
	v, err := r.app.ask("main", op, args, 20*time.Second)
	if err != nil {
		return nil, err
	}
	v = r.shorten(v)
	r.putFactMap(name, v)
	return v, nil
}

// shorten names the folders of this run, whose names are other ones in the next.
func (r *run) shorten(v any) any {
	root := r.app.opts.scratch
	if r.storage != nil {
		root = r.storage.root
	}
	names := []string{root, "<root>"}
	if long, err := filepath.EvalSymlinks(root); err == nil && !strings.Contains(long, root) {
		names = append([]string{long, "<resolved root>"}, names...)
	}
	if r.address != "" {
		names = append(names, r.address, "<server>")
	}
	replacer := strings.NewReplacer(names...)
	var walk func(any) any
	walk = func(v any) any {
		switch t := v.(type) {
		case nil:
			return "<null>" // a fact that is null is one that could not be read
		case string:
			return replacer.Replace(t)
		case []any:
			for i := range t {
				t[i] = walk(t[i])
			}
		case map[string]any:
			for k := range t {
				t[k] = walk(t[k])
			}
		}
		return v
	}
	return r.app.tidy(walk(v))
}

func bytesOf(s string) map[string]any {
	var list []int
	for _, b := range []byte(s) {
		list = append(list, int(b))
	}
	return map[string]any{"$bytes": list}
}

func filesScenario(r *run) {
	at := func(name string) string { return filepath.Join(filesFolder(r.storage), filepath.FromSlash(name)) }
	// call uses a function of the plugin. An argument that is a path begins with a slash.
	call := func(name, function string, args ...any) {
		r.step(name, func() error {
			for i, a := range args {
				if p, ok := a.(string); ok && strings.HasPrefix(p, "/") {
					args[i] = at(p[1:])
				}
			}
			_, err := r.ask("files", "plugin", map[string]any{"name": "fs." + function, "args": args})
			return err
		})
	}
	file := func(name, op, path string) {
		r.step(name, func() error {
			_, err := r.ask("files", op, map[string]any{"path": at(path)})
			return err
		})
	}
	// stat leaves out the times and the numbers of the file, which are other ones for each file.
	stat := func(name, function, path string) {
		r.step(name, func() error {
			v, err := r.app.ask("main", "plugin", map[string]any{"name": "fs." + function, "args": []any{at(path)}}, 20*time.Second)
			if err != nil {
				return err
			}
			if m, ok := v.(map[string]any); ok {
				if info, ok := m["value"].(map[string]any); ok {
					for _, k := range []string{"mtime", "atime", "birthtime"} {
						if s, ok := info[k].(string); ok && s > "2020" {
							info[k] = "a time"
						}
					}
					for _, k := range []string{"dev", "ino"} {
						if info[k] != nil {
							info[k] = "a number"
						}
					}
				}
			}
			r.putFactMap("files", r.shorten(v))
			return nil
		})
	}
	watch := func(name, function, path string) {
		r.step(name, func() error {
			_, err := r.ask("files", "watch", map[string]any{"name": function, "dir": at("a"), "file": path})
			return err
		})
	}
	options := func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	call("mkdir-recursive", "mkdir", "/a/b", options("recursive", true))
	call("mkdir-again", "mkdir", "/a")
	call("mkdir-without-parent", "mkdir", "/no/b")
	call("write-text", "writeTextFile", "/a/한글.txt", "한국어 😀\r\nsecond\n\nlast")
	call("read-text", "readTextFile", "/a/한글.txt")
	file("read-lines", "fileLines", "a/한글.txt")
	call("append", "writeTextFile", "/a/한글.txt", "+", options("append", true))
	call("write-not-there", "writeTextFile", "/a/none.txt", "x", options("create", false))
	call("write-new-again", "writeTextFile", "/a/한글.txt", "x", options("createNew", true))
	call("write-bytes", "writeFile", "/a/bytes", bytesOf("\x00\xff\x80abc"))
	call("read-bytes", "readFile", "/a/bytes")
	call("read-text-of-bytes", "readTextFile", "/a/bytes")
	stat("stat", "stat", "a/bytes")
	stat("stat-folder", "stat", "a")
	stat("lstat", "lstat", "a/bytes")
	call("size-of-folder", "size", "/a")
	file("handle", "fileHandle", "a/handle")
	call("copy", "copyFile", "/a/bytes", "/a/b/copy")
	call("rename", "rename", "/a/b/copy", "/a/b/moved")
	call("truncate", "truncate", "/a/b/moved", 2)
	call("read-truncated", "readFile", "/a/b/moved")
	r.step("read-dir", func() error {
		v, err := r.app.ask("main", "plugin", map[string]any{"name": "fs.readDir", "args": []any{at("a")}}, 20*time.Second)
		if err != nil {
			return err
		}
		if m, ok := v.(map[string]any); ok {
			if list, ok := m["value"].([]any); ok { // in no order
				slices.SortFunc(list, func(a, b any) int { return strings.Compare(jsonText(a), jsonText(b)) })
			}
		}
		r.putFactMap("files", r.shorten(v))
		return nil
	})
	watch("watch", "watch", "watched")
	watch("watch-immediate", "watchImmediate", "watched-too")
	call("exists", "exists", "/a/b/moved")
	call("exists-not", "exists", "/a/b/copy")
	call("read-missing", "readTextFile", "/a/none.txt")
	call("open-folder", "readTextFile", "/a")
	call("remove-full-folder", "remove", "/a")
	call("remove-missing", "remove", "/a/none.txt")
	call("remove-all", "remove", "/a", options("recursive", true))
	call("denied", "writeTextFile", "/secret/x", "x")
	call("outside", "readTextFile", "/../outside.txt")
	r.step("outside-by-link", func() error {
		// A link in the open folder to a file outside of it. Windows asks for a right to make one.
		outside := filepath.Join(r.storage.root, "outside.txt")
		if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
			return err
		}
		if err := os.Symlink(outside, at("link")); err != nil && runtime.GOOS != "windows" {
			return err
		}
		_, err := r.ask("files", "plugin", map[string]any{"name": "fs.readTextFile", "args": []any{at("link")}})
		return err
	})

	call("kept-file", "readTextFile", "/../../kept/한 [1].txt")
	call("kept-folder", "readTextFile", "/../../kept/folder/deep/file")
	call("kept-forbidden", "readTextFile", "/../../kept/folder/secret")
	call("kept-other", "readTextFile", "/../../kept/other")
	r.step("kept-state", func() error {
		file := scopeFile(r.storage)
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		lists, err := decodeScope(data)
		if err != nil {
			return err
		}
		v := r.shorten(lists).([]any)
		for _, list := range v { // in no order
			slices.SortFunc(list.([]any), func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
		}
		r.putFactMap("scope", v)
		r.putFact("scope.lists", len(v))
		return nil
	})
}

// scopeFile is where tauri-plugin-persisted-scope has its state.
func scopeFile(d *storageDirs) string {
	folder := map[string]string{"windows": d.appData, "darwin": filepath.Join(d.home, "Library", "Application Support")}[runtime.GOOS]
	if folder == "" {
		folder = filepath.Join(d.home, ".local", "share")
	}
	return filepath.Join(folder, "io.github.choism4.gouri.parity", ".persisted-scope")
}

// keepScope writes what an earlier start of the application would have left: a file and a folder that are open, and a file
// in the folder that is not.
func keepScope(d *storageDirs) error {
	kept := filepath.Join(d.root, "kept")
	for name, text := range map[string]string{"한 [1].txt": "kept", "folder/deep/file": "in a folder", "folder/secret": "no", "other": "no"} {
		file := filepath.Join(kept, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(scopeFile(d)), 0o755); err != nil {
		return err
	}
	return os.WriteFile(scopeFile(d), encodeScope(
		[]string{filepath.Join(kept, "한 [[]1[]].txt"), filepath.Join(kept, "folder"), filepath.Join(kept, "folder", "**")},
		[]string{filepath.Join(kept, "folder", "secret")}), 0o600)
}

// encodeScope writes the lists as the crate bincode does: each length before what it is the length of, in 8 bytes.
func encodeScope(lists ...[]string) (b []byte) {
	for _, list := range lists {
		b = binary.LittleEndian.AppendUint64(b, uint64(len(list)))
		for _, s := range list {
			b = append(binary.LittleEndian.AppendUint64(b, uint64(len(s))), s...)
		}
	}
	return b
}

func decodeScope(b []byte) (lists []any, err error) {
	next := func() int {
		if len(b) < 8 || binary.LittleEndian.Uint64(b) > uint64(len(b)) {
			err = errors.New("the file of the scope is cut off")
			return 0
		}
		n := int(binary.LittleEndian.Uint64(b)) //nolint:gosec // it is below the length of the file
		b = b[8:]
		return min(n, len(b))
	}
	for range 2 {
		list := []any{}
		for range next() {
			n := next()
			list = append(list, string(b[:n]))
			b = b[n:]
		}
		lists = append(lists, list)
	}
	return lists, err
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

var lineTime = regexp.MustCompile(`(?m)^\[[\d-]+\]\[[\d:]+\]`)

// written finds the files of the plugins in the folders of the application.
func written(d *storageDirs, name string) map[string]any {
	found := map[string]any{}
	_ = filepath.WalkDir(d.root, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || e.Name() != name {
			return nil //nolint:nilerr // a folder that the web view just removed
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := lineTime.ReplaceAllString(string(data), "[time]")
		var v any
		if oracle.Decode(data, &v) == nil {
			text = jsonText(v) // the members have no order in Tauri
		}
		found[normalizeStoragePath(path, d.home, d.localAppData, d.appData)] = text
		return nil
	})
	return found
}

// registered is what the system has about the application: values of the registry, or files of this run. The executable of
// each of the two applications has a name of its own, so it is <exe>.
func (r *run) registered(keys map[string][]string, files ...string) any {
	found := map[string]any{}
	exe := r.app.cmd.Path
	name := filepath.Base(exe)
	if runtime.GOOS == "windows" {
		for key, query := range keys {
			if out, err := exec.Command("reg", append([]string{"query", key}, query...)...).Output(); err == nil {
				found[key] = strings.ReplaceAll(strings.TrimSpace(string(out)), "\r\n", "\n")
			}
		}
	} else {
		for _, file := range files {
			maps.Copy(found, written(r.storage, strings.ReplaceAll(file, "<name>", name)))
		}
	}
	long, err := filepath.EvalSymlinks(exe)
	if err != nil {
		long = exe
	}
	path := regexp.MustCompile("(?i)" + regexp.QuoteMeta(long) + "|" + regexp.QuoteMeta(exe))
	short := func(s string) string {
		return strings.ReplaceAll(path.ReplaceAllString(s, "<exe>"), name+"-handler", "<name>-handler")
	}
	out := map[string]any{}
	for k, v := range found {
		out[short(k)] = short(v.(string))
	}
	return r.shorten(out)
}

func (r *run) startsAtLogin() any {
	const name, folder = "Parity App", `SOFTWARE\Microsoft\Windows\CurrentVersion\`
	keys := map[string][]string{}
	for _, root := range []string{`HKLM\`, `HKCU\`} {
		for _, key := range []string{"Run", `Explorer\StartupApproved\Run`} {
			keys[root+folder+key] = []string{"/v", name}
		}
	}
	return r.registered(keys, name+".plist", name+".desktop")
}

func pluginsScenario(r *run) {
	call := func(name, fact, function string, args ...any) {
		r.step(name, func() error {
			_, err := r.ask(fact, "plugin", map[string]any{"name": function, "args": args})
			return err
		})
	}
	r.step("page-policy", func() error {
		_, err := r.ask("policy", "policy", nil)
		return err
	})
	for _, f := range []string{"platform", "type", "family", "arch", "version", "exeExtension", "eol", "locale", "hostname"} {
		call("os-"+f, "os", "os."+f)
	}
	call("cli", "cli", "cli.getMatches")

	open := func(name, path string, options map[string]any) {
		r.step(name, func() error {
			_, err := r.ask("store", "openStore", map[string]any{"path": path, "options": options})
			return err
		})
	}
	store := func(name, function string, args ...any) {
		r.step(name, func() error {
			_, err := r.ask("store", "store", map[string]any{"name": function, "args": args})
			return err
		})
	}
	open("store-open", "parity.json", map[string]any{"autoSave": false, "defaults": map[string]any{"d": 1}})
	store("store-set", "set", "k", map[string]any{"a": []any{1, nil, "한국어"}})
	store("store-get", "get", "k")
	store("store-get-missing", "get", "none")
	r.step("store-save", func() error {
		_, err := r.ask("store", "store", map[string]any{"name": "save"})
		r.putFactMap("written", written(r.storage, "parity.json"))
		return err
	})
	store("store-delete", "delete", "k")
	store("store-delete-missing", "delete", "none")
	store("store-reload", "reload")
	store("store-has", "has", "k")
	store("store-reset", "reset")
	store("store-entries", "entries")
	store("store-close", "close")
	open("store-open-again", "parity.json", map[string]any{"autoSave": false, "defaults": map[string]any{}})

	// Tauri has a SQLite of its own, and Gouri takes that of the system. These queries mean the same to every version.
	sql := func(name, function, db string, args ...any) {
		r.step(name, func() error {
			_, err := r.ask("sql", "sql", map[string]any{"name": function, "db": db, "args": args})
			return err
		})
	}
	const db = "sqlite:parity.db"
	sql("sql-not-loaded", "select", db, "SELECT 1")
	sql("sql-load", "load", db)
	sql("sql-load-again", "load", db)
	sql("sql-migrations", "select", db, "SELECT version, description, success, hex(checksum) AS checksum FROM _sqlx_migrations")
	sql("sql-insert", "execute", db, "INSERT INTO people (name, size, data) VALUES ($1, $2, x'00ff10'), (?4, ?5, ?6)", []any{"c", 0.1, nil, true, 1 << 53, map[string]any{"b": 1, "a": []any{nil, "😀"}}})
	sql("sql-select", "select", db, "SELECT *, typeof(size) AS type, typeof(data) FROM people ORDER BY id")
	sql("sql-several", "select", db, "SELECT ?, 9007199254740993 AS n; UPDATE people SET size = NULL WHERE id > ?; SELECT count(*) AS n FROM people WHERE size IS NULL", []any{"x", 2})
	sql("sql-unique", "execute", db, "INSERT INTO people (name) VALUES (?)", []any{"한국어"})
	sql("sql-syntax", "execute", db, "SELEC 1")
	sql("sql-unnamed-parameter", "select", db, "SELECT :name", []any{1})
	sql("sql-mysql", "load", "mysql://user@localhost/none")
	sql("sql-close-other", "close", db, "sqlite:other.db")
	sql("sql-close", "close", db, db)
	r.step("sql-closed", func() error {
		_, err := r.ask("sql", "sql", map[string]any{"name": "select", "db": db, "args": []any{"SELECT 1"}})
		files := map[string]any{}
		for _, name := range []string{"parity.db", "parity.db-wal", "parity.db-shm"} {
			for path := range written(r.storage, name) {
				files[path] = true
			}
		}
		r.putFactMap("files", files)
		return err
	})
	sql("sql-reopen", "load", db)
	sql("sql-kept", "select", db, "SELECT count(*) AS n FROM people")

	r.step("log", func() error {
		_, err := r.ask("log", "log", nil)
		return err
	})
	r.step("log-file", func() error {
		r.putFactMap("written", written(r.storage, "Parity App.log"))
		return nil
	})

	const keys = "CommandOrControl+Alt+Shift+K"
	r.activate()
	press := r.chord('k', osinput.Primary()|osinput.Alt|osinput.Shift)
	register := func(name, keys string) {
		r.step(name, func() error {
			_, err := r.ask("shortcut", "shortcuts", map[string]any{"keys": keys})
			return err
		})
	}
	register("shortcut-register", keys)
	call("shortcut-is-registered", "shortcut", "globalShortcut.isRegistered", keys)
	r.step("shortcut-press", press)
	register("shortcut-register-again", keys)
	register("shortcut-unknown", "Ctrl+Nokey")
	call("shortcut-unregister", "shortcut", "globalShortcut.unregister", keys)
	r.step("shortcut-press-after", press)

	// The numbers are the Position of the plugin. The facts of each step have the place of the window.
	for position, name := range []string{"top-left", "top-right", "bottom-left", "bottom-right", "top-center", "bottom-center", "left-center", "right-center", "center"} {
		call("move-"+name, "positioner", "positioner.moveWindow", position)
	}
	const trayLeft, trayBottomCenter, unknown = 9, 14, 15
	call("move-to-tray-unset", "positioner", "positioner.moveWindow", trayLeft)
	call("move-unknown", "positioner", "positioner.moveWindow", unknown)
	call("tray-state", "positioner", "positioner.handleIconState", map[string]any{"rect": map[string]any{
		"position": map[string]any{"x": 600.5, "y": 30}, "size": map[string]any{"width": 24, "height": 22}}})
	call("move-to-tray", "positioner", "positioner.moveWindow", trayLeft)
	call("move-below-tray", "positioner", "positioner.moveWindow", trayBottomCenter)
	call("move-to-tray-constrained", "positioner", "positioner.moveWindowConstrained", trayLeft)

	call("autostart-off", "autostart", "autostart.isEnabled")
	r.step("autostart-enable", func() error {
		if err := os.MkdirAll(filepath.Join(r.storage.home, "Library"), 0o755); err != nil { // which each Mac has
			return err
		}
		_, err := r.ask("autostart", "plugin", map[string]any{"name": "autostart.enable", "args": []any{}})
		r.putFactMap("registered", r.startsAtLogin())
		return err
	})
	call("autostart-on", "autostart", "autostart.isEnabled")
	r.step("autostart-disable", func() error {
		_, err := r.ask("autostart", "plugin", map[string]any{"name": "autostart.disable", "args": []any{}})
		r.putFactMap("registered", r.startsAtLogin())
		return err
	})
	call("autostart-off-again", "autostart", "autostart.isEnabled")

	// Only a scheme of the configuration counts for the command line, but a page may register any.
	const scheme = "parity-app-test"
	link := func(name, function string) {
		r.step(name, func() error {
			_, err := r.ask("link", "plugin", map[string]any{"name": "deepLink." + function, "args": []any{scheme}})
			r.putFactMap("handler", r.registered(map[string][]string{`HKCU\Software\Classes\` + scheme: {"/s"}}, "<name>-handler.desktop", "mimeapps.list"))
			return err
		})
	}
	call("link-current", "link", "deepLink.getCurrent")
	link("link-is-registered-before", "isRegistered")
	link("link-register", "register")
	link("link-is-registered", "isRegistered")
	link("link-unregister", "unregister")
	link("link-is-registered-after", "isRegistered")

	// The same plugins from the native code of the application.
	native := func(name string) {
		r.step("native-"+name, func() error {
			_, err := r.ask("native", "nativePlugins", map[string]any{"step": name})
			return err
		})
	}
	r.step("native-store", func() error {
		_, err := r.ask("native", "nativePlugins", map[string]any{"step": "store"})
		r.putFactMap("written", written(r.storage, "native.json"))
		return err
	})
	open("native-store-page", "native.json", nil)
	native("store-set") // the page gets an event
	store("native-store-page-get", "get", "k")
	native("store-reload")
	native("store-reset")
	native("store-close")
	native("shortcut")
	call("native-shortcut-is-registered", "shortcut", "globalShortcut.isRegistered", keys)
	r.step("native-shortcut-press", press)
	native("shortcut-end")
	native("autostart")
	native("move")
	native("tray")
	native("tray-constrained")

	networkPlugins(r)
}
