//! Keeps this computer from sleeping while its server works: the user may be
//! gone while it indexes, or while a phone sends its photographs.
/// How often in a row the server must be idle before the computer may sleep:
/// between two files of one upload it is, too.
const QUIET: u32 = 2;

/// The hold on the computer. Dropping it lets the computer sleep.
#[derive(Default)]
pub struct Awake {
    hold: Option<Hold>,
    quiet: u32,
}

impl Awake {
    /// Takes note of whether the server works now.
    pub fn note(&mut self, working: bool) {
        if working {
            self.quiet = 0;
            // One that somebody ended is taken again.
            if !self.holds() {
                self.hold = Hold::new();
            }
        } else {
            self.quiet += 1;
            if self.quiet >= QUIET {
                self.hold = None;
            }
        }
    }

    fn holds(&mut self) -> bool {
        self.hold.as_mut().is_some_and(Hold::holds)
    }
}

/// macOS's own tool holds off idle sleep for as long as it runs, and ends with
/// this process (`-w`). The display may sleep, and a closed lid still sleeps.
#[cfg(target_os = "macos")]
struct Hold(std::process::Child);

#[cfg(target_os = "macos")]
impl Hold {
    fn new() -> Option<Self> {
        use std::process::{Command, Stdio};
        let pid = std::process::id().to_string();
        Command::new("/usr/bin/caffeinate").args(["-i", "-w", &pid]).stdin(Stdio::null()).stdout(Stdio::null()).stderr(Stdio::null()).spawn().ok().map(Self)
    }

    fn holds(&mut self) -> bool {
        matches!(self.0.try_wait(), Ok(None))
    }
}

#[cfg(target_os = "macos")]
impl Drop for Hold {
    fn drop(&mut self) {
        let _ = self.0.kill();
        let _ = self.0.wait();
    }
}

/// A power request, which ends with this process and which `powercfg
/// /requests` shows with its reason. Unlike `SetThreadExecutionState` it
/// belongs to no thread. The display may sleep, and a closed lid still sleeps.
#[cfg(windows)]
struct Hold(windows::Handle);

#[cfg(windows)]
impl Hold {
    fn new() -> Option<Self> {
        let mut reason: Vec<u16> = "Lumilio Photos is working on your photos".encode_utf16().chain([0]).collect();
        let context = windows::ReasonContext { version: 0, flags: windows::SIMPLE_STRING, reason: [reason.as_mut_ptr() as usize, 0, 0] };
        // SAFETY: the context and its text live through the call, which copies
        // them, and the handle is this value's own.
        unsafe {
            let request = windows::PowerCreateRequest(&context);
            if request == windows::INVALID_HANDLE {
                return None;
            }
            let hold = Self(request);
            (windows::PowerSetRequest(request, windows::SYSTEM_REQUIRED) != 0).then_some(hold)
        }
    }

    fn holds(&mut self) -> bool {
        true
    }
}

#[cfg(windows)]
impl Drop for Hold {
    fn drop(&mut self) {
        // SAFETY: the handle is open and nobody uses it after this. Closing it
        // ends the request.
        unsafe { windows::CloseHandle(self.0) };
    }
}

/// From `winbase.h` and `minwinbase.h`.
#[cfg(windows)]
mod windows {
    /// Not a pointer, so what holds it may go to another thread.
    pub type Handle = isize;
    pub const INVALID_HANDLE: Handle = -1;
    pub const SIMPLE_STRING: u32 = 1;
    pub const SYSTEM_REQUIRED: i32 = 1;

    /// `REASON_CONTEXT` on 64-bit Windows; a union whose largest member has
    /// the size of three pointers.
    #[repr(C)]
    pub struct ReasonContext {
        pub version: u32,
        pub flags: u32,
        pub reason: [usize; 3],
    }

    #[link(name = "kernel32")]
    unsafe extern "system" {
        pub fn PowerCreateRequest(context: *const ReasonContext) -> Handle;
        pub fn PowerSetRequest(request: Handle, kind: i32) -> i32;
        pub fn CloseHandle(handle: Handle) -> i32;
    }
}

/// Only tests run the app on another system.
#[cfg(not(any(target_os = "macos", windows)))]
struct Hold;

#[cfg(not(any(target_os = "macos", windows)))]
impl Hold {
    fn new() -> Option<Self> {
        None
    }

    fn holds(&mut self) -> bool {
        true
    }
}

#[cfg(all(test, any(target_os = "macos", windows)))]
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
