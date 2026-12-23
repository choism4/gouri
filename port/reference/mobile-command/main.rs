// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Headless reference driver for duct 1.1.2.

use std::{
    env, fs, io, thread,
    time::{Duration, Instant},
};

fn marker(name: &str) {
    let start = Instant::now();
    while !std::path::Path::new(name).exists() {
        assert!(start.elapsed() < Duration::from_secs(10));
        thread::sleep(Duration::from_millis(5));
    }
}

fn probe(case: &str, child: &str) -> io::Result<()> {
    let mut c = duct::cmd(child, ["child", case]);
    let full = [("PROBE_VALUE", "inner")];
    c = match case {
        "pipe" | "dup-pipe" => {
            let mut left = duct::cmd(child, ["child", "left"]);
            let mut right = duct::cmd(child, ["child", "right"]);
            if case == "dup-pipe" {
                let dup = |cmd: duct::Expression| -> io::Result<duct::Expression> {
                    Ok(cmd
                        .stdin_file(os_pipe::dup_stdin()?)
                        .stdout_file(os_pipe::dup_stdout()?)
                        .stderr_file(os_pipe::dup_stderr()?))
                };
                left = dup(left)?;
                right = dup(right)?;
            }
            left.pipe(right).start()?.wait()?;
            panic!("expected pipe failure")
        }
        "lookup" | "batch" | "batch-invalid" => {
            let path = env::var_os("PROBE_TOOLS").unwrap();
            let tool = match case {
                "lookup" => duct::cmd("sample-tool", ["child", "lookup"]),
                "batch" => duct::cmd(
                    "gradlew.bat",
                    [
                        "assemble",
                        "project folder",
                        "",
                        r"trailing\",
                        "50%",
                        "a&b",
                        r#"one"two"#,
                    ],
                ),
                _ => duct::cmd("gradlew.bat", ["line\nbreak"]),
            };
            tool.env("Path", path).env("PATH", "unused")
        }
        "replace" => c.full_env(full).env("FORCE_COLOR", "--force-color"),
        "overlay" => c
            .env("PROBE_VALUE", "inner")
            .full_env([("PROBE_VALUE", "outer")]),
        "vars" => c.env("PROBE_VALUE", "inner").env("PROBE_VALUE", "outer"),
        "hooks" | "fail" => c
            .before_spawn(|cmd| {
                cmd.arg("hidden");
                Ok(())
            })
            .before_spawn(|cmd| {
                cmd.arg("outer");
                Ok(())
            }),
        "missing" => duct::cmd("./no-such-mobile-tool", ["hidden"]),
        "unchecked" => c.unchecked(),
        "input" => c.stdin_bytes(b"sent".to_vec()),
        "null" => c.stdin_null(),
        "ignore" => c.stdout_null().stderr_null(),
        "inherit" => c,
        "reverse" => c.stderr_file(os_pipe::dup_stdout()?),
        "mixed" => c.stdout_capture(),
        "read" | "invalid" | "blank" => {
            let s = c.stderr_capture().read()?;
            println!("read {}", hex(s.as_bytes()));
            return Ok(());
        }
        "drop" => {
            drop(c.stdin_null().stdout_null().stderr_null().start()?);
            marker("finished");
            println!("dropped");
            return Ok(());
        }
        "kill" | "tree" => {
            let h = c.stdout_capture().stderr_capture().start()?;
            marker("ready");
            assert!(h.wait_timeout(Duration::from_millis(5))?.is_none());
            h.kill()?;
            if case == "tree" {
                fs::write("release", b"")?;
            }
            let err = h.wait().unwrap_err();
            assert_eq!(err.to_string(), h.wait().unwrap_err().to_string());
            if case == "tree" {
                assert!(std::path::Path::new("finished").exists());
            }
            println!("killed {err}");
            return Ok(());
        }
        _ => panic!(),
    };
    if !matches!(case, "ignore" | "inherit" | "reverse" | "mixed") {
        c = c.stdout_capture().stderr_capture();
    }
    if case == "missing" {
        match c.start() {
            Ok(_) => panic!("unexpected start"),
            Err(e) => {
                println!("start {e}");
                return Ok(());
            }
        }
    }
    let o = c.run()?;
    println!(
        "exit {} {} {}",
        o.status.code().unwrap(),
        hex(&o.stdout),
        hex(&o.stderr)
    );
    Ok(())
}
fn hex(s: &[u8]) -> String {
    s.iter().map(|v| format!("{v:02x}")).collect()
}
fn main() {
    let a: Vec<_> = env::args().collect();
    if let Err(e) = probe(&a[1], &a[2]) {
        println!("error {e}")
    }
}
