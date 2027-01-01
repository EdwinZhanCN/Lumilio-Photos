//! Keeps this computer from sleeping while its server works: the user may be
//! gone while it indexes, or while a phone sends its photographs.
use std::process::{Child, Command, Stdio};

/// How often in a row the server must be idle before the computer may sleep:
/// between two files of one upload it is, too.
const QUIET: u32 = 2;

/// The hold on the computer. Dropping it lets the computer sleep.
#[derive(Default)]
pub struct Awake {
    hold: Option<Child>,
    quiet: u32,
}

impl Awake {
    /// Takes note of whether the server works now.
    pub fn note(&mut self, working: bool) {
        if working {
            self.quiet = 0;
            // One that somebody ended is taken again.
            if !self.holds() {
                self.hold = hold();
            }
        } else {
            self.quiet += 1;
            if self.quiet >= QUIET {
                self.release();
            }
        }
    }

    fn holds(&mut self) -> bool {
        self.hold.as_mut().is_some_and(|child| matches!(child.try_wait(), Ok(None)))
    }

    fn release(&mut self) {
        if let Some(mut child) = self.hold.take() {
            let _ = child.kill();
            let _ = child.wait();
        }
    }
}

impl Drop for Awake {
    fn drop(&mut self) {
        self.release();
    }
}

/// macOS's own tool holds off idle sleep for as long as it runs, and ends with
/// this process (`-w`). The display may sleep, and a closed lid still sleeps.
fn hold() -> Option<Child> {
    if cfg!(not(target_os = "macos")) {
        return None;
    }
    let pid = std::process::id().to_string();
    Command::new("/usr/bin/caffeinate").args(["-i", "-w", &pid]).stdin(Stdio::null()).stdout(Stdio::null()).stderr(Stdio::null()).spawn().ok()
}

#[cfg(all(test, target_os = "macos"))]
mod tests {
    use super::*;

    #[test]
    fn the_computer_may_sleep_once_the_server_was_idle_twice() {
        let mut awake = Awake::default();
        awake.note(false);
        assert!(!awake.holds());
        awake.note(true);
        assert!(awake.holds());
        awake.note(false);
        assert!(awake.holds());
        awake.note(true);
        awake.note(false);
        assert!(awake.holds());
        awake.note(false);
        assert!(!awake.holds());
    }
}
