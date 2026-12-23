pub mod platform {
    use serde::Serialize;

    #[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
    pub enum Target {
        #[serde(rename = "macOS")]
        MacOS,
        #[serde(rename = "windows")]
        Windows,
        #[serde(rename = "linux")]
        Linux,
        #[serde(rename = "android")]
        Android,
        #[serde(rename = "iOS")]
        IOS,
    }
}

pub mod acl {
    use serde::Serialize;

    #[derive(Debug, Clone, PartialEq, Serialize)]
    #[serde(untagged)]
    pub enum Value {
        Json(serde_json::Value),
    }

    impl From<serde_json::Value> for Value {
        fn from(v: serde_json::Value) -> Self {
            Self::Json(v)
        }
    }

    #[derive(Debug, Clone, PartialEq, Serialize)]
    pub struct Scopes {
        #[serde(skip_serializing_if = "Option::is_none")]
        pub allow: Option<Vec<Value>>,
        #[serde(skip_serializing_if = "Option::is_none")]
        pub deny: Option<Vec<Value>>,
    }

    pub mod resolved {
        #[derive(Debug, Clone)]
        pub struct ResolvedCommand;
    }

    pub mod capability {
        use super::Scopes;
        use crate::platform::Target;
        use serde::Serialize;
        use std::str::FromStr;

        #[derive(Debug, Clone, PartialEq, Serialize)]
        pub struct CapabilityRemote {
            pub urls: Vec<String>,
        }

        impl Default for CapabilityRemote {
            fn default() -> Self {
                Self { urls: Vec::new() }
            }
        }

        #[derive(Debug, Clone, PartialEq, Serialize)]
        #[serde(untagged)]
        pub enum PermissionEntry {
            PermissionRef(String),
            ExtendedPermission {
                identifier: String,
                #[serde(flatten)]
                scope: Scopes,
            },
        }

        #[derive(Debug, Clone, PartialEq, Serialize)]
        pub struct Capability {
            pub identifier: String,
            pub description: String,
            #[serde(skip_serializing_if = "Option::is_none")]
            pub remote: Option<CapabilityRemote>,
            pub local: bool,
            #[serde(skip_serializing_if = "Vec::is_empty")]
            pub windows: Vec<String>,
            #[serde(skip_serializing_if = "Vec::is_empty")]
            pub webviews: Vec<String>,
            pub permissions: Vec<PermissionEntry>,
            #[serde(skip_serializing_if = "Option::is_none")]
            pub platforms: Option<Vec<Target>>,
        }

        #[derive(Debug, Clone, PartialEq, Serialize)]
        #[serde(untagged)]
        pub enum CapabilityFile {
            Capability(Capability),
        }

        impl FromStr for CapabilityFile {
            type Err = serde_json::Error;
            fn from_str(_s: &str) -> Result<Self, Self::Err> {
                // Stub: real parsing is tested in internal/port/tauriutils/acl.
                Err(<serde_json::Error as serde::de::Error>::custom(
                    "stub capability parse",
                ))
            }
        }
    }
}
