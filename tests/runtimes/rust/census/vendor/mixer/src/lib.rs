//! mixer - a 64-bit finaliser the census program loops over (W44-S02).
//! Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md.

/// Mixes the bits of `x` (MurmurHash3's finaliser, first half).
pub fn mix(mut x: u64) -> u64 {
    x ^= x >> 33;
    x = x.wrapping_mul(0xff51afd7ed558ccd);
    x ^ (x >> 29)
}

#[cfg(test)]
mod tests {
    #[test]
    fn mixes() {
        assert_ne!(super::mix(1), 1);
        assert_eq!(super::mix(0), 0);
    }
}
