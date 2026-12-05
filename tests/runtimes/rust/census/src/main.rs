//! main.rs - what a Rust program's std does on a small run (W44-S02): four
//! threads over an Arc<Mutex>, a channel, a file written and read back, an
//! HTTP GET over std::net to the host:port given first (the census's local
//! server). Prints one line per step and "rust: done"; the census counts
//! the system calls. Must never reach beyond the address it is given.
//! Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S02).
use std::io::{Read, Write};
use std::sync::{mpsc, Arc, Mutex};
use std::thread;

fn main() {
    let sum = Arc::new(Mutex::new(0u64));
    let (tx, rx) = mpsc::channel();
    let handles: Vec<_> = (0..4u64)
        .map(|id| {
            let (sum, tx) = (Arc::clone(&sum), tx.clone());
            thread::spawn(move || {
                let s = (0..2_000_000u64).fold(0u64, |a, j| a.wrapping_add(mixer::mix(j + id)));
                *sum.lock().unwrap() += s & 0xff;
                tx.send(id).unwrap();
            })
        })
        .collect();
    for h in handles {
        h.join().unwrap();
    }
    drop(tx);
    println!("rust: threads {}", rx.iter().count());

    let path = std::env::temp_dir().join(format!("census-{}.txt", std::process::id()));
    std::fs::write(&path, "burrow\n").unwrap();
    println!("rust: file {}", std::fs::read_to_string(&path).unwrap().trim());
    std::fs::remove_file(&path).unwrap();

    if let Some(addr) = std::env::args().nth(1) {
        let mut s = std::net::TcpStream::connect(&addr).unwrap();
        write!(s, "GET /hello.txt HTTP/1.0\r\nHost: {addr}\r\n\r\n").unwrap();
        let mut reply = String::new();
        s.read_to_string(&mut reply).unwrap();
        println!("rust: http {}", reply.lines().last().unwrap_or("").trim());
    }
    println!("rust: done");
}

#[cfg(test)]
mod tests {
    #[test]
    fn threads_join() {
        let h = std::thread::spawn(|| mixer::mix(7));
        assert_ne!(h.join().unwrap(), 7);
    }
}
