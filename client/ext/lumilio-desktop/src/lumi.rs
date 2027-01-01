//! Lumi on this computer: the app installs it and controls it as Lumi's own
//! command does. Its `lumid` is the user's and outlives the app.
use crate::{data_dir, is_released, text};
use lumi::{Error, Lumi as Installation};
use nsh_core::prelude::*;

/// What Lumi does, and how.
#[derive(Clone, Debug, PartialEq, JsObject)]
pub struct LumiSettings {
    pub siglip: bool,
    /// The SigLIP model.
    pub siglip_model: String,
    pub face: bool,
    pub ocr: bool,
    pub bioclip: bool,
    /// Where models come from: `cn` or `other`.
    pub region: String,
    /// `cpu`, `metal`, `cuda`, `vulkan`, or `auto` for the one Lumi recommends.
    pub runtime: String,
    /// The folder of the models; none leaves it where it is.
    pub cache_dir: Option<String>,
}

/// A model as `lumid` has it.
#[derive(Clone, Debug, PartialEq, JsObject)]
pub struct LumiModel {
    pub id: String,
    /// `siglip`, `face`, `ocr` or `bioclip`; empty when unknown.
    pub capability: String,
    /// `waiting`, `downloading`, `loading`, `warming_up`, `ready` or `failed`.
    pub phase: String,
    pub error: Option<String>,
    pub bytes_done: f64,
    pub bytes_total: Option<f64>,
}

/// Lumi on this computer now.
#[derive(Clone, Debug, Default, PartialEq, JsObject)]
pub struct LumiState {
    pub installed: bool,
    /// None before it is set up.
    pub settings: Option<LumiSettings>,
    pub running: bool,
    /// `starting`, `ready`, `failed` or `stopping`; none when `lumid` does not
    /// run or does not answer.
    pub phase: Option<String>,
    pub version: Option<String>,
    pub error: Option<String>,
    pub models: Vec<LumiModel>,
}

/// What new settings would do.
#[derive(Clone, Debug, PartialEq, JsObject)]
pub struct LumiPlan {
    /// Nothing changes.
    pub unchanged: bool,
    pub download_bytes: f64,
    pub memory_bytes: f64,
    /// Photos has to read every photo again for search by meaning.
    pub reindex: bool,
    /// `disk_full`, `memory_high`, `firewall` or `unsafe_cache`.
    pub warnings: Vec<String>,
    /// Lumi refuses the change because of these.
    pub blocking: Vec<String>,
}

/// Lumi on this computer. `language` is what it speaks.
#[module]
pub struct Lumi;

#[module]
impl Lumi {
    /// Whether it is installed, what it was set to do and how it does.
    pub async fn state(language: String) -> Result<LumiState, String> {
        run(language, |lumi| {
            if !lumi.is_installed() {
                return Ok(LumiState::default());
            }
            // Before it is set up, whatever answers at its default address is
            // another installation's.
            let Some(chosen) = lumi.settings()? else {
                return Ok(LumiState { installed: true, ..Default::default() });
            };
            let status = lumi.status()?;
            Ok(LumiState {
                installed: true,
                settings: Some(settings(chosen)),
                running: status.running,
                phase: status.phase,
                version: status.version,
                error: status.error,
                models: status.models.into_iter().map(model).collect(),
            })
        })
        .await
    }

    /// Downloads Lumi with its own installer. It neither sets it up nor starts it.
    pub async fn install(language: String) -> Result<(), String> {
        let scratch = data_dir()?.join("lumi-install");
        run(language, move |lumi| lumi.install(&scratch)).await
    }

    /// What these settings would change, without changing anything.
    pub async fn plan(language: String, settings: LumiSettings) -> Result<LumiPlan, String> {
        run(language, move |lumi| {
            let plan = lumi.plan(&arguments(&settings))?;
            let (blocking, warnings): (Vec<_>, Vec<_>) = plan.checks.into_iter().partition(|check| check.blocking);
            let names = |checks: Vec<lumi::Check>| checks.into_iter().map(|check| check.check).collect();
            Ok(LumiPlan {
                unchanged: plan.unchanged,
                download_bytes: plan.download_bytes as f64,
                memory_bytes: plan.memory_bytes as f64,
                reindex: plan.reindex,
                warnings: names(warnings),
                blocking: names(blocking),
            })
        })
        .await
    }

    /// Saves these settings and, with `start`, has `lumid` run with them.
    /// Lumi takes them back when it does not start.
    pub async fn apply(language: String, settings: LumiSettings, start: bool) -> Result<(), String> {
        run(language, move |lumi| lumi.apply(&arguments(&settings), start)).await
    }

    /// Starts `lumid` with the settings there are.
    pub async fn start(language: String) -> Result<(), String> {
        run(language, |lumi| lumi.start()).await
    }

    /// Stops `lumid`.
    pub async fn stop(language: String) -> Result<(), String> {
        run(language, |lumi| lumi.stop()).await
    }

    /// Installs the newest release, if there is a newer one.
    pub async fn update(language: String) -> Result<(), String> {
        run(language, |lumi| lumi.update()).await
    }

    /// The end of `lumid`'s log.
    pub async fn logs(language: String) -> Result<String, String> {
        run(language, |lumi| lumi.logs(LINES)).await
    }
}

const LINES: u32 = 200;

async fn run<T: Send + 'static>(language: String, work: impl FnOnce(&Installation) -> Result<T, Error> + Send + 'static) -> Result<T, String> {
    let lumi = installation(language)?;
    blocking(move || work(&lumi)).await.map_err(text)?.map_err(|error| match error {
        // The app says this one itself.
        Error::NoRuntime => "visual_c_missing".into(),
        error => text(error),
    })
}

/// The user's installation. An app packaged under another id
/// (`task desktop:sandbox`) has one in its own data directory and at other
/// addresses, so it never touches the user's.
fn installation(language: String) -> Result<Installation, String> {
    let data = data_dir()?;
    if is_released(&data) { Installation::of_user(language).ok_or_else(|| "no home directory".into()) } else { Ok(Installation::apart(data.join("lumi"), language)) }
}

fn settings(settings: lumi::Settings) -> LumiSettings {
    let lumi::Settings { region, runtime, cache_dir, capabilities } = settings;
    let lumi::Capabilities { siglip, face, ocr, bioclip } = capabilities;
    LumiSettings {
        siglip: siglip.enabled,
        siglip_model: siglip.model,
        face: face.enabled,
        ocr: ocr.enabled,
        bioclip: bioclip.enabled,
        region,
        runtime,
        cache_dir: Some(cache_dir.display().to_string()),
    }
}

fn model(model: lumi::Model) -> LumiModel {
    let lumi::Model { id, capability, phase, error, download } = model;
    LumiModel {
        id,
        capability: capability.unwrap_or_default(),
        phase,
        error,
        bytes_done: download.as_ref().map_or(0.0, |download| download.bytes_done as f64),
        bytes_total: download.and_then(|download| download.bytes_total).map(|bytes| bytes as f64),
    }
}

/// What `lumi apply` is told.
fn arguments(settings: &LumiSettings) -> Vec<String> {
    let capabilities = [("siglip", settings.siglip), ("face", settings.face), ("ocr", settings.ocr), ("bioclip", settings.bioclip)];
    let ids = |on: bool| capabilities.iter().filter(|(_, enabled)| *enabled == on).map(|(id, _)| *id).collect::<Vec<_>>().join(",");
    let cache_dir = settings.cache_dir.clone().unwrap_or_default();
    let all = [
        ("--enable", ids(true)),
        ("--disable", ids(false)),
        ("--siglip-model", settings.siglip_model.clone()),
        ("--region", settings.region.clone()),
        ("--runtime", settings.runtime.clone()),
        ("--cache-dir", cache_dir),
    ];
    all.into_iter().filter(|(_, value)| !value.is_empty()).map(|(name, value)| format!("{name}={value}")).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn lumi_is_told_every_setting_there_is() {
        let mut settings =
            LumiSettings { siglip: true, siglip_model: "m".into(), face: false, ocr: true, bioclip: false, region: "cn".into(), runtime: "auto".into(), cache_dir: None };
        assert_eq!(arguments(&settings), ["--enable=siglip,ocr", "--disable=face,bioclip", "--siglip-model=m", "--region=cn", "--runtime=auto"]);
        settings.cache_dir = Some("/my models".into());
        assert_eq!(arguments(&settings).last().unwrap(), "--cache-dir=/my models");
    }
}
