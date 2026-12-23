pub mod mime_type {
    pub struct MimeType;
    impl MimeType {
        pub fn parse(magic: &[u8], _path: &str) -> String {
            format!("application/x-stub;len={}", magic.len())
        }
    }
}

pub mod assets {
    use std::collections::HashMap;

    #[derive(Debug, Clone, PartialEq, Eq, Hash)]
    pub struct AssetKey(pub String);
    impl From<&str> for AssetKey {
        fn from(s: &str) -> Self {
            AssetKey(s.to_string())
        }
    }

    #[derive(Default)]
    pub struct EmbeddedAssets(pub HashMap<String, Vec<u8>>);
}

pub mod config {
    pub enum Csp {
        Policy(String),
        DirectiveMap(CspDirectiveMap),
    }

    pub struct CspDirectiveMap(pub String);

    impl std::fmt::Display for Csp {
        fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
            match self {
                Csp::Policy(s) => f.write_str(s),
                Csp::DirectiveMap(m) => f.write_str(&m.0),
            }
        }
    }

    pub trait HeaderAddition {
        fn add_configured_headers(self, headers: Option<&Vec<(String, String)>>) -> Self;
    }

    impl HeaderAddition for http::response::Builder {
        fn add_configured_headers(mut self, headers: Option<&Vec<(String, String)>>) -> Self {
            if let Some(hs) = headers {
                for (k, v) in hs {
                    self = self.header(k.as_str(), v.as_str());
                }
            }
            self
        }
    }
}

pub mod pattern {
    pub mod isolation {
        use serialize_to_javascript::{Options, Result, Serialized, Template};

        pub struct IsolationJavascriptRuntime<'a> {
            pub runtime_aes_gcm_key: &'a [u8; 32],
            pub origin: String,
            pub process_ipc_message_fn: &'static str,
        }

        impl<'a> serialize_to_javascript::private::Sealed for IsolationJavascriptRuntime<'a> {}

        impl<'a> Template for IsolationJavascriptRuntime<'a> {
            fn render(&self, template: &str, _options: &Options) -> Result<Serialized> {
                if template.contains("RENDER_ERROR") {
                    return Err(serde_json::Error::io(std::io::Error::new(
                        std::io::ErrorKind::Other,
                        "forced render error",
                    )));
                }
                // Match real IsolationJavascriptRuntime: keep HTML intact and
                // replace only the template placeholder with serialized JSON.
                let origin_json = serde_json::to_string(&self.origin)?;
                let raw = serde_json::value::RawValue::from_string(origin_json)?;
                let origin_js = Serialized::new(&raw, &Options::default()).into_string();
                let rendered = template.replace("__ORIGIN__", &origin_js);
                let out_raw = serde_json::value::RawValue::from_string(serde_json::to_string(&rendered)?)?;
                // Return raw rendered HTML wrapped in Serialized only because the
                // stub trait requires Serialized (never double-wraps in real Tauri).
                let _ = out_raw;
                Ok(Serialized::new(
                    &serde_json::value::RawValue::from_string(serde_json::json!(rendered).to_string())?,
                    &Options::default(),
                ))
            }
        }
    }
}
