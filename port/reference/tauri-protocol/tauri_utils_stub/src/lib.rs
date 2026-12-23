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
                // Deterministic stub matching the committed protocol_isolation.jsonl.gz fixture.
                // Note: real IsolationJavascriptRuntime leaves HTML intact and replaces only
                // placeholders (e.g. __TEMPLATE_origin__ -> JSON.parse('"tauri://localhost"')).
                // Because serialize_to_javascript::Serialized has no public raw constructor
                // outside its crate, this stub wraps the rendered string in Serialized::new.
                let rendered = format!(
                    "RENDERED[{};len={}]{}",
                    self.origin,
                    self.runtime_aes_gcm_key.len(),
                    template
                );
                let raw = serde_json::value::RawValue::from_string(serde_json::to_string(&rendered)?)?;
                Ok(Serialized::new(&raw, &Options::default()))
            }
        }
    }
}
