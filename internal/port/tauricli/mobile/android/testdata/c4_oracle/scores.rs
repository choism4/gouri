// SPDX-License-Identifier: Apache-2.0 OR MIT
// Additional device selection cases, compiled directly against 0.7.0.
fn main() {
    for q in [
        "8", "7", "s", "pixel", "px", "pxl", "p8", "s24", "gal", "pix 8", "pro", "6a", "g5", "P",
        "api35", "SM", "é", "서울", "P x", "Σ", "i",
    ] {
        for d in [
            "Pixel 8",
            "Pixel_8_API_35",
            "Pixel 7",
            "Pixel 8 Pro",
            "Galaxy S24",
            "Samsung Galaxy S24",
            "Nexus 6a",
            "Pixel 6a",
            "SM-G550",
            "Pixel 5",
            "Pixel 8a",
            "Phone",
            "pixel8",
            "Écran",
            "서울_5",
            "ςΣ",
            "İp",
        ] {
            let score = sublime_fuzzy::best_match(q, d)
                .map(|m| m.score().to_string())
                .unwrap_or_else(|| "-".to_string());
            println!("{q}\t{d}\t{score}");
        }
    }
}
