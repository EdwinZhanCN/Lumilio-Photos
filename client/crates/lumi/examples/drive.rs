//! Drives the real Lumi as the app does, in an installation apart from the
//! user's (`task desktop:lumi:check`): `start` installs it and has `lumid` run
//! Person Recognition, which needs the smallest model; `stop`, another process,
//! finds that `lumid` still there, waits until it is ready and ends it.
//!
//!   cargo run --example drive -- <start|stop> <directory>
use lumi::{Error, Lumi};
use std::{
    env,
    path::PathBuf,
    thread::sleep,
    time::{Duration, Instant},
};

const READY: Duration = Duration::from_secs(300);

fn main() -> Result<(), Error> {
    let arguments: Vec<_> = env::args_os().skip(1).collect();
    let [step, directory] = &arguments[..] else { panic!("a step and a directory") };
    let directory = PathBuf::from(directory);
    let lumi = Lumi::apart(directory.join("home"), "en".into());
    match step.to_str() {
        Some("start") => start(&lumi, &directory.join("scratch")),
        Some("stop") => stop(&lumi),
        _ => panic!("start or stop"),
    }
}

fn start(lumi: &Lumi, scratch: &std::path::Path) -> Result<(), Error> {
    lumi.install(scratch)?;
    assert!(lumi.is_installed());
    println!("✓ Lumi's own installer installs it");

    let changes = ["--enable=face", "--disable=siglip,ocr,bioclip", "--runtime=cpu", "--region=other"].map(str::to_owned);
    let plan = lumi.plan(&changes)?;
    assert!(plan.enabled == ["face"] && plan.checks.iter().all(|check| !check.blocking), "{plan:?}");
    assert!(!lumi.status()?.running);
    println!("✓ it says what it would do and does nothing yet: {} bytes to download", plan.download_bytes);

    lumi.apply(&changes, true)?;
    let settings = lumi.settings()?.expect("settings");
    assert!(settings.capabilities.face.enabled && !settings.capabilities.ocr.enabled, "{settings:?}");
    println!("✓ it keeps the settings and starts lumid");
    Ok(())
}

fn stop(lumi: &Lumi) -> Result<(), Error> {
    let begun = Instant::now();
    loop {
        let status = lumi.status()?;
        assert!(status.running, "lumid ended with the process that had it started");
        if status.phase.as_deref() == Some("ready") && !status.models.is_empty() && status.models.iter().all(|model| model.phase == "ready") {
            println!("✓ lumid {} outlives that process and gets ready", status.version.unwrap_or_default());
            break;
        }
        let failed = status.phase.as_deref() == Some("failed") || begun.elapsed() > READY;
        assert!(!failed, "{status:?}\n{}", lumi.logs(50)?);
        sleep(Duration::from_secs(1));
    }
    assert!(!lumi.logs(50)?.is_empty());
    println!("✓ it has a log");
    lumi.update()?;
    assert!(lumi.status()?.running);
    println!("✓ it looks for a newer release and still runs");
    lumi.stop()?;
    assert!(!lumi.status()?.running);
    println!("✓ it stops");
    Ok(())
}
