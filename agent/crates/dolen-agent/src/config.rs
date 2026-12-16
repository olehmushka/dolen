//! Agent configuration: a TOML file, with MQTT credentials overridable from
//! the environment so the file never has to hold the password.

use std::fmt;
use std::net::{IpAddr, SocketAddr};
use std::path::{Path, PathBuf};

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
    #[serde(default)]
    pub checks: ChecksConfig,
    #[serde(default)]
    pub buffer: BufferConfig,
}

/// Network checks. Targets are public hosts only: they are published as
/// `network_check.target`, which the v0 contract says is never a LAN address.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ChecksConfig {
    /// Seconds between rounds of checks.
    #[serde(default = "default_checks_interval_s")]
    pub interval_s: u64,
    /// Timeout of one ping or DNS query, in milliseconds.
    #[serde(default = "default_timeout_ms")]
    pub timeout_ms: u64,
    /// IP addresses to ping (ICMP echo).
    #[serde(default = "default_ping")]
    pub ping: Vec<IpAddr>,
    /// Names to resolve, each against a resolver queried directly.
    #[serde(default = "default_dns")]
    pub dns: Vec<DnsCheck>,
}

#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct DnsCheck {
    /// Name to look up (A record); published as the check's `target`.
    pub name: String,
    /// Resolver: `ip` (port 53) or `ip:port`. Queried directly, not through
    /// the system resolver, so a local cache cannot answer for it.
    pub server: String,
}

impl DnsCheck {
    pub fn server_addr(&self) -> Result<SocketAddr, ConfigError> {
        if let Ok(ip) = self.server.parse::<IpAddr>() {
            return Ok(SocketAddr::new(ip, 53));
        }
        self.server.parse::<SocketAddr>().map_err(|_| {
            ConfigError::Invalid(format!(
                "checks.dns.server {:?} must be an IP or ip:port",
                self.server
            ))
        })
    }
}

impl Default for ChecksConfig {
    fn default() -> Self {
        Self {
            interval_s: default_checks_interval_s(),
            timeout_ms: default_timeout_ms(),
            ping: default_ping(),
            dns: default_dns(),
        }
    }
}

/// On-disk store-and-forward buffer (ADR 0005).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct BufferConfig {
    /// SQLite file; its directory is created if missing.
    #[serde(default = "default_buffer_path")]
    pub path: PathBuf,
    /// Size cap: past it the oldest messages are dropped.
    #[serde(default = "default_max_messages")]
    pub max_messages: u64,
    /// Messages older than this are dropped.
    #[serde(default = "default_max_age_s")]
    pub max_age_s: u64,
}

impl Default for BufferConfig {
    fn default() -> Self {
        Self {
            path: default_buffer_path(),
            max_messages: default_max_messages(),
            max_age_s: default_max_age_s(),
        }
    }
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
fn default_checks_interval_s() -> u64 {
    30
}
fn default_timeout_ms() -> u64 {
    2000
}
fn default_ping() -> Vec<IpAddr> {
    vec![IpAddr::from([1, 1, 1, 1]), IpAddr::from([9, 9, 9, 9])]
}
fn default_dns() -> Vec<DnsCheck> {
    vec![DnsCheck {
        name: "example.com".into(),
        server: "1.1.1.1".into(),
    }]
}
fn default_buffer_path() -> PathBuf {
    PathBuf::from("/var/lib/dolen/agent/buffer.db")
}
fn default_max_messages() -> u64 {
    50_000
}
fn default_max_age_s() -> u64 {
    7 * 24 * 3600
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
        self.checks.validate()?;
        self.buffer.validate()
    }

    pub fn client_id(&self) -> String {
        self.mqtt
            .client_id
            .clone()
            .unwrap_or_else(|| format!("dolen-agent-{}", self.hub_id))
    }
}

impl ChecksConfig {
    fn validate(&self) -> Result<(), ConfigError> {
        if self.interval_s == 0 {
            return Err(ConfigError::Invalid(
                "checks.interval_s must be at least 1".into(),
            ));
        }
        if !(100..=30_000).contains(&self.timeout_ms) {
            return Err(ConfigError::Invalid(
                "checks.timeout_ms must be 100 to 30000".into(),
            ));
        }
        if self.ping.is_empty() && self.dns.is_empty() {
            return Err(ConfigError::Invalid(
                "checks needs at least one ping or dns target".into(),
            ));
        }
        for ip in &self.ping {
            if is_lan_ip(ip) {
                return Err(ConfigError::Invalid(format!(
                    "checks.ping target {ip} is a LAN or local address; targets must be public"
                )));
            }
        }
        for d in &self.dns {
            if d.name.is_empty() || d.name.len() > 253 || d.name.contains(char::is_whitespace) {
                return Err(ConfigError::Invalid(format!(
                    "checks.dns.name {:?} must be 1 to 253 chars, no spaces",
                    d.name
                )));
            }
            d.server_addr()?;
        }
        Ok(())
    }
}

impl BufferConfig {
    fn validate(&self) -> Result<(), ConfigError> {
        if self.path.as_os_str().is_empty() {
            return Err(ConfigError::Invalid("buffer.path must not be empty".into()));
        }
        if self.max_messages == 0 {
            return Err(ConfigError::Invalid(
                "buffer.max_messages must be at least 1".into(),
            ));
        }
        if self.max_age_s < 60 {
            return Err(ConfigError::Invalid(
                "buffer.max_age_s must be at least 60".into(),
            ));
        }
        Ok(())
    }
}

/// Private, loopback, link-local, unspecified, broadcast, CGNAT or IPv6
/// unique-local: never a valid published check target. Documentation ranges
/// (TEST-NET) are allowed so tests can use an unreachable host.
pub fn is_lan_ip(ip: &IpAddr) -> bool {
    match ip {
        IpAddr::V4(v4) => {
            let o = v4.octets();
            v4.is_private()
                || v4.is_loopback()
                || v4.is_link_local()
                || v4.is_unspecified()
                || v4.is_broadcast()
                || (o[0] == 100 && (64..128).contains(&o[1]))
        }
        IpAddr::V6(v6) => {
            let s = v6.segments()[0];
            v6.is_loopback()
                || v6.is_unspecified()
                || (s & 0xfe00) == 0xfc00
                || (s & 0xffc0) == 0xfe80
                || v6
                    .to_ipv4_mapped()
                    .is_some_and(|v4| is_lan_ip(&IpAddr::V4(v4)))
        }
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
        assert_eq!(c.checks, ChecksConfig::default());
        assert_eq!(c.checks.ping.len(), 2);
        assert_eq!(c.buffer, BufferConfig::default());
        assert_eq!(c.buffer.max_messages, 50_000);
    }

    #[test]
    fn checks_and_buffer_sections() {
        let c = Config::parse(&format!(
            r#"{MINIMAL}
[checks]
interval_s = 5
timeout_ms = 500
ping = ["192.0.2.1", "2606:4700:4700::1111"]
[[checks.dns]]
name = "example.invalid"
server = "127.0.0.1:9"
[buffer]
path = "/tmp/b.db"
max_messages = 10
max_age_s = 60
"#
        ))
        .unwrap();
        assert_eq!(c.checks.interval_s, 5);
        assert_eq!(c.checks.ping[0].to_string(), "192.0.2.1");
        assert_eq!(
            c.checks.dns[0].server_addr().unwrap().to_string(),
            "127.0.0.1:9"
        );
        assert_eq!(c.buffer.max_messages, 10);
        let d = DnsCheck {
            name: "a".into(),
            server: "1.1.1.1".into(),
        };
        assert_eq!(d.server_addr().unwrap().port(), 53);
    }

    fn with_checks(body: &str) -> String {
        format!("{MINIMAL}\n[checks]\n{body}\n")
    }

    #[test]
    fn lan_ping_targets_fail() {
        for ip in [
            "192.168.1.1",
            "10.0.0.1",
            "172.16.0.1",
            "127.0.0.1",
            "169.254.1.1",
            "0.0.0.0",
            "100.64.0.1",
            "::1",
            "fd00::1",
            "fe80::1",
            "::ffff:192.168.1.1",
        ] {
            let e = err(&with_checks(&format!("ping = [{ip:?}]")));
            assert!(e.contains("LAN"), "{ip} accepted: {e}");
        }
    }

    #[test]
    fn check_bounds() {
        assert!(err(&with_checks("interval_s = 0")).contains("checks.interval_s"));
        assert!(err(&with_checks("timeout_ms = 50")).contains("timeout_ms"));
        assert!(err(&with_checks("ping = []\ndns = []")).contains("at least one"));
        assert!(err(&with_checks("ping = [\"example.com\"]")).contains("ping"));
        assert!(
            err(&with_checks(
                "dns = [{ name = \"\", server = \"1.1.1.1\" }]"
            ))
            .contains("dns.name")
        );
        assert!(
            err(&with_checks(
                "dns = [{ name = \"a.b\", server = \"resolver\" }]"
            ))
            .contains("dns.server")
        );
        assert!(err(&with_checks("colour = 1")).contains("colour"));
    }

    #[test]
    fn buffer_bounds() {
        let b = |body: &str| format!("{MINIMAL}\n[buffer]\n{body}\n");
        assert!(err(&b("max_messages = 0")).contains("max_messages"));
        assert!(err(&b("max_age_s = 59")).contains("max_age_s"));
        assert!(err(&b("path = \"\"")).contains("buffer.path"));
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
