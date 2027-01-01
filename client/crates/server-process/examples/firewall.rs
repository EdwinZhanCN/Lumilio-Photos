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
    // How many rules of the program there are is how often one can be deleted.
    let clear = || firewall(&["delete", "rule", "name=all"]);

    clear();
    allow();
    println!("✓ a rule is made");
    allow();
    assert!(clear() && !clear());

    assert!(firewall(&["add", "rule", "name=lumilio-server.exe", "dir=in", "action=block", "protocol=TCP"]));
    allow();
    println!("✓ a rule that blocks allows now");
    assert!(clear());
}
