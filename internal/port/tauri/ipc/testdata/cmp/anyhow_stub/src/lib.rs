use std::fmt;

#[derive(Debug)]
pub struct Error(String);

impl Error {
    pub fn msg(s: impl fmt::Display) -> Self {
        Self(s.to_string())
    }
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}
