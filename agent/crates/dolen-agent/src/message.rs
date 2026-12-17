//! v0 wire messages (`api/v0`). JSON per ADR 0003; unknown fields are ignored.

use chrono::{DateTime, SecondsFormat, SubsecRound, Utc};
use serde::{Deserialize, Serialize};
use uuid::{NoContext, Timestamp, Uuid};

use crate::config::is_device_id;

pub const SCHEMA_VERSION: &str = "v0";
pub const HEARTBEAT_KIND: &str = "heartbeat";
pub const NETWORK_CHECK_KIND: &str = "network_check";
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

/// `dolen/v0/<hub_id>/network/check`
pub fn network_check_topic(hub_id: &str) -> String {
    format!("dolen/{SCHEMA_VERSION}/{hub_id}/network/check")
}

/// A message ready for the buffer: topic, encoded payload and the envelope
/// fields the buffer keeps for logs and expiry.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Outgoing {
    pub topic: String,
    pub payload: Vec<u8>,
    pub msg_id: String,
    pub created: DateTime<Utc>,
}

/// `ts` and `msg_id` from one clock reading (ADR 0005): the UUIDv7's 48-bit
/// millisecond timestamp equals `ts`, which is written with millisecond
/// precision. The other 74 bits are random. `NoContext` on purpose: a
/// monotonic context would keep an earlier timestamp if the clock steps back,
/// and then `msg_id` and `ts` would disagree.
pub fn envelope_ids(now: DateTime<Utc>) -> (DateTime<Utc>, String, String) {
    let now = now.trunc_subsecs(3);
    let secs = u64::try_from(now.timestamp()).unwrap_or(0);
    let id = Uuid::new_v7(Timestamp::from_unix(
        NoContext,
        secs,
        now.timestamp_subsec_nanos(),
    ));
    (
        now,
        now.to_rfc3339_opts(SecondsFormat::Millis, true),
        id.as_hyphenated().to_string(),
    )
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Heartbeat {
    pub schema_version: String,
    pub kind: String,
    pub hub_id: String,
    /// RFC 3339 UTC ending in `Z`.
    pub ts: String,
    /// Lowercase UUIDv7 (ADR 0005); other versions are rejected.
    pub msg_id: String,
    pub agent_version: String,
    pub uptime_s: u64,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub buffered: Option<u64>,
}

impl Heartbeat {
    pub fn new(hub_id: &str, now: DateTime<Utc>, uptime_s: u64, buffered: Option<u64>) -> Self {
        let (_, ts, msg_id) = envelope_ids(now);
        Self {
            schema_version: SCHEMA_VERSION.into(),
            kind: HEARTBEAT_KIND.into(),
            hub_id: hub_id.into(),
            ts,
            msg_id,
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

    /// Encodes the heartbeat for the buffer.
    pub fn outgoing(&self) -> Result<Outgoing, MessageError> {
        outgoing(
            heartbeat_topic(&self.hub_id),
            self.to_json()?,
            &self.msg_id,
            &self.ts,
        )
    }

    pub fn validate(&self) -> Result<(), MessageError> {
        validate_envelope(
            &self.schema_version,
            &self.kind,
            HEARTBEAT_KIND,
            &self.hub_id,
            &self.ts,
            &self.msg_id,
        )?;
        if self.agent_version.is_empty() || self.agent_version.len() > 64 {
            return Err(MessageError::Invalid("agent_version must be 1 to 64 chars"));
        }
        Ok(())
    }
}

/// Which check produced a [`NetworkCheck`].
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum CheckKind {
    Ping,
    Dns,
}

/// Result of one ping or DNS check (`api/v0/schemas/network-check.schema.json`).
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct NetworkCheck {
    pub schema_version: String,
    pub kind: String,
    pub hub_id: String,
    pub ts: String,
    pub msg_id: String,
    pub check: CheckKind,
    /// Configured public host or resolver name; never a LAN address.
    pub target: String,
    pub ok: bool,
    /// Round trip in ms; always present, `null` when the check failed.
    pub latency_ms: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub error: Option<String>,
}

/// Longest `error` the contract allows.
pub const MAX_ERROR_LEN: usize = 256;

impl NetworkCheck {
    /// `result` is the round trip, or a short failure reason (cut to 256 chars).
    pub fn new(
        hub_id: &str,
        now: DateTime<Utc>,
        check: CheckKind,
        target: &str,
        result: Result<std::time::Duration, String>,
    ) -> Self {
        let (_, ts, msg_id) = envelope_ids(now);
        let (ok, latency_ms, error) = match result {
            Ok(d) => (true, Some(d.as_secs_f64() * 1000.0), None),
            Err(e) => (false, None, Some(truncate(&e, MAX_ERROR_LEN))),
        };
        Self {
            schema_version: SCHEMA_VERSION.into(),
            kind: NETWORK_CHECK_KIND.into(),
            hub_id: hub_id.into(),
            ts,
            msg_id,
            check,
            target: target.into(),
            ok,
            latency_ms,
            error,
        }
    }

    pub fn from_json(bytes: &[u8]) -> Result<Self, MessageError> {
        // `latency_ms` is required but may be null: Option alone would accept a missing key.
        let raw: serde_json::Value =
            serde_json::from_slice(bytes).map_err(|e| MessageError::Json(e.to_string()))?;
        if raw.get("latency_ms").is_none() {
            return Err(MessageError::Invalid("latency_ms is required"));
        }
        let m: Self = serde_json::from_value(raw).map_err(|e| MessageError::Json(e.to_string()))?;
        m.validate()?;
        Ok(m)
    }

    pub fn to_json(&self) -> Result<Vec<u8>, MessageError> {
        serde_json::to_vec(self).map_err(|e| MessageError::Json(e.to_string()))
    }

    pub fn outgoing(&self) -> Result<Outgoing, MessageError> {
        outgoing(
            network_check_topic(&self.hub_id),
            self.to_json()?,
            &self.msg_id,
            &self.ts,
        )
    }

    pub fn validate(&self) -> Result<(), MessageError> {
        validate_envelope(
            &self.schema_version,
            &self.kind,
            NETWORK_CHECK_KIND,
            &self.hub_id,
            &self.ts,
            &self.msg_id,
        )?;
        if self.target.is_empty() || self.target.len() > 253 {
            return Err(MessageError::Invalid("target must be 1 to 253 chars"));
        }
        if self.latency_ms.is_some_and(|l| !l.is_finite() || l < 0.0) {
            return Err(MessageError::Invalid("latency_ms must be >= 0"));
        }
        if self
            .error
            .as_ref()
            .is_some_and(|e| e.chars().count() > MAX_ERROR_LEN)
        {
            return Err(MessageError::Invalid("error must be at most 256 chars"));
        }
        Ok(())
    }
}

fn truncate(s: &str, max: usize) -> String {
    s.chars().take(max).collect()
}

fn outgoing(
    topic: String,
    payload: Vec<u8>,
    msg_id: &str,
    ts: &str,
) -> Result<Outgoing, MessageError> {
    let created = DateTime::parse_from_rfc3339(ts)
        .map_err(|_| MessageError::Invalid("ts is not RFC 3339"))?
        .with_timezone(&Utc);
    Ok(Outgoing {
        topic,
        payload,
        msg_id: msg_id.into(),
        created,
    })
}

fn validate_envelope(
    schema_version: &str,
    kind: &str,
    want_kind: &'static str,
    hub_id: &str,
    ts: &str,
    msg_id: &str,
) -> Result<(), MessageError> {
    if schema_version != SCHEMA_VERSION {
        return Err(MessageError::Invalid("schema_version must be v0"));
    }
    if kind != want_kind {
        return Err(MessageError::Invalid("kind does not match the message"));
    }
    if !is_device_id(hub_id) {
        return Err(MessageError::Invalid("hub_id is not a device id"));
    }
    if !is_utc_timestamp(ts) {
        return Err(MessageError::Invalid("ts is not RFC 3339 UTC ending in Z"));
    }
    if !is_lower_uuid_v7(msg_id) {
        return Err(MessageError::Invalid("msg_id is not a lowercase UUIDv7"));
    }
    Ok(())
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

/// `^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`:
/// version 7 and the RFC 9562 variant, the same rule as the backend.
fn is_lower_uuid_v7(s: &str) -> bool {
    let b = s.as_bytes();
    b.len() == 36
        && b.iter().enumerate().all(|(i, c)| match i {
            8 | 13 | 18 | 23 => *c == b'-',
            14 => *c == b'7',
            19 => matches!(c, b'8' | b'9' | b'a' | b'b'),
            _ => c.is_ascii_digit() || (b'a'..=b'f').contains(c),
        })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn topic() {
        assert_eq!(heartbeat_topic("hub-1"), "dolen/v0/hub-1/heartbeat");
        assert_eq!(network_check_topic("hub-1"), "dolen/v0/hub-1/network/check");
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

    fn uuid_ms(id: &str) -> u64 {
        let (s, n) = Uuid::parse_str(id)
            .unwrap()
            .get_timestamp()
            .unwrap()
            .to_unix();
        s * 1000 + u64::from(n) / 1_000_000
    }

    #[test]
    fn msg_id_time_equals_ts() {
        for t in [
            "2026-12-16T10:00:00.123456Z",
            "2026-12-16T10:00:00Z",
            "1999-01-01T00:00:00.999999999Z",
        ] {
            let now = DateTime::parse_from_rfc3339(t).unwrap().with_timezone(&Utc);
            let hb = Heartbeat::new("hub-1", now, 0, None);
            let ts = DateTime::parse_from_rfc3339(&hb.ts).unwrap();
            assert_eq!(uuid_ms(&hb.msg_id), ts.timestamp_millis() as u64, "{t}");
            let nc = NetworkCheck::new("hub-1", now, CheckKind::Dns, "a.b", Err("x".into()));
            let ts = DateTime::parse_from_rfc3339(&nc.ts).unwrap();
            assert_eq!(uuid_ms(&nc.msg_id), ts.timestamp_millis() as u64, "{t}");
        }
    }

    #[test]
    fn network_check_ok_and_failed() {
        let now = Utc::now();
        let ok = NetworkCheck::new(
            "hub-1",
            now,
            CheckKind::Ping,
            "1.1.1.1",
            Ok(std::time::Duration::from_micros(14_200)),
        );
        ok.validate().unwrap();
        assert!(ok.ok);
        assert!((ok.latency_ms.unwrap() - 14.2).abs() < 1e-9);
        assert_eq!(Uuid::parse_str(&ok.msg_id).unwrap().get_version_num(), 7);
        let json = String::from_utf8(ok.to_json().unwrap()).unwrap();
        assert!(json.contains("\"check\":\"ping\""));
        assert!(!json.contains("error"));

        let bad = NetworkCheck::new(
            "hub-1",
            now,
            CheckKind::Dns,
            "example.com",
            Err("e".repeat(300)),
        );
        bad.validate().unwrap();
        assert!(!bad.ok);
        assert_eq!(bad.error.as_ref().unwrap().len(), MAX_ERROR_LEN);
        let json = String::from_utf8(bad.to_json().unwrap()).unwrap();
        assert!(json.contains("\"latency_ms\":null"), "{json}");
        assert_eq!(NetworkCheck::from_json(json.as_bytes()).unwrap(), bad);
    }

    #[test]
    fn network_check_missing_latency_rejected() {
        let nc = NetworkCheck::new("hub-1", Utc::now(), CheckKind::Dns, "a.b", Err("x".into()));
        let mut v: serde_json::Value = serde_json::from_slice(&nc.to_json().unwrap()).unwrap();
        v.as_object_mut().unwrap().remove("latency_ms");
        let bytes = serde_json::to_vec(&v).unwrap();
        assert!(NetworkCheck::from_json(&bytes).is_err());
    }

    #[test]
    fn outgoing_fields() {
        let hb = Heartbeat::new("hub-1", Utc::now(), 0, Some(2));
        let o = hb.outgoing().unwrap();
        assert_eq!(o.topic, "dolen/v0/hub-1/heartbeat");
        assert_eq!(o.msg_id, hb.msg_id);
        assert_eq!(
            o.created.to_rfc3339_opts(SecondsFormat::Millis, true),
            hb.ts
        );
        let nc = NetworkCheck::new(
            "hub-1",
            Utc::now(),
            CheckKind::Ping,
            "1.1.1.1",
            Err("x".into()),
        );
        assert_eq!(nc.outgoing().unwrap().topic, "dolen/v0/hub-1/network/check");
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
        for ok in [
            "019b2a3c-4d5e-7f60-8a1b-2c3d4e5f6a70",
            "019b2a3c-4d5e-7f60-9a1b-2c3d4e5f6a70",
            "019b2a3c-4d5e-7f60-aa1b-2c3d4e5f6a70",
            "019b2a3c-4d5e-7f60-ba1b-2c3d4e5f6a70",
        ] {
            assert!(is_lower_uuid_v7(ok), "{ok}");
        }
        for bad in [
            "019b2a3c-4d5e-4f60-8a1b-2c3d4e5f6a70",  // v4
            "019b2a3c-4d5e-1f60-8a1b-2c3d4e5f6a70",  // v1
            "019b2a3c-4d5e-7f60-ca1b-2c3d4e5f6a70",  // variant c
            "019b2a3c-4d5e-7f60-7a1b-2c3d4e5f6a70",  // variant 7
            "00000000-0000-0000-0000-000000000000",  // nil
            "019B2A3C-4D5E-7F60-8A1B-2C3D4E5F6A70",  // uppercase
            "019b2a3c4d5e7f608a1b2c3d4e5f6a70",      // no dashes
            "019b2a3c-4d5e-7f60-8a1b-2c3d4e5f6a7",   // short
            "019b2a3c-4d5e-7f60-8a1b-2c3d4e5f6a700", // long
            "",
        ] {
            assert!(!is_lower_uuid_v7(bad), "{bad}");
        }
    }

    /// `json` with `id`'s version nibble (index 14) set to 4.
    fn as_v4(json: &[u8], id: &str) -> Vec<u8> {
        let mut v4 = id.to_string();
        v4.replace_range(14..15, "4");
        String::from_utf8(json.to_vec())
            .unwrap()
            .replace(id, &v4)
            .into_bytes()
    }

    #[test]
    fn from_json_rejects_non_v7_msg_id() {
        let want = Err(MessageError::Invalid("msg_id is not a lowercase UUIDv7"));
        let hb = Heartbeat::new("hub-1", Utc::now(), 0, None);
        let bytes = as_v4(&hb.to_json().unwrap(), &hb.msg_id);
        assert_eq!(Heartbeat::from_json(&bytes).map(|_| ()), want);

        let nc = NetworkCheck::new("hub-1", Utc::now(), CheckKind::Dns, "a.b", Err("x".into()));
        let bytes = as_v4(&nc.to_json().unwrap(), &nc.msg_id);
        assert_eq!(NetworkCheck::from_json(&bytes).map(|_| ()), want);
    }
}
