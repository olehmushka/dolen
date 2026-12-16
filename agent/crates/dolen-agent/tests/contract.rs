//! Runs every heartbeat example in `api/v0/examples/heartbeat` through the
//! agent's parser, so Rust structs and the v0 contract cannot drift (ADR 0003).

use std::path::PathBuf;

use chrono::Utc;
use dolen_agent::message::Heartbeat;

fn examples() -> Vec<(String, Vec<u8>)> {
    let dir = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../api/v0/examples/heartbeat");
    let mut out: Vec<_> = std::fs::read_dir(&dir)
        .unwrap_or_else(|e| panic!("read {}: {e}", dir.display()))
        .map(|e| e.unwrap().path())
        .filter(|p| p.extension().is_some_and(|x| x == "json"))
        .map(|p| {
            (
                p.file_name().unwrap().to_string_lossy().into_owned(),
                std::fs::read(&p).unwrap(),
            )
        })
        .collect();
    out.sort();
    out
}

#[test]
fn heartbeat_examples_match_contract() {
    let ex = examples();
    assert!(
        ex.iter().any(|(n, _)| n.starts_with("valid-")),
        "no valid examples"
    );
    assert!(
        ex.iter().any(|(n, _)| n.starts_with("invalid-")),
        "no invalid examples"
    );
    for (name, bytes) in ex {
        let res = Heartbeat::from_json(&bytes);
        if name.starts_with("valid-") {
            assert!(res.is_ok(), "{name} rejected: {:?}", res.err());
        } else if name.starts_with("invalid-") {
            assert!(res.is_err(), "{name} accepted");
        }
    }
}

#[test]
fn generated_heartbeat_round_trips() {
    let hb = Heartbeat::new("hub-7f3a9c", Utc::now(), 3600, Some(0));
    let back = Heartbeat::from_json(&hb.to_json().unwrap()).unwrap();
    assert_eq!(hb, back);
}
