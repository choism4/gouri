// SPDX-License-Identifier: Apache-2.0 OR MIT
#[path = "upstream_mnemonic.rs"]
mod mnemonic;

fn main() {
    for n in 0..1024 {
        let input: String = (0..5).map(|i| ['_', '&', 'A', '한'][(n >> (2*i)) & 3]).collect();
        println!("{}\t{}\t{}", input, mnemonic::to_gtk_mnemonic(&input), mnemonic::from_gtk_mnemonic(&input));
    }
}
