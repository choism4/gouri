use std::collections::BTreeMap;
use std::fmt::Write as _;
use std::fs;
use std::path::PathBuf;

use icu_normalizer::uts46::Uts46MapperBorrowed;
use icu_normalizer::{ComposingNormalizerBorrowed, DecomposingNormalizerBorrowed};
use icu_properties::props::{
    BidiClass, CanonicalCombiningClass, GeneralCategory, IdContinue, IdStart, JoiningType,
};
use icu_properties::{CodePointMapData, CodePointSetData};

fn merge_ranges<T: Copy + PartialEq>(items: impl Iterator<Item = (u32, T)>, skip: Option<T>) -> Vec<(u32, u32, T)> {
    let mut out: Vec<(u32, u32, T)> = Vec::new();
    for (cp, val) in items {
        if skip == Some(val) {
            continue;
        }
        if let Some(last) = out.last_mut() {
            if last.1 + 1 == cp && last.2 == val {
                last.1 = cp;
                continue;
            }
        }
        out.push((cp, cp, val));
    }
    out
}

fn merge_bool_ranges(items: impl Iterator<Item = u32>) -> Vec<(u32, u32)> {
    let mut out: Vec<(u32, u32)> = Vec::new();
    for cp in items {
        if let Some(last) = out.last_mut() {
            if last.1 + 1 == cp {
                last.1 = cp;
                continue;
            }
        }
        out.push((cp, cp));
    }
    out
}

fn is_hangul_syllable(cp: u32) -> bool {
    (0xAC00..=0xD7A3).contains(&cp)
}

fn main() {
    let mapper = Uts46MapperBorrowed::new();
    let nfd = DecomposingNormalizerBorrowed::new_nfd();
    let nfc = ComposingNormalizerBorrowed::new_nfc();
    let gc = CodePointMapData::<GeneralCategory>::new();
    let ccc_map = CodePointMapData::<CanonicalCombiningClass>::new();
    let bc = CodePointMapData::<BidiClass>::new();
    let jt = CodePointMapData::<JoiningType>::new();
    let id_start = CodePointSetData::new::<IdStart>();
    let id_continue = CodePointSetData::new::<IdContinue>();

    let mut ccc_items = Vec::new();
    let mut decomp_entries: Vec<(u32, Vec<u32>)> = Vec::new();
    let mut compose_map: BTreeMap<(u32, u32), u32> = BTreeMap::new();
    let mut ignored_cps = Vec::new();
    let mut disallowed_ranges_items = Vec::new();
    let mut uts46_map_entries: Vec<(u32, String)> = Vec::new();
    let mut mark_cps = Vec::new();
    let mut virama_cps = Vec::new();
    let mut bidi_items = Vec::new();
    let mut joining_items = Vec::new();
    let mut id_start_cps = Vec::new();
    let mut id_continue_cps = Vec::new();

    let mut map_vs_val_exceptions = 0usize;
    let mut max_mapped_len = 0usize;

    // 1. Walk all Unicode scalar values
    for cp in 0u32..=0x10FFFF {
        let Some(c) = char::from_u32(cp) else {
            continue;
        };

        // CCC & virama
        let ccc = ccc_map.get(c).0;
        if ccc != 0 {
            ccc_items.push((cp, ccc));
        }
        if mapper.is_virama(c) {
            virama_cps.push(cp);
            assert_eq!(ccc, 9, "is_virama mismatch with CCC==9 at U+{cp:04X}");
        } else {
            assert_ne!(ccc, 9, "CCC==9 mismatch with is_virama at U+{cp:04X}");
        }

        // GeneralCategory mark
        let g = gc.get(c);
        if matches!(
            g,
            GeneralCategory::NonspacingMark
                | GeneralCategory::SpacingMark
                | GeneralCategory::EnclosingMark
        ) {
            mark_cps.push(cp);
        }

        // BidiClass (compact ID matching idna_adapter masks)
        let b = bc.get(c);
        let b_id: u8 = match b {
            BidiClass::LeftToRight => 1,
            BidiClass::RightToLeft => 2,
            BidiClass::ArabicLetter => 3,
            BidiClass::ArabicNumber => 4,
            BidiClass::EuropeanNumber => 5,
            BidiClass::EuropeanSeparator => 6,
            BidiClass::CommonSeparator => 7,
            BidiClass::EuropeanTerminator => 8,
            BidiClass::OtherNeutral => 9,
            BidiClass::BoundaryNeutral => 10,
            BidiClass::NonspacingMark => 11,
            _ => 0,
        };
        if b_id != 0 {
            bidi_items.push((cp, b_id));
        }

        // JoiningType (compact ID)
        let j = jt.get(c);
        let j_id: u8 = match j {
            JoiningType::Transparent => 1,
            JoiningType::LeftJoining => 2,
            JoiningType::RightJoining => 3,
            JoiningType::DualJoining => 4,
            _ => 0,
        };
        if j_id != 0 {
            joining_items.push((cp, j_id));
        }

        // IdStart / IdContinue (for urlpattern tokenizer)
        if id_start.contains(c) {
            id_start_cps.push(cp);
        }
        if id_continue.contains(c) {
            id_continue_cps.push(cp);
        }

        // Canonical decomposition (NFD)
        if !is_hangul_syllable(cp) {
            let dec: Vec<u32> = nfd.normalize_iter([c].into_iter()).map(|x| x as u32).collect();
            if dec.len() != 1 || dec[0] != cp {
                decomp_entries.push((cp, dec));
            }
        }

        // UTS-46 mapping: compare map_normalize([c]) vs normalize_validate([c]) vs NFC([c])
        let mapped: String = mapper.map_normalize([c].into_iter()).collect();
        let validated: String = mapper.normalize_validate([c].into_iter()).collect();
        let self_nfc: String = nfc.normalize_iter([c].into_iter()).collect();

        if mapped != validated {
            if mapped.is_empty() && validated == "\u{FFFD}" {
                ignored_cps.push(cp);
            } else {
                map_vs_val_exceptions += 1;
                eprintln!(
                    "EXCEPTION U+{cp:04X}: mapped={mapped:?} validated={validated:?}"
                );
            }
        } else if mapped != self_nfc {
            if mapped == "\u{FFFD}" {
                disallowed_ranges_items.push(cp);
            } else {
                max_mapped_len = max_mapped_len.max(mapped.len());
                uts46_map_entries.push((cp, mapped));
            }
        }
    }
    assert_eq!(map_vs_val_exceptions, 0, "unexpected map_normalize vs normalize_validate diffs");

    // 2. Build canonical composition map from all length-2 decompositions (single-step + verify with NFC)
    // A pair (a, b) -> c is a valid NFC primary composite iff NFC([a, b]) == [c] (and not Hangul).
    // Checking all chars whose NFD has length 2 covers canonical decompositions, and to handle
    // chars whose decomposition has >2 chars (e.g., first decomposes to 2), we check every (a, b)
    // pair where NFD(c) starts with NFD(a) and ends with b, wait: in Unicode, a primary composite c
    // has singleton-free canonical decomposition mapping (a, b) where a is starter (ccc=0) or not,
    // and checking ALL pairs (prefix_nfc, last) from decomp_entries covers 100% of them!
    let mut candidate_pairs: Vec<(u32, u32)> = Vec::new();
    for &(_cp, ref dec) in &decomp_entries {
        if dec.len() >= 2 {
            // Try composing adjacent elements in NFC form of prefixes as well as direct 2-char
            let mut prefix = String::new();
            for &x in &dec[..dec.len() - 1] {
                prefix.push(char::from_u32(x).unwrap());
            }
            let prefix_nfc: Vec<u32> = nfc.normalize_iter(prefix.chars()).map(|x| x as u32).collect();
            if prefix_nfc.len() == 1 {
                candidate_pairs.push((prefix_nfc[0], dec[dec.len() - 1]));
            }
            if dec.len() == 2 {
                candidate_pairs.push((dec[0], dec[1]));
            }
            // Also pairwise adjacent in case of multi-step like 0x1FA8
            for w in dec.windows(2) {
                candidate_pairs.push((w[0], w[1]));
            }
        }
    }
    candidate_pairs.sort_unstable();
    candidate_pairs.dedup();
    for (a, b) in candidate_pairs {
        let ca = char::from_u32(a).unwrap();
        let cb = char::from_u32(b).unwrap();
        let out: Vec<u32> = nfc.normalize_iter([ca, cb].into_iter()).map(|x| x as u32).collect();
        if out.len() == 1 {
            let c = out[0];
            if !is_hangul_syllable(c) {
                compose_map.insert((a, b), c);
            }
        }
    }

    let ccc_ranges = merge_ranges(ccc_items.into_iter(), None);
    let bidi_ranges = merge_ranges(bidi_items.into_iter(), None);
    let joining_ranges = merge_ranges(joining_items.into_iter(), None);
    let ignored_ranges = merge_bool_ranges(ignored_cps.into_iter());
    let disallowed_ranges = merge_bool_ranges(disallowed_ranges_items.into_iter());
    let mark_ranges = merge_bool_ranges(mark_cps.into_iter());
    let virama_ranges = merge_bool_ranges(virama_cps.into_iter());
    let id_start_ranges = merge_bool_ranges(id_start_cps.into_iter());
    let id_continue_ranges = merge_bool_ranges(id_continue_cps.into_iter());

    eprintln!(
        "Generated stats: ccc_ranges={} decomp={} compose={} ignored_ranges={} disallowed_ranges={} uts46_map={} max_mapped_len={} mark_ranges={} virama_ranges={} bidi_ranges={} joining_ranges={} id_start_ranges={} id_continue_ranges={}",
        ccc_ranges.len(),
        decomp_entries.len(),
        compose_map.len(),
        ignored_ranges.len(),
        disallowed_ranges.len(),
        uts46_map_entries.len(),
        max_mapped_len,
        mark_ranges.len(),
        virama_ranges.len(),
        bidi_ranges.len(),
        joining_ranges.len(),
        id_start_ranges.len(),
        id_continue_ranges.len()
    );

    // Emit internal/port/url/idna_table_gen.go
    let mut g = String::with_capacity(512 * 1024);
    writeln!(g, "// Code generated from icu_normalizer 2.4.0 and icu_properties 2.4.0 (Unicode 18.0.0, CLDR 49.0.0); DO NOT EDIT.").unwrap();
    writeln!(g, "//").unwrap();
    writeln!(g, "// UNICODE LICENSE V3").unwrap();
    writeln!(g, "// Copyright © 2020-2024 Unicode, Inc.").unwrap();
    writeln!(g, "// SPDX-License-Identifier: Unicode-3.0").unwrap();
    writeln!(g, "// See LICENSE-UNICODE in this directory for the full license text.").unwrap();
    writeln!(g, "").unwrap();
    writeln!(g, "package url").unwrap();
    writeln!(g, "").unwrap();
    writeln!(g, "const idnaUnicodeVersion = \"18.0.0\"").unwrap();
    writeln!(g, "").unwrap();
    writeln!(g, "type runeRange struct {{\n\tlo, hi uint32\n}}").unwrap();
    writeln!(g, "type runeValRange struct {{\n\tlo, hi uint32\n\tval    uint8\n}}").unwrap();
    writeln!(g, "type decompEntry struct {{\n\tcp  uint32\n\toff uint16\n\tn   uint8\n}}").unwrap();
    writeln!(g, "type composeEntry struct {{\n\ta, b, c uint32\n}}").unwrap();
    writeln!(g, "type uts46MapEntry struct {{\n\tcp  uint32\n\toff uint32\n\tn   uint8\n}}").unwrap();
    writeln!(g, "").unwrap();

    // Bidi constants
    writeln!(g, "const (").unwrap();
    writeln!(g, "\tbidiOther uint8 = 0").unwrap();
    writeln!(g, "\tbidiL     uint8 = 1").unwrap();
    writeln!(g, "\tbidiR     uint8 = 2").unwrap();
    writeln!(g, "\tbidiAL    uint8 = 3").unwrap();
    writeln!(g, "\tbidiAN    uint8 = 4").unwrap();
    writeln!(g, "\tbidiEN    uint8 = 5").unwrap();
    writeln!(g, "\tbidiES    uint8 = 6").unwrap();
    writeln!(g, "\tbidiCS    uint8 = 7").unwrap();
    writeln!(g, "\tbidiET    uint8 = 8").unwrap();
    writeln!(g, "\tbidiON    uint8 = 9").unwrap();
    writeln!(g, "\tbidiBN    uint8 = 10").unwrap();
    writeln!(g, "\tbidiNSM   uint8 = 11").unwrap();
    writeln!(g, ")").unwrap();
    writeln!(g, "").unwrap();
    writeln!(g, "const (").unwrap();
    writeln!(g, "\tjoinOther       uint8 = 0").unwrap();
    writeln!(g, "\tjoinTransparent uint8 = 1").unwrap();
    writeln!(g, "\tjoinLeft        uint8 = 2").unwrap();
    writeln!(g, "\tjoinRight       uint8 = 3").unwrap();
    writeln!(g, "\tjoinDual        uint8 = 4").unwrap();
    writeln!(g, ")").unwrap();
    writeln!(g, "").unwrap();

    write_val_ranges(&mut g, "cccRanges", &ccc_ranges);
    write_val_ranges(&mut g, "bidiRanges", &bidi_ranges);
    write_val_ranges(&mut g, "joiningRanges", &joining_ranges);
    write_bool_ranges(&mut g, "ignoredRanges", &ignored_ranges);
    write_bool_ranges(&mut g, "disallowedRanges", &disallowed_ranges);
    write_bool_ranges(&mut g, "markRanges", &mark_ranges);
    write_bool_ranges(&mut g, "viramaRanges", &virama_ranges);

    // Decomp pool & index
    let mut decomp_pool: Vec<u32> = Vec::new();
    writeln!(g, "var decompTable = []decompEntry{{").unwrap();
    for (cp, dec) in &decomp_entries {
        let off = decomp_pool.len();
        assert!(off <= u16::MAX as usize);
        assert!(dec.len() <= u8::MAX as usize);
        decomp_pool.extend_from_slice(dec);
        writeln!(g, "\t{{0x{cp:04X}, {off}, {}}},", dec.len()).unwrap();
    }
    writeln!(g, "}}\n").unwrap();
    writeln!(g, "var decompPool = []uint32{{").unwrap();
    for chunk in decomp_pool.chunks(10) {
        g.push('\t');
        for v in chunk {
            write!(g, "0x{v:04X}, ").unwrap();
        }
        g.push('\n');
    }
    writeln!(g, "}}\n").unwrap();

    // Compose table (sorted by (a, b))
    writeln!(g, "var composeTable = []composeEntry{{").unwrap();
    for (&(a, b), &c) in &compose_map {
        writeln!(g, "\t{{0x{a:04X}, 0x{b:04X}, 0x{c:04X}}},").unwrap();
    }
    writeln!(g, "}}\n").unwrap();

    // UTS-46 mapping pool (UTF-8 bytes stored in a single Go string constant) & index
    let mut map_bytes = String::new();
    writeln!(g, "var uts46MapTable = []uts46MapEntry{{").unwrap();
    for (cp, mapped) in &uts46_map_entries {
        let off = map_bytes.len();
        assert!(mapped.len() <= u8::MAX as usize);
        map_bytes.push_str(mapped);
        writeln!(g, "\t{{0x{cp:04X}, {off}, {}}},", mapped.len()).unwrap();
    }
    writeln!(g, "}}\n").unwrap();
    write!(g, "const uts46MapData = ").unwrap();
    write_go_escaped_string(&mut g, map_bytes.as_bytes());
    writeln!(g, "\n").unwrap();

    let mut args = std::env::args().skip(1);
    let url_table_path = PathBuf::from(args.next().unwrap_or_else(|| "internal/port/url/idna_table_gen.go".to_string()));
    let up_path = PathBuf::from(args.next().unwrap_or_else(|| "internal/port/urlpattern/id_table_gen.go".to_string()));
    fs::write(&url_table_path, &g).unwrap();
    eprintln!("Wrote {} bytes to {}", g.len(), url_table_path.display());

    // Emit urlpattern_id_table_gen.go (into matchers-oracle-out for Commit 3)
    let mut up = String::with_capacity(64 * 1024);
    writeln!(up, "// Code generated from icu_properties 2.4.0 (Unicode 18.0.0, CLDR 49.0.0); DO NOT EDIT.").unwrap();
    writeln!(up, "//").unwrap();
    writeln!(up, "// UNICODE LICENSE V3").unwrap();
    writeln!(up, "// Copyright © 2020-2024 Unicode, Inc.").unwrap();
    writeln!(up, "// SPDX-License-Identifier: Unicode-3.0").unwrap();
    writeln!(up, "// See LICENSE-UNICODE in this directory for the full license text.").unwrap();
    writeln!(up, "").unwrap();
    writeln!(up, "package urlpattern").unwrap();
    writeln!(up, "").unwrap();
    writeln!(up, "type runeRange struct {{\n\tlo, hi uint32\n}}\n").unwrap();
    write_bool_ranges(&mut up, "idStartRanges", &id_start_ranges);
    write_bool_ranges(&mut up, "idContinueRanges", &id_continue_ranges);

    fs::write(&up_path, &up).unwrap();
    eprintln!("Wrote {} bytes to {}", up.len(), up_path.display());
}

fn write_bool_ranges(out: &mut String, name: &str, ranges: &[(u32, u32)]) {
    writeln!(out, "var {name} = []runeRange{{").unwrap();
    for chunk in ranges.chunks(4) {
        out.push('\t');
        for &(lo, hi) in chunk {
            write!(out, "{{0x{lo:04X}, 0x{hi:04X}}}, ").unwrap();
        }
        out.push('\n');
    }
    writeln!(out, "}}\n").unwrap();
}

fn write_val_ranges(out: &mut String, name: &str, ranges: &[(u32, u32, u8)]) {
    writeln!(out, "var {name} = []runeValRange{{").unwrap();
    for chunk in ranges.chunks(3) {
        out.push('\t');
        for &(lo, hi, v) in chunk {
            write!(out, "{{0x{lo:04X}, 0x{hi:04X}, {v}}}, ").unwrap();
        }
        out.push('\n');
    }
    writeln!(out, "}}\n").unwrap();
}

fn write_go_escaped_string(out: &mut String, bytes: &[u8]) {
    out.push('"');
    for &b in bytes {
        write!(out, "\\x{b:02x}").unwrap();
    }
    out.push('"');
}
