# WinIcon boundary recording

From this directory in a fresh git archive, run

```sh
mkdir -p work
export TMPDIR="$PWD/work"
shasum -a 256 -c SHA256SUMS
rustc --edition=2021 main.rs -o work/record
work/record > pixels.txt
```

common.rs and windows_icon.rs are the unmodified src/icon.rs and
src/platform_impl/windows/icon.rs from tao 0.37.3, verified against the crate
checksum in port/upstream.json. The parent tao package carries the licence.
The recorder supplies inert Windows types and records the two input buffers
at CreateIcon for every alpha. It never calls Windows. TestWinIconRecording
checks the same bytes in Go. The live comparison is in port/reference/runtime-window.
