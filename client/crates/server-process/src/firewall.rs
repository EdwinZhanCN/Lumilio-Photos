//! Lets the local network through Windows's firewall to the server. Reading the
//! firewall's rules needs no permission and changing them an administrator's, so
//! Windows asks the user only when a rule is missing.
use std::{fmt, path::Path};

#[derive(Debug)]
pub enum Refusal {
    /// The user did not give Windows the permission.
    Declined,
    /// Windows could not do it, or something else overrules it; why.
    Failed(String),
}

impl fmt::Display for Refusal {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Declined => write!(f, "the permission was declined"),
            Self::Failed(why) => write!(f, "{why}"),
        }
    }
}

/// Makes sure that the firewall lets others in private networks reach `program`,
/// and waits while Windows asks the user. Other systems ask by themselves.
#[cfg(not(windows))]
pub fn allow_lan(_program: &Path) -> Result<(), Refusal> {
    Ok(())
}

#[cfg(windows)]
pub fn allow_lan(program: &Path) -> Result<(), Refusal> {
    let program = program.to_str().ok_or_else(|| Refusal::Failed(format!("{}: not a name", program.display())))?;
    if windows::is_off() {
        return Ok(());
    }
    let access = || Ok(Access::of(program, &windows::rules()?));
    let change = match access()? {
        Access::Open => return Ok(()),
        // One command does either, so Windows asks once.
        Access::Missing => format!(r#"add rule name="Lumilio Photos" dir=in action=allow profile=private protocol=TCP program="{program}""#),
        // Windows writes one when the user closes its own question.
        Access::Blocked => format!(r#"set rule name=all dir=in program="{program}" new action=allow profile=private enable=yes"#),
    };
    windows::netsh(&format!("advfirewall firewall {change}"))?;
    match access()? {
        Access::Open => Ok(()),
        _ => Err(Refusal::Failed("Windows did not keep the firewall rule".into())),
    }
}

/// What the rules say of a program's TCP connections from private networks.
#[cfg(any(windows, test))]
#[derive(Debug, PartialEq, Eq)]
enum Access {
    Open,
    Missing,
    Blocked,
}

#[cfg(any(windows, test))]
impl Access {
    /// Of rules as the registry has them: `v2.33|Action=Allow|Dir=In|…|`.
    fn of(program: &str, rules: &[String]) -> Self {
        let mut access = Self::Missing;
        for rule in rules {
            let all = |key: &str| rule.split('|').filter_map(|field| field.split_once('=')).filter(|(k, _)| *k == key).map(|(_, value)| value).collect::<Vec<_>>();
            let is = |key: &str, value: &str| all(key).iter().any(|found| found.eq_ignore_ascii_case(value));
            let is_or_any = |key: &str, value: &str| all(key).is_empty() || is(key, value);
            let same_program = all("App").iter().any(|app| app.to_lowercase() == program.to_lowercase());
            if !(same_program && is("Active", "TRUE") && is("Dir", "In") && is_or_any("Profile", "Private") && is_or_any("Protocol", "6")) {
                continue;
            }
            // One for some ports or addresses only is the user's own, and opens
            // or blocks no more than these.
            if rule.split('|').any(|field| ["LPort", "RPort", "LA4", "RA4", "LA6", "RA6", "IF"].iter().any(|key| field.starts_with(key))) {
                continue;
            }
            // A block overrules every rule that allows.
            if is("Action", "Block") {
                return Self::Blocked;
            }
            if is("Action", "Allow") {
                access = Self::Open;
            }
        }
        access
    }
}

#[cfg(windows)]
mod windows {
    use super::Refusal;
    use std::{ffi::c_void, io, ptr::null_mut, thread};

    /// Where the firewall keeps its rules, each the text of a value.
    const RULES: &str = r"SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules";
    /// What it does in private networks.
    const PRIVATE: &str = r"SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\StandardProfile";

    /// Whether the user has no firewall of Windows's in private networks, as
    /// beside another program's.
    pub fn is_off() -> bool {
        let (mut on, mut bytes) = (1u32, 4);
        // SAFETY: both names end with a zero, and `on` has the four bytes.
        let status = unsafe { RegGetValueW(LOCAL_MACHINE, wide(PRIVATE).as_ptr(), wide("EnableFirewall").as_ptr(), IS_DWORD, null_mut(), (&raw mut on).cast(), &mut bytes) };
        status == 0 && on == 0
    }

    pub fn rules() -> Result<Vec<String>, Refusal> {
        let failed = |status: u32| Refusal::Failed(format!("the firewall's rules: {}", io::Error::from_raw_os_error(status as i32)));
        let mut key = null_mut();
        // SAFETY: the path ends with a zero; `key` is closed below.
        let status = unsafe { RegOpenKeyExW(LOCAL_MACHINE, wide(RULES).as_ptr(), 0, QUERY_VALUE, &mut key) };
        if status != 0 {
            return Err(failed(status));
        }
        let mut rules = Vec::new();
        // The longest name that a value may have, and a rule longer than most.
        let (mut name, mut text) = (vec![0u16; 16384], vec![0u16; 4096]);
        let ended = loop {
            let (mut name_length, mut kind, mut bytes) = (name.len() as u32, 0, (text.len() * 2) as u32);
            // SAFETY: both buffers are as long as said.
            let status = unsafe {
                RegEnumValueW(key, rules.len() as u32, name.as_mut_ptr(), &mut name_length, null_mut(), &mut kind, text.as_mut_ptr().cast(), &mut bytes)
            };
            if status == MORE_DATA {
                text.resize(text.len() * 2, 0);
                continue;
            }
            if status != 0 {
                break status;
            }
            let text = &text[..bytes as usize / 2];
            rules.push(String::from_utf16_lossy(text).trim_end_matches('\0').to_owned());
        };
        // SAFETY: opened above.
        unsafe { RegCloseKey(key) };
        if ended == NO_MORE_ITEMS { Ok(rules) } else { Err(failed(ended)) }
    }

    /// Runs Windows's own `netsh` as an administrator, once the user lets it.
    pub fn netsh(arguments: &str) -> Result<(), Refusal> {
        let arguments = arguments.to_owned();
        // The shell wants a thread whose COM is set up in its way.
        thread::spawn(move || run_as_administrator(&arguments)).join().unwrap_or_else(|_| Err(Refusal::Failed("the thread that asks Windows ended".into())))
    }

    fn run_as_administrator(arguments: &str) -> Result<(), Refusal> {
        let failed = |error: io::Error| Refusal::Failed(format!("netsh: {error}"));
        let (verb, file, parameters) = (wide("runas"), wide(&format!(r"{}\netsh.exe", system_directory().map_err(failed)?)), wide(arguments));
        let mut call = Execute {
            size: size_of::<Execute>() as u32,
            mask: NO_CLOSE_PROCESS | NO_ASYNC,
            window: null_mut(),
            verb: verb.as_ptr(),
            file: file.as_ptr(),
            parameters: parameters.as_ptr(),
            directory: null_mut(),
            show: HIDE,
            instance: null_mut(),
            id_list: null_mut(),
            class: null_mut(),
            class_key: null_mut(),
            hot_key: 0,
            icon: null_mut(),
            process: 0,
        };
        // SAFETY: `call` and its texts outlive the call, and COM is left as often
        // as it was entered. The process's handle is this function's to close.
        unsafe {
            let entered = CoInitializeEx(null_mut(), APARTMENT) >= 0;
            let error = if ShellExecuteExW(&mut call) == 0 { Some(io::Error::last_os_error()) } else { None };
            if entered {
                CoUninitialize();
            }
            match error {
                Some(error) if error.raw_os_error() == Some(CANCELLED) => return Err(Refusal::Declined),
                Some(error) => return Err(failed(error)),
                None => {}
            }
            let mut code = 1;
            let done = WaitForSingleObject(call.process, PATIENCE_MS) == 0 && GetExitCodeProcess(call.process, &mut code) != 0;
            CloseHandle(call.process);
            if done && code == 0 { Ok(()) } else { Err(Refusal::Failed(if done { format!("netsh ended with {code}") } else { "netsh did not end".into() })) }
        }
    }

    fn system_directory() -> io::Result<String> {
        let mut path = [0; 260];
        // SAFETY: the buffer is as long as said.
        let length = unsafe { GetSystemDirectoryW(path.as_mut_ptr(), path.len() as u32) } as usize;
        if length == 0 || length > path.len() { Err(io::Error::last_os_error()) } else { Ok(String::from_utf16_lossy(&path[..length])) }
    }

    fn wide(text: &str) -> Vec<u16> {
        text.encode_utf16().chain([0]).collect()
    }

    /// How long `netsh` may take once it runs, which is less than a second.
    const PATIENCE_MS: u32 = 30_000;
    const LOCAL_MACHINE: *mut c_void = 0x8000_0002_u32 as i32 as isize as *mut c_void;
    const QUERY_VALUE: u32 = 1;
    const MORE_DATA: u32 = 234;
    const NO_MORE_ITEMS: u32 = 259;
    /// `RRF_RT_REG_DWORD`.
    const IS_DWORD: u32 = 0x10;
    const CANCELLED: i32 = 1223;
    /// `SEE_MASK_NOCLOSEPROCESS` and `SEE_MASK_NOASYNC`.
    const NO_CLOSE_PROCESS: u32 = 0x40;
    const NO_ASYNC: u32 = 0x100;
    const HIDE: i32 = 0;
    /// `COINIT_APARTMENTTHREADED | COINIT_DISABLE_OLE1DDE`.
    const APARTMENT: u32 = 0x6;

    /// `SHELLEXECUTEINFOW`.
    #[repr(C)]
    struct Execute {
        size: u32,
        mask: u32,
        window: *mut c_void,
        verb: *const u16,
        file: *const u16,
        parameters: *const u16,
        directory: *const u16,
        show: i32,
        instance: *mut c_void,
        id_list: *mut c_void,
        class: *const u16,
        class_key: *mut c_void,
        hot_key: u32,
        icon: *mut c_void,
        process: isize,
    }

    #[link(name = "advapi32")]
    unsafe extern "system" {
        fn RegOpenKeyExW(key: *mut c_void, path: *const u16, options: u32, access: u32, opened: *mut *mut c_void) -> u32;
        fn RegEnumValueW(
            key: *mut c_void,
            index: u32,
            name: *mut u16,
            name_length: *mut u32,
            reserved: *mut u32,
            kind: *mut u32,
            data: *mut u8,
            bytes: *mut u32,
        ) -> u32;
        fn RegGetValueW(
            key: *mut c_void,
            path: *const u16,
            name: *const u16,
            flags: u32,
            kind: *mut u32,
            data: *mut c_void,
            bytes: *mut u32,
        ) -> u32;
        fn RegCloseKey(key: *mut c_void) -> u32;
    }

    #[link(name = "shell32")]
    unsafe extern "system" {
        fn ShellExecuteExW(call: *mut Execute) -> i32;
    }

    #[link(name = "ole32")]
    unsafe extern "system" {
        fn CoInitializeEx(reserved: *mut c_void, model: u32) -> i32;
        fn CoUninitialize();
    }

    #[link(name = "kernel32")]
    unsafe extern "system" {
        fn GetSystemDirectoryW(path: *mut u16, length: u32) -> u32;
        fn WaitForSingleObject(handle: isize, milliseconds: u32) -> u32;
        fn GetExitCodeProcess(process: isize, code: *mut u32) -> i32;
        fn CloseHandle(handle: isize) -> i32;
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const SERVER: &str = r"C:\Users\Ann\AppData\Local\Programs\Lumilio Photos\lumilio-server\bin\lumilio-server.exe";

    fn access(rules: &[&str]) -> Access {
        let rules: Vec<_> = rules.iter().map(|rule| format!("v2.33|{rule}|App={}|Name=x|", SERVER.to_lowercase())).collect();
        Access::of(SERVER, &rules)
    }

    #[test]
    fn a_rule_for_private_networks_or_all_opens_the_server() {
        assert_eq!(access(&["Action=Allow|Active=TRUE|Dir=In|Protocol=6|Profile=Private"]), Access::Open);
        assert_eq!(access(&["Action=Allow|Active=TRUE|Dir=In"]), Access::Open);
        assert_eq!(access(&["Action=Allow|Active=TRUE|Dir=In|Profile=Domain|Profile=Private"]), Access::Open);
    }

    #[test]
    fn a_rule_that_does_not_reach_as_far_opens_nothing() {
        assert_eq!(access(&[]), Access::Missing);
        for rule in [
            "Action=Allow|Active=FALSE|Dir=In",
            "Action=Allow|Active=TRUE|Dir=Out",
            "Action=Allow|Active=TRUE|Dir=In|Profile=Public",
            "Action=Allow|Active=TRUE|Dir=In|Protocol=17",
            "Action=Allow|Active=TRUE|Dir=In|Protocol=6|LPort=6680",
            "Action=Allow|Active=TRUE|Dir=In|RA4=LocalSubnet",
        ] {
            assert_eq!(access(&[rule]), Access::Missing, "{rule}");
        }
        assert_eq!(Access::of(SERVER, &["v2.33|Action=Allow|Active=TRUE|Dir=In|App=C:\\other.exe|".into()]), Access::Missing);
    }

    #[test]
    fn a_block_overrules_what_allows() {
        let allow = "Action=Allow|Active=TRUE|Dir=In|Profile=Private";
        assert_eq!(access(&[allow, "Action=Block|Active=TRUE|Dir=In|Protocol=6|Profile=Private"]), Access::Blocked);
        assert_eq!(access(&["Action=Block|Active=TRUE|Dir=In", allow]), Access::Blocked);
        assert_eq!(access(&[allow, "Action=Block|Active=TRUE|Dir=In|Profile=Public"]), Access::Open);
        assert_eq!(access(&[allow, "Action=Block|Active=FALSE|Dir=In"]), Access::Open);
        assert_eq!(access(&[allow, "Action=Block|Active=TRUE|Dir=In|Protocol=6|LPort=22"]), Access::Open);
    }
}
