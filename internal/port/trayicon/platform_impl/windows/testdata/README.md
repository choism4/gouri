# The tray scenarios

`upstream` is a small program with the unmodified `tray-icon 0.25.1` from crates.io. It runs a scenario
file and prints what the shell gets, what the crate answers and which events come. The tests of the package
do the same with the Go translation and compare every line.

| File | What |
|---|---|
| `scenarios.txt` | the scenarios with a taskbar of the test, which prints what it gets and refuses what the scenario says |
| `explorer.txt` | those with the taskbar of Windows and a real mouse |
| `upstream.txt` | what the crate printed for `scenarios.txt` on Windows Server 2025, in `tray-windows-compare.yml` |
| `icon.ico` | an icon file with 16x16 and 32x32 |

`TestMatchesRecording` compares `upstream.txt` with the translation on a fake Windows, on every system.
`TestMatchesUpstream` compares a new recording with the translation on the same Windows.

## Run it

It moves the cursor, presses keys and buttons and needs a desktop without a taskbar, so use a computer that
nobody works on. The workflow `tray-windows-compare.yml` does all of this on a runner. By hand, in Git Bash
on Windows, with Rust and Go 1.26, from an empty folder with the content of the repository
(`git archive HEAD | tar -x -C <folder>`):

```sh
cd internal/port/trayicon/platform_impl/windows/testdata/upstream
export CARGO_TARGET_DIR="$PWD/target"
cargo build --release --locked
taskkill //f //im explorer.exe        # only for scenarios.txt; Windows must not start it again
./target/release/tray-icon-windows-reference.exe ../scenarios.txt > target/upstream.txt
cd ../..
TRAY_REFERENCE="$(cygpath -w "$PWD/testdata/upstream/target/upstream.txt")" TRAY_SCENARIOS=scenarios.txt \
  GOURI_GUI_TESTS=1 CGO_ENABLED=0 go test -count=1 -v -run TestMatchesUpstream .
```

For the other file start `explorer.exe` again, give the program `../explorer.txt explorer`, and the test
`TRAY_SCENARIOS=explorer.txt,explorer`. With the taskbar of Windows the test leaves out a move at the place of the event before: the
taskbar repeats moves when it draws, not always equally often. Everything the build writes is in `target`; delete that folder when
done. Cargo keeps the downloaded crates in its own cache, or in the folder that `CARGO_HOME` names.

## The scenario files

One command is one line, `"…"` is one word with `\n`, `\"` and `\\`. The program prints the command and
below it, with two spaces, what happens. `none` is `None`.

| Command | Meaning |
|---|---|
| `scenario <title>` | drop everything and begin again; the cursor goes to 10,10 |
| `icon <i> rgba:<w>x<h>:<seed>` | `Icon::from_rgba`. `short:<bytes>`, `path:<file>[:<w>x<h>]`, `resource:<id>`, `name:<name>` and `handle:<w>x<h>` are the other ways |
| `look <i>` | size, a hash of the colors and the mask of the handle, or that it is destroyed |
| `menu <m> <item>…`, `submenu <m> <item>…` | a menu whose items have these texts and ids |
| `tray <a> [id= icon= tooltip= title= menu= left= right= guid=]` | `TrayIconBuilder` |
| `seticon`, `setmenu`, `settooltip`, `settitle`, `setvisible`, `left`, `right`, `showmenu`, `rect` `<a> …` | the method of the icon |
| `drop <name>` | drop the icon, the menu and the tray of that name |
| `window <a>`, `destroy <a>` | what the hidden window is; destroy it from outside |
| `mouse <a> <what>` | the message of the shell for a click or a move |
| `send <a> <message> <wparam> <lparam>` | any message |
| `cursor <x> <y>`, `hover <dx> <dy>`, `press <button>` | the real cursor and mouse; `hover` counts from the middle of the icon |
| `on <event> <command>` | run the command inside the next event of that kind |
| `keys <key>…` | what to do in the next menu, one each 80 ms: `down`, `enter`, `esc`, `look`, `wait` (until no event came for 400 ms), or a command in quotes |
| `shell rect <l> <t> <r> <b>`, `shell refuse [add] [modify] [delete] [rect]` | what the taskbar of the test answers |
| `taskbar gone`, `taskbar new`, `taskbar <a>` | take it away, bring it back, send `TaskbarCreated` to the icon |
| `restart`, `contrast <0 or 1>` | start the explorer again; high contrast |
| `wait <ms>` | dispatch messages |

A scenario with a title that ends in `(needs Windows)` is left out on the fake Windows.
