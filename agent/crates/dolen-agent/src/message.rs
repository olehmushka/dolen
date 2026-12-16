//! v0 wire messages (`api/v0`). JSON per ADR 0003; unknown fields are ignored.

use chrono::{DateTime, SecondsFormat, Utc};
use serde::{Deserialize, Serialize};
use uuid::Uuid;

use crate::config::is_device_id;

pub const SCHEMA_VERSION: &str = "v0";
pub const HEARTBEAT_KIND: &str = "heartbeat";
/// Crate version, sent as `agent_version`.
pub const AGENT_VERSION: &str = env!("CARGO_PKG_VERSION");

#[derive(Debug, thiserror::Error, PartialEq, Eq)]
pub enum MessageError {
    #[error("decode json: {0}")]
    Json(String),
    #[error("invalid message: {0}")]
    Invalid(&'static str),
}

/// `dolen/v0/<hub_id>/heartbeat`
pub fn heartbeat_topic(hub_id: &str) -> String {
    format!("dolen/{SCHEMA_VERSION}/{hub_id}/heartbeat")
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Heartbeat {
    pub schema_version: String,
    pub kind: String,
    pub hub_id: String,
    /// RFC 3339 UTC ending in `Z`.
    pub ts: String,
    /// Lowercase UUID; this agent always sends UUIDv7 (ADR 0005).
    pub msg_id: String,
    pub agent_version: String,
    pub uptime_s: u64,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub buffered: Option<u64>,
}

impl Heartbeat {
    pub fn new(hub_id: &str, now: DateTime<Utc>, uptime_s: u64, buffered: Option<u64>) -> Self {
        Self {
            schema_version: SCHEMA_VERSION.into(),
            kind: HEARTBEAT_KIND.into(),
            hub_id: hub_id.into(),
            ts: now.to_rfc3339_opts(SecondsFormat::Millis, true),
            msg_id: Uuid::now_v7().as_hyphenated().to_string(),
            agent_version: AGENT_VERSION.into(),
            uptime_s,
            buffered,
        }
    }

    /// Decodes and validates a heartbeat against the v0 contract rules.
    pub fn from_json(bytes: &[u8]) -> Result<Self, MessageError> {
        let hb: Self =
            serde_json::from_slice(bytes).map_err(|e| MessageError::Json(e.to_string()))?;
        hb.validate()?;
        Ok(hb)
    }

    pub fn to_json(&self) -> Result<Vec<u8>, MessageError> {
        serde_json::to_vec(self).map_err(|e| MessageError::Json(e.to_string()))
    }

    pub fn validate(&self) -> Result<(), MessageError> {
        if self.schema_version != SCHEMA_VERSION {
            return Err(MessageError::Invalid("schema_version must be v0"));
        }
        if self.kind != HEARTBEAT_KIND {
            return Err(MessageError::Invalid("kind must be heartbeat"));
        }
        if !is_device_id(&self.hub_id) {
            return Err(MessageError::Invalid("hub_id is not a device id"));
        }
        if !is_utc_timestamp(&self.ts) {
            return Err(MessageError::Invalid("ts is not RFC 3339 UTC ending in Z"));
        }
        if !is_lower_uuid(&self.msg_id) {
            return Err(MessageError::Invalid("msg_id is not a lowercase UUID"));
        }
        if self.agent_version.is_empty() || self.agent_version.len() > 64 {
            return Err(MessageError::Invalid("agent_version must be 1 to 64 chars"));
        }
        Ok(())
    }
}

/// RFC 3339 with a literal `Z` and at most 9 fraction digits, as in the envelope schema.
fn is_utc_timestamp(s: &str) -> bool {
    let Some(body) = s.strip_suffix('Z') else {
        return false;
    };
    let (secs, frac) = match body.split_once('.') {
        Some((a, f)) => (a, Some(f)),
        None => (body, None),
    };
    if let Some(f) = frac
        && (f.is_empty() || f.len() > 9 || !f.bytes().all(|c| c.is_ascii_digit()))
    {
        return false;
    }
    secs.len() == 19 && secs.as_bytes()[10] == b'T' && DateTime::parse_from_rfc3339(s).is_ok()
}

/// `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`
fn is_lower_uuid(s: &str) -> bool {
    let b = s.as_bytes();
    b.len() == 36
        && b.iter().enumerate().all(|(i, c)| match i {
            8 | 13 | 18 | 23 => *c == b'-',
            _ => c.is_ascii_digit() || (b'a'..=b'f').contains(c),
        })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn topic() {
        assert_eq!(heartbeat_topic("hub-1"), "dolen/v0/hub-1/heartbeat");
    }

    #[test]
    fn new_heartbeat_is_valid_v7() {
        let now = DateTime::parse_from_rfc3339("2026-12-16T10:00:00.5Z")
            .unwrap()
            .with_timezone(&Utc);
        let hb = Heartbeat::new("hub-1", now, 42, None);
        hb.validate().unwrap();
        assert_eq!(hb.kind, "heartbeat");
        assert_eq!(hb.schema_version, "v0");
        assert_eq!(hb.ts, "2026-12-16T10:00:00.500Z");
        assert_eq!(hb.uptime_s, 42);
        assert_eq!(hb.agent_version, AGENT_VERSION);
        let id = Uuid::parse_str(&hb.msg_id).unwrap();
        assert_eq!(id.get_version_num(), 7);
        assert_eq!(hb.msg_id, hb.msg_id.to_lowercase());
    }

    #[test]
    fn msg_ids_are_unique() {
        let a = Heartbeat::new("hub-1", Utc::now(), 0, None);
        let b = Heartbeat::new("hub-1", Utc::now(), 0, None);
        assert_ne!(a.msg_id, b.msg_id);
    }

    #[test]
    fn buffered_omitted_when_none() {
        let hb = Heartbeat::new("hub-1", Utc::now(), 0, None);
        let json = String::from_utf8(hb.to_json().unwrap()).unwrap();
        assert!(!json.contains("buffered"));
        let hb = Heartbeat::new("hub-1", Utc::now(), 0, Some(3));
        let json = String::from_utf8(hb.to_json().unwrap()).unwrap();
        assert!(json.contains("\"buffered\":3"));
    }

    #[test]
    fn timestamps() {
        for ok in [
            "2026-12-16T10:00:00Z",
            "2026-12-16T10:00:00.1Z",
            "2026-12-16T10:00:00.123456789Z",
        ] {
            assert!(is_utc_timestamp(ok), "{ok}");
        }
        for bad in [
            "2026-12-16T10:00:00+02:00",
            "2026-12-16T10:00:00.Z",
            "2026-12-16T10:00:00.1234567890Z",
            "2026-12-16 10:00:00Z",
            "2026-13-16T10:00:00Z",
            "2026-12-16T10:00:00z",
        ] {
            assert!(!is_utc_timestamp(bad), "{bad}");
        }
    }

    #[test]
    fn uuids() {
        assert!(is_lower_uuid("019b2a3c-4d5e-7f60-8a1b-2c3d4e5f6a70"));
        assert!(!is_lower_uuid("019B2A3C-4D5E-7F60-8A1B-2C3D4E5F6A70"));
        assert!(!is_lower_uuid("019b2a3c4d5e7f608a1b2c3d4e5f6a70"));
    }
}
