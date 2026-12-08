//! Verifies an updater manifest (latest.json) and the artifact it points at with the code
//! tauri-plugin-updater 2.14.1 runs (src/updater.rs): `RemoteRelease` deserialization, the
//! `{os}-{arch}-{installer}` / `{os}-{arch}` target lookup and `verify_signature` with
//! `require_signed_version = true`. The functions below are copied from that file
//! (MIT OR Apache-2.0, Tauri Programme within The Commons Conservancy); only `main` is new.
//!
//! Usage:
//!   updater-reference <latest.json> <os> <arch> <installer> <artifact-file> <pubkey>
//!   updater-reference verify <file> <signature-file> <pubkey> <version>

use base64::Engine;
use minisign_verify::{PublicKey, Signature};
use semver::Version;
use serde::{de::Error as DeError, Deserialize, Deserializer};
use std::{collections::HashMap, str::FromStr};
use time::OffsetDateTime;
use url::Url;

type Result<T> = std::result::Result<T, String>;

#[derive(Debug, Deserialize, Clone)]
pub struct ReleaseManifestPlatform {
    pub url: Url,
    pub signature: String,
}

#[derive(Debug, Clone)]
pub enum RemoteReleaseInner {
    Dynamic(ReleaseManifestPlatform),
    Static { platforms: HashMap<String, ReleaseManifestPlatform> },
}

#[derive(Debug, Clone)]
pub struct RemoteRelease {
    pub version: Version,
    pub notes: Option<String>,
    pub pub_date: Option<OffsetDateTime>,
    pub data: RemoteReleaseInner,
}

impl RemoteRelease {
    pub fn download_url(&self, target: &str) -> Result<&Url> {
        match self.data {
            RemoteReleaseInner::Dynamic(ref platform) => Ok(&platform.url),
            RemoteReleaseInner::Static { ref platforms } => platforms
                .get(target)
                .map_or(Err(format!("target not found: {target}")), |p| Ok(&p.url)),
        }
    }

    pub fn signature(&self, target: &str) -> Result<&String> {
        match self.data {
            RemoteReleaseInner::Dynamic(ref platform) => Ok(&platform.signature),
            RemoteReleaseInner::Static { ref platforms } => platforms
                .get(target)
                .map_or(Err(format!("target not found: {target}")), |p| Ok(&p.signature)),
        }
    }
}

impl<'de> Deserialize<'de> for RemoteRelease {
    fn deserialize<D>(deserializer: D) -> std::result::Result<Self, D::Error>
    where
        D: Deserializer<'de>,
    {
        #[derive(Deserialize)]
        struct InnerRemoteRelease {
            #[serde(alias = "name", deserialize_with = "parse_version")]
            version: Version,
            notes: Option<String>,
            pub_date: Option<String>,
            platforms: Option<HashMap<String, ReleaseManifestPlatform>>,
            url: Option<Url>,
            signature: Option<String>,
        }

        let release = InnerRemoteRelease::deserialize(deserializer)?;

        let pub_date = if let Some(date) = release.pub_date {
            Some(
                OffsetDateTime::parse(&date, &time::format_description::well_known::Rfc3339)
                    .map_err(|e| DeError::custom(format!("invalid value for `pub_date`: {e}")))?,
            )
        } else {
            None
        };

        Ok(RemoteRelease {
            version: release.version,
            notes: release.notes,
            pub_date,
            data: if let Some(platforms) = release.platforms {
                RemoteReleaseInner::Static { platforms }
            } else {
                RemoteReleaseInner::Dynamic(ReleaseManifestPlatform {
                    url: release.url.ok_or_else(|| {
                        DeError::custom("the `url` field was not set on the updater response")
                    })?,
                    signature: release.signature.ok_or_else(|| {
                        DeError::custom("the `signature` field was not set on the updater response")
                    })?,
                })
            },
        })
    }
}

fn parse_version<'de, D>(deserializer: D) -> std::result::Result<Version, D::Error>
where
    D: serde::Deserializer<'de>,
{
    let str = String::deserialize(deserializer)?;

    Version::from_str(str.trim_start_matches('v')).map_err(serde::de::Error::custom)
}

fn verify_signature(
    data: &[u8],
    release_signature: &str,
    pub_key: &str,
    announced_version: &str,
    require_signed_version: bool,
) -> Result<()> {
    let pub_key_decoded = base64_to_string(pub_key)?;
    let public_key = PublicKey::decode(&pub_key_decoded).map_err(|e| e.to_string())?;
    let signature_base64_decoded = base64_to_string(release_signature)?;
    let signature = Signature::decode(&signature_base64_decoded).map_err(|e| e.to_string())?;

    public_key
        .verify(data, &signature, true)
        .map_err(|e| e.to_string())?;

    verify_signed_version(
        signature.trusted_comment(),
        announced_version,
        require_signed_version,
    )
}

fn verify_signed_version(
    trusted_comment: &str,
    announced_version: &str,
    require_signed_version: bool,
) -> Result<()> {
    let Some(signed_version) = signed_version(trusted_comment) else {
        return if require_signed_version {
            Err("missing signed version".into())
        } else {
            Ok(())
        };
    };

    let matches = match (
        Version::from_str(signed_version.trim_start_matches('v')),
        Version::from_str(announced_version.trim_start_matches('v')),
    ) {
        (Ok(signed), Ok(announced)) => signed == announced,
        _ => signed_version == announced_version,
    };

    if matches {
        Ok(())
    } else {
        Err(format!(
            "signed version {signed_version} does not match announced {announced_version}"
        ))
    }
}

fn signed_version(trusted_comment: &str) -> Option<&str> {
    trusted_comment
        .split('\t')
        .find_map(|field| field.strip_prefix("version:"))
}

fn base64_to_string(base64_string: &str) -> Result<String> {
    let decoded_string = &base64::engine::general_purpose::STANDARD
        .decode(base64_string)
        .map_err(|e| e.to_string())?;
    let result = std::str::from_utf8(decoded_string)
        .map_err(|_| format!("signature is not utf8: {base64_string}"))?
        .to_string();
    Ok(result)
}

fn run() -> Result<String> {
    let args: Vec<String> = std::env::args().collect();
    if args.len() == 6 && args[1] == "verify" {
        let data = std::fs::read(&args[2]).map_err(|e| e.to_string())?;
        let signature = std::fs::read_to_string(&args[3]).map_err(|e| e.to_string())?;
        verify_signature(&data, &signature, &args[4], &args[5], true)?;
        return Ok(format!("{}: ok\n", args[2]));
    }
    if args.len() != 7 {
        return Err(
            "usage: updater-reference <latest.json> <os> <arch> <installer> <artifact> <pubkey>"
                .into(),
        );
    }
    let manifest = std::fs::read_to_string(&args[1]).map_err(|e| e.to_string())?;
    let release: RemoteRelease = serde_json::from_str(&manifest).map_err(|e| e.to_string())?;
    let (os, arch, installer) = (&args[2], &args[3], &args[4]);
    // Same order as Updater::get_urls: `{os}-{arch}-{installer}`, then `{os}-{arch}`.
    let targets = [format!("{os}-{arch}-{installer}"), format!("{os}-{arch}")];
    let mut out = String::new();
    for target in &targets {
        let (url, signature) = (release.download_url(target)?, release.signature(target)?);
        let file_name = percent_decode(
            url.path_segments()
                .and_then(|mut s| s.next_back())
                .unwrap_or_default(),
        )?;
        let artifact = std::path::Path::new(&args[5]);
        if artifact.file_name().and_then(|n| n.to_str()) != Some(file_name.as_str()) {
            return Err(format!("{target}: url {url} does not name {}", artifact.display()));
        }
        let data = std::fs::read(artifact).map_err(|e| e.to_string())?;
        verify_signature(&data, signature, &args[6], &release.version.to_string(), true)
            .map_err(|e| format!("{target}: {e}"))?;
        out.push_str(&format!("{target}: ok ({url})\n"));
    }
    let _ = (&release.notes, &release.pub_date);
    Ok(out)
}

/// Decodes %XX escapes in a URL path segment (the artifact name in the manifest URL).
fn percent_decode(segment: &str) -> Result<String> {
    let bytes = segment.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut i = 0;
    while i < bytes.len() {
        if bytes[i] == b'%' && i + 2 < bytes.len() {
            let hex = std::str::from_utf8(&bytes[i + 1..i + 3]).map_err(|e| e.to_string())?;
            out.push(u8::from_str_radix(hex, 16).map_err(|e| format!("bad escape in {segment}: {e}"))?);
            i += 3;
        } else {
            out.push(bytes[i]);
            i += 1;
        }
    }
    String::from_utf8(out).map_err(|e| e.to_string())
}

fn main() {
    match run() {
        Ok(out) => print!("{out}"),
        Err(e) => {
            eprintln!("updater-reference: {e}");
            std::process::exit(1);
        }
    }
}
