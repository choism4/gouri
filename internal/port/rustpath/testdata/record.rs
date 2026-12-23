// SPDX-License-Identifier: MIT
use std::{
    hash::{Hash, Hasher},
    io::{self, BufRead},
    path::{Component, Path, Prefix},
};
struct Fnv(u64);
impl Hasher for Fnv {
    fn finish(&self) -> u64 {
        self.0
    }
    fn write(&mut self, bytes: &[u8]) {
        for &b in bytes {
            self.0 = (self.0 ^ b as u64).wrapping_mul(1099511628211)
        }
    }
}
fn text(p: &Path) -> &str {
    p.to_str().unwrap()
}
fn opt(v: Option<&Path>) -> String {
    v.map_or("-".into(), |p| format!("+{}", text(p)))
}
fn comp(c: Component) -> String {
    let k = match c {
        Component::Prefix(p) => match p.kind() {
            Prefix::Verbatim(_) => "00",
            Prefix::VerbatimUNC(..) => "01",
            Prefix::VerbatimDisk(_) => "02",
            Prefix::DeviceNS(_) => "03",
            Prefix::UNC(..) => "04",
            Prefix::Disk(_) => "05",
        },
        Component::RootDir => "1",
        Component::CurDir => "2",
        Component::ParentDir => "3",
        Component::Normal(_) => "4",
    };
    format!("{k}{}", c.as_os_str().to_str().unwrap())
}
fn trace(p: &Path, pattern: u32) -> String {
    let mut it = p.components();
    let mut result = vec![text(it.as_path()).to_owned()];
    let mut misses = 0;
    for step in 0..32 {
        let item = if (pattern >> step) & 1 == 0 {
            it.next()
        } else {
            it.next_back()
        };
        if item.is_none() {
            misses += 1;
        }
        result.push(item.map_or("-".into(), comp));
        result.push(text(it.as_path()).to_owned());
        if misses == 3 {
            break;
        }
    }
    result.join("|")
}
fn main() {
    for line in io::stdin().lock().lines() {
        let l = line.unwrap();
        let mut fields = l.split('\t');
        let p = Path::new(fields.next().unwrap());
        let q = Path::new(fields.next().unwrap());
        let ext = fields.next().unwrap();
        let mut pop = p.to_owned();
        let popped = pop.pop();
        let mut file = p.to_owned();
        file.set_file_name(q);
        let mut ex = p.to_owned();
        let changed = ex.set_extension(ext);
        let mut h = Fnv(14695981039346656037);
        p.hash(&mut h);
        let abs = if fields.next() == Some("1") {
            std::path::absolute(p)
                .ok()
                .map_or("-".into(), |v| opt(Some(&v)))
        } else {
            String::new()
        };
        println!(
            "{}",
            [
                p.components().map(comp).collect::<Vec<_>>().join("|"),
                p.components().rev().map(comp).collect::<Vec<_>>().join("|"),
                p.has_root().to_string(),
                p.is_absolute().to_string(),
                text(&p.join(q)).into(),
                popped.to_string(),
                text(&pop).into(),
                text(&file).into(),
                changed.to_string(),
                text(&ex).into(),
                opt(p.file_name().map(Path::new)),
                opt(p.file_stem().map(Path::new)),
                opt(p.extension().map(Path::new)),
                opt(p.strip_prefix(q).ok()),
                p.starts_with(q).to_string(),
                p.ends_with(q).to_string(),
                opt(p.parent()),
                p.ancestors().map(text).collect::<Vec<_>>().join("|"),
                (p == q).to_string(),
                h.finish().to_string(),
                text(dunce::simplified(p)).into(),
                abs,
                trace(p, 0),
                trace(p, u32::MAX),
                trace(p, 0x55555555),
                trace(p, 0xaaaaaaaa),
            ]
            .join("\t")
        );
    }
}
