//! MQTT 5 delivery from the buffer over `rumqttc` (ADR 0004: both sides speak v5).
//!
//! Producers never publish directly: they write to the [`Buffer`]. The
//! [`send`] loop publishes the oldest buffered row with QoS 1 and deletes it
//! only after the broker's PUBACK, one message in flight, so order is kept.
//! When the connection drops, the in-flight row stays buffered and is sent
//! again after reconnect with the same bytes (same `msg_id` and `ts`); the
//! backend dedups on them (ADR 0005).
//!
//! The session is clean (`clean_start`, the rumqttc default), so rumqttc
//! drops its own unacked queue on reconnect and the buffer is the only
//! replay source.

use std::time::Duration;

use rumqttc::Outgoing;
use rumqttc::v5::mqttbytes::QoS;
use rumqttc::v5::mqttbytes::v5::{Packet, PubAckReason};
use rumqttc::v5::{AsyncClient, Event, EventLoop, MqttOptions};
use tokio::sync::mpsc;
use tokio::task::JoinHandle;

use crate::buffer::{Buffer, Row};
use crate::config::Config;

/// Requests queued between the client and the event loop. The sender keeps
/// one publish in flight, so a few slots are plenty.
const REQUEST_CAPACITY: usize = 8;
const MAX_BACKOFF: Duration = Duration::from_secs(30);
/// Retry delay after a publish could not be queued or the buffer failed.
const RETRY: Duration = Duration::from_secs(1);

#[derive(Debug, thiserror::Error)]
#[error("publish to {topic}: {reason}")]
pub struct PublishError {
    pub topic: String,
    pub reason: String,
}

/// What the connection reports to the sender.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LinkEvent {
    /// CONNACK received; nothing from before is in flight any more.
    Connected,
    /// Connection lost or closed.
    Disconnected,
    /// A PUBLISH went out with this packet id.
    Sent(u16),
    /// PUBACK for this packet id. `ok` is false when the broker refused the
    /// message (reason code in `reason`).
    Acked { pkid: u16, ok: bool, reason: String },
}

/// The outgoing half of a connection: queue one QoS 1 publish, retain off.
pub trait Link {
    fn publish(&self, topic: &str, payload: Vec<u8>) -> Result<(), PublishError>;
}

/// `rumqttc` client; its event loop runs in the task from [`connect`].
pub struct MqttLink {
    client: AsyncClient,
}

impl Link for MqttLink {
    fn publish(&self, topic: &str, payload: Vec<u8>) -> Result<(), PublishError> {
        self.client
            .try_publish(topic, QoS::AtLeastOnce, false, payload)
            .map_err(|e| PublishError {
                topic: topic.to_owned(),
                reason: e.to_string(),
            })
    }
}

impl MqttLink {
    /// Asks the event loop to send DISCONNECT and stop.
    pub fn disconnect(&self) {
        if let Err(e) = self.client.try_disconnect() {
            tracing::warn!(error = %e, "mqtt disconnect request failed");
        }
    }
}

pub fn options(cfg: &Config) -> MqttOptions {
    let mut opts = MqttOptions::new(cfg.client_id(), cfg.mqtt.host.clone(), cfg.mqtt.port);
    opts.set_keep_alive(Duration::from_secs(cfg.mqtt.keep_alive_s));
    // The buffer replays unacked messages; rumqttc must not keep a second copy.
    opts.set_clean_start(true);
    if let Some(user) = &cfg.mqtt.username {
        opts.set_credentials(user.clone(), cfg.mqtt.password.clone().unwrap_or_default());
    }
    opts
}

/// Connects lazily: the returned task drives the connection, reports
/// [`LinkEvent`]s and reconnects with backoff until [`MqttLink::disconnect`].
pub fn connect(cfg: &Config) -> (MqttLink, mpsc::UnboundedReceiver<LinkEvent>, JoinHandle<()>) {
    let (client, eventloop) = AsyncClient::new(options(cfg), REQUEST_CAPACITY);
    let (tx, rx) = mpsc::unbounded_channel();
    let host = format!("{}:{}", cfg.mqtt.host, cfg.mqtt.port);
    let task = tokio::spawn(drive(eventloop, host, tx));
    (MqttLink { client }, rx, task)
}

async fn drive(mut eventloop: EventLoop, host: String, tx: mpsc::UnboundedSender<LinkEvent>) {
    let mut backoff = Duration::from_secs(1);
    let mut connected = false;
    loop {
        // A send error means the sender is gone (shutdown); keep driving so
        // DISCONNECT still goes out.
        let ev = match eventloop.poll().await {
            Ok(Event::Incoming(Packet::ConnAck(ack))) => {
                tracing::info!(broker = %host, code = ?ack.code, "mqtt connected");
                connected = true;
                backoff = Duration::from_secs(1);
                Some(LinkEvent::Connected)
            }
            Ok(Event::Incoming(Packet::PubAck(ack))) => Some(LinkEvent::Acked {
                pkid: ack.pkid,
                ok: matches!(
                    ack.reason,
                    PubAckReason::Success | PubAckReason::NoMatchingSubscribers
                ),
                reason: format!("{:?}", ack.reason),
            }),
            Ok(Event::Outgoing(Outgoing::Publish(pkid))) => Some(LinkEvent::Sent(pkid)),
            Ok(Event::Outgoing(Outgoing::Disconnect)) => {
                tracing::info!(broker = %host, "mqtt disconnected");
                let _ = tx.send(LinkEvent::Disconnected);
                return;
            }
            Ok(_) => None,
            Err(e) => {
                if connected {
                    tracing::warn!(broker = %host, error = %e, "mqtt connection lost");
                } else {
                    tracing::warn!(broker = %host, error = %e, retry_in_s = backoff.as_secs(), "mqtt connect failed");
                }
                let was = std::mem::replace(&mut connected, false);
                if was {
                    let _ = tx.send(LinkEvent::Disconnected);
                }
                tokio::time::sleep(backoff).await;
                backoff = (backoff * 2).min(MAX_BACKOFF);
                None
            }
        };
        if let Some(ev) = ev {
            let _ = tx.send(ev);
        }
    }
}

struct InFlight {
    row: Row,
    pkid: Option<u16>,
}

/// Delivers the buffer over `link`, oldest first, until `events` closes.
/// See the module docs for the guarantees.
pub async fn send<L: Link>(
    link: &L,
    events: &mut mpsc::UnboundedReceiver<LinkEvent>,
    buffer: &Buffer,
) {
    let mut connected = false;
    let mut inflight: Option<InFlight> = None;
    let mut retry = false;
    loop {
        // Publish the next row when connected and idle.
        if connected && inflight.is_none() && !retry {
            match buffer.peek_oldest() {
                Ok(Some(row)) => match link.publish(&row.topic, row.payload.clone()) {
                    Ok(()) => {
                        tracing::debug!(msg_id = %row.msg_id, topic = %row.topic, "publishing");
                        inflight = Some(InFlight { row, pkid: None });
                    }
                    Err(e) => {
                        tracing::debug!(error = %e, "publish not queued, will retry");
                        retry = true;
                    }
                },
                Ok(None) => {}
                Err(e) => {
                    tracing::error!(error = %e, "buffer read failed");
                    retry = true;
                }
            }
        }
        let idle = connected && inflight.is_none() && !retry;
        tokio::select! {
            ev = events.recv() => {
                let Some(ev) = ev else { return };
                handle(ev, &mut connected, &mut inflight, buffer);
            }
            () = buffer.pushed(), if idle => {}
            () = tokio::time::sleep(RETRY), if retry => retry = false,
        }
    }
}

fn handle(ev: LinkEvent, connected: &mut bool, inflight: &mut Option<InFlight>, buffer: &Buffer) {
    match ev {
        LinkEvent::Connected => {
            *connected = true;
            // Whatever was in flight is resent from the buffer.
            *inflight = None;
            match buffer.len() {
                Ok(n) if n > 0 => tracing::info!(buffered = n, "replaying buffer"),
                _ => {}
            }
        }
        LinkEvent::Disconnected => {
            *connected = false;
            *inflight = None;
        }
        LinkEvent::Sent(pkid) => {
            if let Some(f) = inflight.as_mut().filter(|f| f.pkid.is_none()) {
                f.pkid = Some(pkid);
            }
        }
        LinkEvent::Acked { pkid, ok, reason } => {
            let Some(f) = inflight.take_if(|f| f.pkid == Some(pkid)) else {
                return;
            };
            if ok {
                tracing::debug!(msg_id = %f.row.msg_id, "delivered");
            } else {
                // Retrying a refused message would block the queue forever.
                tracing::error!(msg_id = %f.row.msg_id, topic = %f.row.topic, %reason, "broker refused message, dropped");
            }
            if let Err(e) = buffer.delete(f.row.id) {
                // The row stays and is sent again; the backend dedups it.
                tracing::error!(error = %e, msg_id = %f.row.msg_id, "buffer delete failed");
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn options_from_config() {
        let mut cfg = Config::parse(
            "hub_id = \"hub-1\"\n[mqtt]\nhost = \"broker\"\nport = 1884\nkeep_alive_s = 20\n",
        )
        .unwrap();
        let o = options(&cfg);
        assert_eq!(o.client_id(), "dolen-agent-hub-1");
        assert_eq!(o.broker_address(), ("broker".to_string(), 1884));
        assert_eq!(o.keep_alive(), Duration::from_secs(20));
        assert!(o.clean_start());
        assert!(o.credentials().is_none());

        cfg.mqtt.username = Some("u".into());
        cfg.mqtt.password = Some("p".into());
        let login = options(&cfg).credentials().unwrap();
        assert_eq!(login.username, "u");
        assert_eq!(login.password, "p");
    }
}
