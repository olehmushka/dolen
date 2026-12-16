//! Network checks: ICMP ping and DNS lookups against configured public
//! targets, each result written to the buffer as a v0 `network_check`.
//!
//! Ping uses an unprivileged ICMP datagram socket (`SOCK_DGRAM` +
//! `IPPROTO_ICMP`), so it needs no root when `net.ipv4.ping_group_range`
//! covers the agent's group (systemd's default and Docker's default do).
//! Otherwise it falls back to a raw socket, which needs `CAP_NET_RAW`.
//!
//! DNS sends one A query straight to the configured resolver over UDP and
//! does not go through the system resolver, so a cache on the router or the
//! hub cannot answer while the internet is down.

use std::future::Future;
use std::net::{IpAddr, SocketAddr};
use std::sync::Mutex;
use std::sync::atomic::{AtomicBool, AtomicU16, Ordering};
use std::time::Duration;

use chrono::Utc;
use futures_util::future::{join, join_all};
use surge_ping::{Client, ICMP, PingIdentifier, PingSequence, SurgeError};
use tokio::net::UdpSocket;
use tokio::time::{Instant, MissedTickBehavior};

use crate::buffer::Buffer;
use crate::config::ChecksConfig;
use crate::message::{CheckKind, NetworkCheck};

/// Performs single checks; returns the round trip or a short failure reason.
pub trait Prober {
    fn ping(&self, ip: IpAddr, timeout: Duration)
    -> impl Future<Output = Result<Duration, String>>;
    fn dns(
        &self,
        name: &str,
        server: SocketAddr,
        timeout: Duration,
    ) -> impl Future<Output = Result<Duration, String>>;
}

/// Runs every configured check each `interval_s`, forever. The first round
/// starts immediately.
pub async fn run<P: Prober>(prober: &P, buffer: &Buffer, hub_id: &str, cfg: &ChecksConfig) {
    let mut ticker = tokio::time::interval(Duration::from_secs(cfg.interval_s));
    ticker.set_missed_tick_behavior(MissedTickBehavior::Delay);
    loop {
        ticker.tick().await;
        let results = round(prober, hub_id, cfg).await;
        let failed = results.iter().filter(|r| !r.ok).count();
        if !results.is_empty() && failed == results.len() {
            tracing::warn!(checks = failed, "all network checks failed");
        }
        for r in results {
            tracing::debug!(check = ?r.check, target = %r.target, ok = r.ok, latency_ms = ?r.latency_ms, error = ?r.error, "network check");
            match r
                .outgoing()
                .map_err(|e| e.to_string())
                .and_then(|o| buffer.push(&o).map_err(|e| e.to_string()))
            {
                Ok(_) => {}
                Err(e) => tracing::error!(error = %e, target = %r.target, "network check lost"),
            }
        }
    }
}

/// Runs all checks concurrently. Each result is stamped when it completes.
pub async fn round<P: Prober>(prober: &P, hub_id: &str, cfg: &ChecksConfig) -> Vec<NetworkCheck> {
    let timeout = Duration::from_millis(cfg.timeout_ms);
    let pings = cfg.ping.iter().map(|ip| async move {
        let res = prober.ping(*ip, timeout).await;
        NetworkCheck::new(hub_id, Utc::now(), CheckKind::Ping, &ip.to_string(), res)
    });
    let dns = cfg.dns.iter().map(|d| async move {
        let res = match d.server_addr() {
            Ok(server) => prober.dns(&d.name, server, timeout).await,
            Err(e) => Err(e.to_string()),
        };
        NetworkCheck::new(hub_id, Utc::now(), CheckKind::Dns, &d.name, res)
    });
    let (mut a, b) = join(join_all(pings), join_all(dns)).await;
    a.extend(b);
    a
}

/// Real network prober.
#[derive(Default)]
pub struct NetProber {
    v4: Mutex<Option<Client>>,
    v6: Mutex<Option<Client>>,
    seq: AtomicU16,
    warned_icmp: AtomicBool,
}

impl NetProber {
    pub fn new() -> Self {
        Self::default()
    }

    /// One ICMP client per address family, created on first use and again
    /// after a failure (so a fixed permission is picked up without restart).
    fn client(&self, ip: IpAddr) -> Result<Client, String> {
        let (slot, kind) = match ip {
            IpAddr::V4(_) => (&self.v4, ICMP::V4),
            IpAddr::V6(_) => (&self.v6, ICMP::V6),
        };
        let mut slot = slot.lock().unwrap_or_else(|p| p.into_inner());
        if let Some(c) = slot.as_ref() {
            return Ok(c.clone());
        }
        let cfg = surge_ping::Config::builder().kind(kind).build();
        match Client::new(&cfg) {
            Ok(c) => {
                *slot = Some(c.clone());
                Ok(c)
            }
            Err(e) if e.kind() == std::io::ErrorKind::PermissionDenied => {
                if !self.warned_icmp.swap(true, Ordering::Relaxed) {
                    tracing::warn!(error = %e, "icmp not permitted: widen net.ipv4.ping_group_range or grant CAP_NET_RAW (see agent/README.md)");
                }
                Err("icmp not permitted".into())
            }
            Err(e) => Err(format!("icmp socket: {e}")),
        }
    }
}

impl Prober for NetProber {
    async fn ping(&self, ip: IpAddr, timeout: Duration) -> Result<Duration, String> {
        let client = self.client(ip)?;
        let seq = self.seq.fetch_add(1, Ordering::Relaxed);
        // The kernel picks the identifier for datagram sockets; this one
        // matters only for raw sockets.
        let mut pinger = client
            .pinger(ip, PingIdentifier(std::process::id() as u16))
            .await;
        pinger.timeout(timeout);
        match pinger.ping(PingSequence(seq), &[0; 16]).await {
            Ok((_, rtt)) => Ok(rtt),
            Err(SurgeError::Timeout { .. }) => Err("timeout".into()),
            Err(SurgeError::IOError(e)) => Err(io_reason(&e)),
            Err(e) => Err(e.to_string()),
        }
    }

    async fn dns(
        &self,
        name: &str,
        server: SocketAddr,
        timeout: Duration,
    ) -> Result<Duration, String> {
        dns_query(name, server, timeout).await
    }
}

fn io_reason(e: &std::io::Error) -> String {
    use std::io::ErrorKind as K;
    match e.kind() {
        K::ConnectionRefused => "connection refused".into(),
        K::NetworkUnreachable => "network unreachable".into(),
        K::HostUnreachable => "host unreachable".into(),
        K::PermissionDenied => "permission denied".into(),
        _ => e.to_string(),
    }
}

/// Sends one recursive A query for `name` to `server` and waits for a
/// matching answer. Success means NOERROR with at least one answer record.
pub async fn dns_query(
    name: &str,
    server: SocketAddr,
    timeout: Duration,
) -> Result<Duration, String> {
    let id = query_id();
    let query = encode_query(id, name)?;
    let bind: SocketAddr = if server.is_ipv4() {
        "0.0.0.0:0".parse().unwrap_or_else(|_| unreachable!())
    } else {
        "[::]:0".parse().unwrap_or_else(|_| unreachable!())
    };
    let started = Instant::now();
    let exchange = async {
        let sock = UdpSocket::bind(bind).await.map_err(|e| io_reason(&e))?;
        sock.connect(server).await.map_err(|e| io_reason(&e))?;
        sock.send(&query).await.map_err(|e| io_reason(&e))?;
        let mut buf = [0u8; 512];
        loop {
            let n = sock.recv(&mut buf).await.map_err(|e| io_reason(&e))?;
            // Ignore anything that is not the response to this query.
            if let Some(res) = check_response(id, &buf[..n]) {
                return res.map(|()| started.elapsed());
            }
        }
    };
    tokio::time::timeout(timeout, exchange)
        .await
        .unwrap_or_else(|_| Err("timeout".into()))
}

fn query_id() -> u16 {
    // 74 random bits in every v7 UUID; take 16 of them.
    let b = uuid::Uuid::now_v7().into_bytes();
    u16::from_be_bytes([b[14], b[15]])
}

/// Header (12 bytes, RD set) + one question for `name`, type A, class IN.
pub fn encode_query(id: u16, name: &str) -> Result<Vec<u8>, String> {
    let name = name.strip_suffix('.').unwrap_or(name);
    if name.is_empty() || name.len() > 253 {
        return Err("invalid name".into());
    }
    let mut q = Vec::with_capacity(18 + name.len());
    q.extend_from_slice(&id.to_be_bytes());
    q.extend_from_slice(&[0x01, 0x00, 0, 1, 0, 0, 0, 0, 0, 0]);
    for label in name.split('.') {
        if label.is_empty() || label.len() > 63 || !label.bytes().all(|c| c.is_ascii_graphic()) {
            return Err("invalid name".into());
        }
        q.push(label.len() as u8);
        q.extend_from_slice(label.as_bytes());
    }
    q.extend_from_slice(&[0, 0, 1, 0, 1]);
    Ok(q)
}

/// `None` when `resp` is not a response to query `id`; otherwise the outcome
/// from the header alone (rcode and answer count).
pub fn check_response(id: u16, resp: &[u8]) -> Option<Result<(), String>> {
    if resp.len() < 12 || u16::from_be_bytes([resp[0], resp[1]]) != id || resp[2] & 0x80 == 0 {
        return None;
    }
    let rcode = resp[3] & 0x0f;
    let answers = u16::from_be_bytes([resp[6], resp[7]]);
    Some(match rcode {
        0 if answers > 0 => Ok(()),
        0 => Err("no answer".into()),
        2 => Err("servfail".into()),
        3 => Err("nxdomain".into()),
        5 => Err("refused".into()),
        n => Err(format!("rcode {n}")),
    })
}

#[cfg(test)]
mod tests {
    use std::collections::HashMap;

    use super::*;
    use crate::config::{BufferConfig, DnsCheck};

    struct Fake(HashMap<String, Result<Duration, String>>);

    impl Prober for Fake {
        async fn ping(&self, ip: IpAddr, _: Duration) -> Result<Duration, String> {
            self.0[&ip.to_string()].clone()
        }
        async fn dns(&self, name: &str, _: SocketAddr, _: Duration) -> Result<Duration, String> {
            self.0[name].clone()
        }
    }

    fn cfg(ping: &[&str], dns: &[(&str, &str)]) -> ChecksConfig {
        ChecksConfig {
            interval_s: 10,
            timeout_ms: 300,
            ping: ping.iter().map(|p| p.parse().unwrap()).collect(),
            dns: dns
                .iter()
                .map(|(n, s)| DnsCheck {
                    name: (*n).into(),
                    server: (*s).into(),
                })
                .collect(),
        }
    }

    #[tokio::test]
    async fn round_builds_messages() {
        let fake = Fake(HashMap::from([
            ("1.1.1.1".to_string(), Ok(Duration::from_millis(12))),
            ("9.9.9.9".to_string(), Err("timeout".to_string())),
            ("example.com".to_string(), Err("nxdomain".to_string())),
        ]));
        let c = cfg(&["1.1.1.1", "9.9.9.9"], &[("example.com", "1.1.1.1")]);
        let r = round(&fake, "hub-1", &c).await;
        assert_eq!(r.len(), 3);
        for m in &r {
            m.validate().unwrap();
            assert_eq!(m.hub_id, "hub-1");
        }
        assert_eq!(
            (r[0].check, r[0].target.as_str(), r[0].ok),
            (CheckKind::Ping, "1.1.1.1", true)
        );
        assert_eq!(r[0].latency_ms, Some(12.0));
        assert_eq!(
            (r[1].ok, r[1].error.as_deref(), r[1].latency_ms),
            (false, Some("timeout"), None)
        );
        assert_eq!(
            (r[2].check, r[2].target.as_str()),
            (CheckKind::Dns, "example.com")
        );
        assert_eq!(r[2].error.as_deref(), Some("nxdomain"));
    }

    #[tokio::test(start_paused = true)]
    async fn run_writes_each_round_to_buffer() {
        let dir = tempfile::tempdir().unwrap();
        let buf = Buffer::open(&BufferConfig {
            path: dir.path().join("b.db"),
            max_messages: 100,
            max_age_s: 3600,
        })
        .unwrap();
        let fake = Fake(HashMap::from([(
            "1.1.1.1".to_string(),
            Err("timeout".to_string()),
        )]));
        let c = cfg(&["1.1.1.1"], &[]);
        let _ = tokio::time::timeout(Duration::from_secs(15), run(&fake, &buf, "hub-1", &c)).await;
        assert_eq!(buf.len().unwrap(), 2); // rounds at 0 and 10
        let row = buf.peek_oldest().unwrap().unwrap();
        assert_eq!(row.topic, "dolen/v0/hub-1/network/check");
        let m = NetworkCheck::from_json(&row.payload).unwrap();
        assert_eq!(m.msg_id, row.msg_id);
        assert!(!m.ok);
    }

    /// Acceptance: targets come from config, so an unreachable host fails
    /// the checks, offline and fast. Uses the real prober.
    #[tokio::test]
    async fn unreachable_targets_from_config_fail() {
        let c = cfg(&["192.0.2.1"], &[("example.invalid", "127.0.0.1:9")]);
        let started = std::time::Instant::now();
        let r = round(&NetProber::new(), "hub-1", &c).await;
        assert!(started.elapsed() < Duration::from_secs(2));
        assert_eq!(r.len(), 2);
        for m in &r {
            m.validate().unwrap();
            assert!(!m.ok, "{m:?}");
            assert_eq!(m.latency_ms, None);
            assert!(m.error.as_deref().is_some_and(|e| !e.is_empty()), "{m:?}");
        }
        assert_eq!(r[0].target, "192.0.2.1");
        assert_eq!(r[1].target, "example.invalid");
    }

    /// Real ICMP to loopback: succeeds where unprivileged ICMP is allowed,
    /// otherwise reports the permission problem instead of failing silently.
    #[tokio::test]
    async fn ping_loopback() {
        let p = NetProber::new();
        match p
            .ping("127.0.0.1".parse().unwrap(), Duration::from_secs(1))
            .await
        {
            Ok(rtt) => assert!(rtt < Duration::from_secs(1)),
            Err(e) => assert_eq!(e, "icmp not permitted"),
        }
    }

    #[test]
    fn query_encoding() {
        let q = encode_query(0xabcd, "example.com.").unwrap();
        assert_eq!(&q[..12], &[0xab, 0xcd, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0]);
        assert_eq!(&q[12..], b"\x07example\x03com\x00\x00\x01\x00\x01");
        for bad in [
            "",
            "a..b",
            "a b",
            &"a".repeat(64),
            &format!("{}.x", "a.".repeat(130)),
        ] {
            assert!(encode_query(1, bad).is_err(), "{bad:?}");
        }
    }

    fn header(id: u16, qr: bool, rcode: u8, answers: u16) -> Vec<u8> {
        let mut h = id.to_be_bytes().to_vec();
        h.extend_from_slice(&[if qr { 0x81 } else { 0x01 }, 0x80 | rcode, 0, 1]);
        h.extend_from_slice(&answers.to_be_bytes());
        h.extend_from_slice(&[0, 0, 0, 0]);
        h
    }

    #[test]
    fn response_parsing() {
        assert_eq!(check_response(7, &header(7, true, 0, 1)), Some(Ok(())));
        assert_eq!(
            check_response(7, &header(7, true, 0, 0)),
            Some(Err("no answer".into()))
        );
        assert_eq!(
            check_response(7, &header(7, true, 3, 0)),
            Some(Err("nxdomain".into()))
        );
        assert_eq!(
            check_response(7, &header(7, true, 2, 0)),
            Some(Err("servfail".into()))
        );
        assert_eq!(
            check_response(7, &header(7, true, 9, 0)),
            Some(Err("rcode 9".into()))
        );
        assert_eq!(check_response(7, &header(8, true, 0, 1)), None);
        assert_eq!(check_response(7, &header(7, false, 0, 1)), None);
        assert_eq!(check_response(7, &[0; 5]), None);
    }

    /// A local fake resolver: first a stray reply with the wrong id, then
    /// the real answer with the given rcode and answer count.
    async fn fake_resolver(rcode: u8, answers: u16) -> SocketAddr {
        let sock = UdpSocket::bind("127.0.0.1:0").await.unwrap();
        let addr = sock.local_addr().unwrap();
        tokio::spawn(async move {
            let mut buf = [0u8; 512];
            let (n, peer) = sock.recv_from(&mut buf).await.unwrap();
            let id = u16::from_be_bytes([buf[0], buf[1]]);
            sock.send_to(&header(id.wrapping_add(1), true, 0, 1), peer)
                .await
                .unwrap();
            let mut resp = header(id, true, rcode, answers);
            resp.extend_from_slice(&buf[12..n]);
            sock.send_to(&resp, peer).await.unwrap();
        });
        addr
    }

    #[tokio::test]
    async fn dns_against_fake_resolver() {
        let t = Duration::from_secs(2);
        let ok = dns_query("example.com", fake_resolver(0, 1).await, t).await;
        assert!(ok.is_ok(), "{ok:?}");
        let nx = dns_query("example.com", fake_resolver(3, 0).await, t).await;
        assert_eq!(nx, Err("nxdomain".into()));
    }

    #[tokio::test]
    async fn dns_timeout() {
        // Bound but silent resolver.
        let sock = UdpSocket::bind("127.0.0.1:0").await.unwrap();
        let r = dns_query(
            "example.com",
            sock.local_addr().unwrap(),
            Duration::from_millis(100),
        )
        .await;
        assert_eq!(r, Err("timeout".into()));
    }
}
