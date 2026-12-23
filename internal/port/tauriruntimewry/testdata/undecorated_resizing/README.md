# Recordings of undecorated_resizing.rs

What the unmodified `src/undecorated_resizing.rs` of tauri-runtime-wry 2.12.5 does, for the tests of
[undecorated_resizing.go](../../undecorated_resizing.go).

| File | What it is |
|---|---|
| `calls/` | two programs that build the file of the crate as it is, against small stand-ins for the `windows` and the GTK crates |
| `scripts.py` | writes the scripts for the Windows half |
| `windows.txt.gz` | the scripts with the calls and answers of the Windows half |
| `gtk.txt.gz` | the answers of the GTK half for points in and around windows |
| `live/` | a Windows program that drags the edges of a real window with real input |

## Making the recordings again

Rust, Python 3 and gzip on any system. Everything is written below `target/`, which git ignores, except the
two recordings. From this directory:

```sh
mkdir -p target
curl -fsSL -o target/crate.tgz https://static.crates.io/crates/tauri-runtime-wry/tauri-runtime-wry-2.12.5.crate
echo "b8c14a025255cc9816d401635035075b09b6cc9973b7b8fd7b8fcb8753f30f92  target/crate.tgz" | shasum -a 256 -c
tar -xzf target/crate.tgz -C target
export TRW_SRC_DIR="$PWD/target/tauri-runtime-wry-2.12.5"
export CARGO_TARGET_DIR="$PWD/target/cargo"
cargo build --locked --manifest-path calls/Cargo.toml
python3 scripts.py | target/cargo/debug/record-windows | gzip -9n > windows.txt.gz
target/cargo/debug/record-gtk | gzip -9n > gtk.txt.gz
```

The checksum is the one in `port/upstream.json`. To compare random scripts, which are not in the recording,
with the Go code:

```sh
python3 scripts.py 1 5000 > target/random.txt
(cd ../.. && go test -run TestResizingRandomScripts . \
  -resizing-recorder "$CARGO_TARGET_DIR/debug/record-windows" -resizing-scripts "$PWD/testdata/undecorated_resizing/target/random.txt")
```

The first number is the seed, the second how many scripts.

## The scripts

An empty line begins a script, in which the first window of the application has the number 1. `#` begins a
comment. The recording has each step followed by the calls, indented.

| Step | What happens |
|---|---|
| `new x y width height style dpi frame_x frame_y` | a window of the application |
| `attach window shadows`, `detach window`, `update window shadows` | the three functions of the file |
| `size window width height show style dpi` | the window changes, and gets `WM_SIZE` |
| `parent window message wparam lparam` | a message to the window |
| `child window message wparam x y` | a message to its drag window, with a point in lparam |
| `close window` | the window is destroyed |

A step can end with ` | @n step`, which the application does just before the n-th call of the step, and with
` | !n`, which makes the n-th call fail. During a hit test or a press the first does nothing: none of the
calls in there gives the application a turn.

The simulated system is in `calls/fake-windows/src/sim.rs` and once more in the Go test. It gives numbers of
dead windows to nobody else; the tests of the Go code do.

## The live program

`live/` needs Windows and takes the mouse, so it is for CI runners only. It opens a window without a frame, fills it
with a child as a web view does, and drags its edges, corners and middle with a mouse and a finger. It
prints the position and size before and after each time. `TestResizingLive` runs it, does the same with the
Go code and compares:

```sh
cargo build --locked --manifest-path live/Cargo.toml
cd ../.. && GOURI_GUI_TESTS=1 go test -v -run TestResizingLive . -resizing-live "$CARGO_TARGET_DIR/debug/resizing-live.exe"
```
