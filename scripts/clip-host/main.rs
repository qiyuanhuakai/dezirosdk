//! Offline test adapter. Only the pinned release's manual index evaluator
//! receives input. This executable has no application, IPC or install code.
use clip_policy::{ManualIndexes, check_manual_indexes};
use semver::Version;
use std::io::Read;

fn evaluate() -> Result<String, String> {
    let args: Vec<_> = std::env::args().skip(1).collect();
    let [version, os, cpu] = args.as_slice() else {
        return Err("unexpected arguments".to_owned());
    };
    let installed = Version::parse(version).map_err(|_| "invalid test version")?;
    // Match the v0.3.3 CLI and Darwin host input limit and error code.
    const LIMIT: u64 = 2 * 256 * 1024 + 1024;
    let mut bytes = Vec::new();
    std::io::stdin()
        .take(LIMIT + 1)
        .read_to_end(&mut bytes)
        .map_err(|_| "update_invalid_manifest")?;
    if bytes.len() as u64 > LIMIT {
        return Err("update_invalid_manifest".into());
    }
    let request: ManualIndexes =
        serde_json::from_slice(&bytes).map_err(|_| "update_invalid_manifest")?;
    let status = check_manual_indexes(request, &installed, os, cpu)?;
    serde_json::to_string(&status).map_err(|_| "invalid output".to_owned())
}

fn main() {
    match evaluate() {
        Ok(result) => println!("{result}"),
        Err(code) => {
            eprintln!("error: {code}");
            std::process::exit(1)
        }
    }
}
