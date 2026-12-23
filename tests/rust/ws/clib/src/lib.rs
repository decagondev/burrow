//! C called from Rust (W54-S02): c/mix.c, compiled by build.rs.
use std::ffi::{CStr, c_char};

unsafe extern "C" {
    fn burrow_mix(a: u32, b: u32) -> u32;
    fn burrow_name() -> *const c_char;
}

/// Mixes two numbers.
pub fn mix(a: u32, b: u32) -> u32 {
    unsafe { burrow_mix(a, b) }
}

/// Which compiler family built the C half.
pub fn name() -> &'static str {
    unsafe { CStr::from_ptr(burrow_name()) }.to_str().unwrap()
}

#[test]
fn mixes() {
    assert_eq!(mix(1, 2), 1 ^ (2 * 31));
}
