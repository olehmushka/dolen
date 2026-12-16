//! Agent configuration: a TOML file, with MQTT credentials overridable from
//! the environment so the file never has to hold the password.

use std::fmt;
use std::path::Path;

use serde::Deserialize;

/// Env var naming the config file when `--config` is not given.
pub const CONFIG_ENV: &str = "DOLEN_AGENT_CONFIG";
/// Config file used when neither `--config` nor [`CONFIG_ENV`] is set.
pub const DEFAULT_CONFIG_PATH: &str = "/etc/dolen/agent.toml";
/// Env vars that override `mqtt.username` / `mqtt.password` (same names as `.env`).
pub const MQTT_USER_ENV: &str = "MQTT_USER";
pub const MQTT_PASSWORD_ENV: &str = "MQTT_PASSWORD";

#[derive(Debug, thiserror::Error)]
pub enum ConfigError {
    #[error("read config {path}: {source}")]
    Read {
        path: String,
        source: std::io::Error,
    },
    #[error("parse config: {0}")]
    Parse(#[from] toml::de::Error),
    #[error("invalid config: {0}")]
    Invalid(String),
}

#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Config {
    /// Opaque generated hub id; also an MQTT topic segment.
    pub hub_id: String,
    /// Seconds between heartbeats.
    #[serde(default = "default_heartbeat_interval_s")]
    pub heartbeat_interval_s: u64,
    pub mqtt: MqttConfig,
}

#[derive(Clone, PartialEq, Eq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct MqttConfig {
    pub host: String,
    #[serde(default = "default_port")]
    pub port: u16,
    #[serde(default)]
    pub username: Option<String>,
    #[serde(default)]
    pub password: Option<String>,
    /// Defaults to `dolen-agent-<hub_id>`.
    #[serde(default)]
    pub client_id: Option<String>,
    #[serde(default = "default_keep_alive_s")]
    pub keep_alive_s: u64,
}

impl fmt::Debug for MqttConfig {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("MqttConfig")
            .field("host", &self.host)
            .field("port", &self.port)
            .field("username", &self.username)
            .field("password", &self.password.as_ref().map(|_| "<redacted>"))
            .field("client_id", &self.client_id)
            .field("keep_alive_s", &self.keep_alive_s)
            .finish()
    }
}

fn default_heartbeat_interval_s() -> u64 {
    30
}
fn default_port() -> u16 {
    1883
}
fn default_keep_alive_s() -> u64 {
    30
}

impl Config {
    /// Reads `path`, applies env overrides from the process environment and validates.
    pub fn load(path: &Path) -> Result<Self, ConfigError> {
        let text = std::fs::read_to_string(path).map_err(|source| ConfigError::Read {
            path: path.display().to_string(),
            source,
        })?;
        let mut cfg: Config = toml::from_str(&text)?;
        cfg.apply_env(|k| std::env::var(k).ok());
        cfg.validate()?;
        Ok(cfg)
    }

    /// Parses and validates TOML text without looking at the environment.
    pub fn parse(text: &str) -> Result<Self, ConfigError> {
        let cfg: Config = toml::from_str(text)?;
        cfg.validate()?;
        Ok(cfg)
    }

    /// Overrides MQTT credentials from env vars; empty values are ignored.
    pub fn apply_env(&mut self, get: impl Fn(&str) -> Option<String>) {
        if let Some(u) = get(MQTT_USER_ENV).filter(|v| !v.is_empty()) {
            self.mqtt.username = Some(u);
        }
        if let Some(p) = get(MQTT_PASSWORD_ENV).filter(|v| !v.is_empty()) {
            self.mqtt.password = Some(p);
        }
    }

    pub fn validate(&self) -> Result<(), ConfigError> {
        if !is_device_id(&self.hub_id) {
            return Err(ConfigError::Invalid(format!(
                "hub_id {:?} must match ^[a-z0-9][a-z0-9-]{{0,62}}$",
                self.hub_id
            )));
        }
        if self.heartbeat_interval_s == 0 {
            return Err(ConfigError::Invalid(
                "heartbeat_interval_s must be at least 1".into(),
            ));
        }
        if self.mqtt.host.trim().is_empty() {
            return Err(ConfigError::Invalid("mqtt.host must not be empty".into()));
        }
        if self.mqtt.keep_alive_s == 0 {
            return Err(ConfigError::Invalid(
                "mqtt.keep_alive_s must be at least 1".into(),
            ));
        }
        if self.mqtt.password.is_some() && self.mqtt.username.is_none() {
            return Err(ConfigError::Invalid(
                "mqtt.password is set but mqtt.username is not".into(),
            ));
        }
        Ok(())
    }

    pub fn client_id(&self) -> String {
        self.mqtt
            .client_id
            .clone()
            .unwrap_or_else(|| format!("dolen-agent-{}", self.hub_id))
    }
}

/// `^[a-z0-9][a-z0-9-]{0,62}$` from the v0 envelope schema.
pub fn is_device_id(s: &str) -> bool {
    let b = s.as_bytes();
    !b.is_empty()
        && b.len() <= 63
        && (b[0].is_ascii_lowercase() || b[0].is_ascii_digit())
        && b.iter()
            .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || *c == b'-')
}

#[cfg(test)]
mod tests {
    use super::*;

    const MINIMAL: &str = r#"
hub_id = "hub-7f3a9c"
[mqtt]
host = "localhost"
"#;

    fn err(text: &str) -> String {
        Config::parse(text).unwrap_err().to_string()
    }

    #[test]
    fn minimal_file_gets_defaults() {
        let c = Config::parse(MINIMAL).unwrap();
        assert_eq!(c.hub_id, "hub-7f3a9c");
        assert_eq!(c.heartbeat_interval_s, 30);
        assert_eq!(c.mqtt.port, 1883);
        assert_eq!(c.mqtt.keep_alive_s, 30);
        assert_eq!(c.mqtt.username, None);
        assert_eq!(c.client_id(), "dolen-agent-hub-7f3a9c");
    }

    #[test]
    fn full_file() {
        let c = Config::parse(
            r#"
hub_id = "hub-1"
heartbeat_interval_s = 10
[mqtt]
host = "mosquitto"
port = 1884
username = "dolen"
password = "secret"
client_id = "custom"
keep_alive_s = 15
"#,
        )
        .unwrap();
        assert_eq!(c.heartbeat_interval_s, 10);
        assert_eq!(c.mqtt.port, 1884);
        assert_eq!(c.mqtt.username.as_deref(), Some("dolen"));
        assert_eq!(c.mqtt.password.as_deref(), Some("secret"));
        assert_eq!(c.client_id(), "custom");
        assert_eq!(c.mqtt.keep_alive_s, 15);
    }

    #[test]
    fn missing_hub_id_fails() {
        assert!(err("[mqtt]\nhost = \"h\"\n").contains("hub_id"));
    }

    #[test]
    fn missing_mqtt_fails() {
        assert!(err("hub_id = \"hub-1\"\n").contains("mqtt"));
    }

    #[test]
    fn bad_hub_ids_fail() {
        for id in ["", "Hub", "-hub", "hub/1", "hub_1", &"a".repeat(64)] {
            let text = format!("hub_id = {id:?}\n[mqtt]\nhost = \"h\"\n");
            assert!(err(&text).contains("hub_id"), "{id:?} accepted");
        }
        let ok = format!("hub_id = {:?}\n[mqtt]\nhost = \"h\"\n", "a".repeat(63));
        assert!(Config::parse(&ok).is_ok());
    }

    #[test]
    fn zero_interval_fails() {
        let text = MINIMAL.replace("[mqtt]", "heartbeat_interval_s = 0\n[mqtt]");
        assert!(err(&text).contains("heartbeat_interval_s"));
    }

    #[test]
    fn unknown_key_fails() {
        let text = MINIMAL.replace("[mqtt]", "colour = \"red\"\n[mqtt]");
        assert!(err(&text).contains("colour"));
        let text = format!("{MINIMAL}tls = true\n");
        assert!(err(&text).contains("tls"));
    }

    #[test]
    fn empty_host_fails() {
        assert!(err("hub_id = \"hub-1\"\n[mqtt]\nhost = \" \"\n").contains("mqtt.host"));
    }

    #[test]
    fn password_without_username_fails() {
        let text = format!("{MINIMAL}password = \"p\"\n");
        assert!(err(&text).contains("username"));
    }

    #[test]
    fn env_overrides_credentials() {
        let mut c = Config::parse(MINIMAL).unwrap();
        c.apply_env(|k| match k {
            MQTT_USER_ENV => Some("envuser".into()),
            MQTT_PASSWORD_ENV => Some("envpass".into()),
            _ => None,
        });
        assert_eq!(c.mqtt.username.as_deref(), Some("envuser"));
        assert_eq!(c.mqtt.password.as_deref(), Some("envpass"));
        c.validate().unwrap();
    }

    #[test]
    fn empty_env_is_ignored() {
        let mut c = Config::parse(MINIMAL).unwrap();
        c.apply_env(|_| Some(String::new()));
        assert_eq!(c.mqtt.username, None);
        assert_eq!(c.mqtt.password, None);
    }

    #[test]
    fn debug_redacts_password() {
        let mut c = Config::parse(MINIMAL).unwrap();
        c.mqtt.username = Some("u".into());
        c.mqtt.password = Some("hunter2".into());
        let dbg = format!("{c:?}");
        assert!(!dbg.contains("hunter2"));
        assert!(dbg.contains("<redacted>"));
    }

    #[test]
    fn load_reads_file() {
        let dir = std::env::temp_dir().join(format!("dolen-agent-test-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let path = dir.join("agent.toml");
        std::fs::write(&path, MINIMAL).unwrap();
        let c = Config::load(&path).unwrap();
        assert_eq!(c.hub_id, "hub-7f3a9c");
        std::fs::remove_dir_all(&dir).unwrap();
        assert!(matches!(
            Config::load(&path).unwrap_err(),
            ConfigError::Read { .. }
        ));
    }
}
