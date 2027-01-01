//! Has Windows's own firewall let others reach a program, which need not exist,
//! as the app does when its server is shared (`task desktop:firewall:check`).
//! Each time that a rule is missing Windows asks for an administrator, except on
//! a computer that asks nobody, as a CI runner.
//!
//!   cargo run --example firewall -- <path of a program>
use server_process::allow_lan;
use std::{env, path::Path, process::Command};

fn main() {
    let program = env::args().nth(1).expect("the path of a program");
    let allow = || allow_lan(Path::new(&program)).unwrap_or_else(|refusal| panic!("{refusal}"));
    let of_program = format!("program={program}");
    let firewall = |arguments: &[&str]| Command::new("netsh").args(["advfirewall", "firewall"]).args(arguments).arg(&of_program).output().expect("netsh").status.success();
    let clear = || firewall(&["delete", "rule", "name=all"]);
    // By the program's name alone: `reg` may write its directory in another
    // character set.
    let name = Path::new(&program).file_name().and_then(|name| name.to_str()).expect("a name");
    let rules = || {
        let key = r"HKLM\SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules";
        let output = Command::new("reg").args(["query", key]).output().expect("reg").stdout;
        String::from_utf8_lossy(&output).lines().filter(|rule| rule.contains(&format!("\\{name}|"))).count()
    };

    clear();
    assert_eq!(rules(), 0);
    allow();
    assert_eq!(rules(), 1);
    println!("✓ a rule is made");
    allow();
    assert_eq!(rules(), 1);
    println!("✓ with a rule nothing is done");
    clear();

    assert!(firewall(&["add", "rule", "name=lumilio-server.exe", "dir=in", "action=block", "protocol=TCP"]));
    allow();
    assert_eq!(rules(), 1);
    println!("✓ a rule that blocks allows now");
    clear();
    assert_eq!(rules(), 0);
}
