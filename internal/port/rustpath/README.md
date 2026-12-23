# Rust paths on a named system

`Unix` and `Windows` select the grammar on every host. This package has no
runtime callers yet. It translates the lexical operations in
[Rust 1.98.1](https://github.com/rust-lang/rust/tree/48a229ceaefd4985c50990b14116b6d856af0985/library/std/src)
under the MIT option (LICENSE-MIT). The standard library comes from the
compiler source tree outside the crates.io scanner. See std.tsv for source
lines at that commit. The regular port ledger covers [dunce 1.0.5](https://docs.rs/crate/dunce/1.0.5/source/src/lib.rs)
from the tauri-cli 2.12.6 lock, CC0-1.0 (LICENSE-CC0).

Paths are byte strings. Supply UTF-8 for Unicode, or WTF-8 to preserve
unpaired Windows UTF-16 surrogates. Slicing on ASCII separators preserves
their bytes. A replacement-character conversion beforehand loses information.
Dunce leaves non-Unicode paths untouched. Hash feeds the Rust 64-bit little
endian stream into a caller-selected hash. It is toolchain-specific.
SetExtension panics on separators as Rust does.

Absolute takes the current directory explicitly. Unix keeps parent components
and the POSIX double slash. Windows accepts drive working directories and
handles lexical dot resolution. Supply Context.FullPath for the exact Windows
API (including device names, trailing spaces and dots, process drive state
and native errors). Verbatim paths bypass it after NUL checking.
Canonicalize delegates actual lookup to the caller. Propagate access errors
even when an earlier metadata lookup succeeded.

The compare workflow builds testdata/record.rs with rustc and the locked
dunce source. Set RUSTPATH_ORACLE to the resulting executable to enable
TestNative. The 30,000 seeded mixed inputs compare all lexical fields and
dunce, plus Unix absolute and verbatim Windows absolute. Another 2,000
compare relative paths under the runner's current directory including Windows
absolute resolution. Four traversal schedules compare components and remaining
bytes before iteration and after each call, including three failed calls.
They cover forward, reverse and alternating directions starting at either end.
The recorder uses Unicode strings. Byte preservation
and error injection have separate Go tests.
