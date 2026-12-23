//! JSON through serde's derived code, and a sum over rayon's threads
//! (W54-S03, tests/rust/crates.sh).
use rayon::prelude::*;
use serde::{Deserialize, Serialize};

#[derive(Serialize, Deserialize, Debug, PartialEq)]
struct Wave {
    id: u32,
    name: String,
    slices: Vec<Slice>,
}

#[derive(Serialize, Deserialize, Debug, PartialEq)]
#[serde(rename_all = "lowercase")]
enum Slice {
    Done(u32),
    Todo { id: u32, note: Option<String> },
}

fn wave() -> Wave {
    let slices = vec![Slice::Done(1), Slice::Todo { id: 2, note: Some("crates".into()) }];
    Wave { id: 54, name: "Rust".into(), slices }
}

fn main() {
    let text = serde_json::to_string(&wave()).unwrap();
    println!("json {text}");
    println!("round trip {}", serde_json::from_str::<Wave>(&text).unwrap() == wave());
    println!("error {}", serde_json::from_str::<Wave>("{\"id\": \"x\"}").unwrap_err());
    let sum: u64 = (0..1_000_000u64).into_par_iter().map(|n| n % 7).sum();
    println!("rayon {sum}");
}

#[test]
fn round_trip() {
    assert_eq!(serde_json::from_str::<Wave>(&serde_json::to_string(&wave()).unwrap()).unwrap(), wave());
}
