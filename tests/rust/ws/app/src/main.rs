//! Calls C through clib, from many threads at once (W54-S02).
use std::sync::mpsc;

fn main() {
    let n: u32 = std::env::args().nth(1).and_then(|a| a.parse().ok()).unwrap_or(1);
    let (tx, rx) = mpsc::channel();
    for t in 0..8 {
        let tx = tx.clone();
        std::thread::spawn(move || tx.send((t, clib::mix(n, t))).unwrap());
    }
    drop(tx);
    let mut got: Vec<_> = rx.iter().collect();
    got.sort();
    println!("mixed {got:?} by {}", clib::name());
}
