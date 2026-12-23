//! Compiles c/mix.c with cc and ar into a static library (W54-S02): what the
//! cc crate does, without the crate.
use std::{env, path::Path, process::Command};

fn run(program: &str, args: &[&str]) {
    let ok = Command::new(program).args(args).status().unwrap_or_else(|e| panic!("{program}: {e}")).success();
    assert!(ok, "{program} {args:?} failed");
}

fn main() {
    let out = env::var("OUT_DIR").unwrap();
    let (obj, lib) = (Path::new(&out).join("mix.o"), Path::new(&out).join("libmix.a"));
    run("cc", &["-O2", "-fPIC", "-c", "c/mix.c", "-o", obj.to_str().unwrap()]);
    run("ar", &["crs", lib.to_str().unwrap(), obj.to_str().unwrap()]);
    println!("cargo::rustc-link-search=native={out}");
    println!("cargo::rustc-link-lib=static=mix");
    println!("cargo::rerun-if-changed=c/mix.c");
}
