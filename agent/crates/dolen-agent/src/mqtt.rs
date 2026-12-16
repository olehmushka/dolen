//! MQTT 5 publishing over `rumqttc` (ADR 0004: both sides speak v5).

use std::time::Duration;

use rumqttc::Outgoing;
use rumqttc::v5::mqttbytes::QoS;
use rumqttc::v5::mqttbytes::v5::Packet;
use rumqttc::v5::{AsyncClient, Event, EventLoop, MqttOptions};
use tokio::task::JoinHandle;

use crate::config::Config;

/// Requests queued between the client and the event loop. Small on purpose:
/// while the broker is down publishes are dropped, not piled up (buffer is #16).
const REQUEST_CAPACITY: usize = 16;
const MAX_BACKOFF: Duration = Duration::from_secs(30);

#[derive(Debug, thiserror::Error)]
#[error("publish to {topic}: {reason}")]
pub struct PublishError {
    pub topic: String,
    pub reason: String,
}

/// Where outgoing messages go. QoS 1, retain off, per the v0 contract.
pub trait Publisher {
    fn publish(&self, topic: &str, payload: Vec<u8>) -> Result<(), PublishError>;
}

/// Publisher backed by a `rumqttc` client whose event loop runs in its own task.
pub struct MqttPublisher {
    client: AsyncClient,
}

impl Publisher for MqttPublisher {
    fn publish(&self, topic: &str, payload: Vec<u8>) -> Result<(), PublishError> {
        self.client
            .try_publish(topic, QoS::AtLeastOnce, false, payload)
            .map_err(|e| PublishError {
                topic: topic.to_owned(),
                reason: e.to_string(),
            })
    }
}

pub fn options(cfg: &Config) -> MqttOptions {
    let mut opts = MqttOptions::new(cfg.client_id(), cfg.mqtt.host.clone(), cfg.mqtt.port);
    opts.set_keep_alive(Duration::from_secs(cfg.mqtt.keep_alive_s));
    if let Some(user) = &cfg.mqtt.username {
        opts.set_credentials(user.clone(), cfg.mqtt.password.clone().unwrap_or_default());
    }
    opts
}

/// Connects lazily: the returned task drives the connection and reconnects
/// with backoff until [`MqttPublisher::disconnect`] is sent.
pub fn connect(cfg: &Config) -> (MqttPublisher, JoinHandle<()>) {
    let (client, eventloop) = AsyncClient::new(options(cfg), REQUEST_CAPACITY);
    let host = format!("{}:{}", cfg.mqtt.host, cfg.mqtt.port);
    let task = tokio::spawn(drive(eventloop, host));
    (MqttPublisher { client }, task)
}

impl MqttPublisher {
    /// Asks the event loop to send DISCONNECT and stop.
    pub fn disconnect(&self) {
        if let Err(e) = self.client.try_disconnect() {
            tracing::warn!(error = %e, "mqtt disconnect request failed");
        }
    }
}

async fn drive(mut eventloop: EventLoop, host: String) {
    let mut backoff = Duration::from_secs(1);
    let mut connected = false;
    loop {
        match eventloop.poll().await {
            Ok(Event::Incoming(Packet::ConnAck(ack))) => {
                tracing::info!(broker = %host, code = ?ack.code, "mqtt connected");
                connected = true;
                backoff = Duration::from_secs(1);
            }
            Ok(Event::Outgoing(Outgoing::Disconnect)) => {
                tracing::info!(broker = %host, "mqtt disconnected");
                return;
            }
            Ok(_) => {}
            Err(e) => {
                if connected {
                    tracing::warn!(broker = %host, error = %e, "mqtt connection lost");
                } else {
                    tracing::warn!(broker = %host, error = %e, retry_in_s = backoff.as_secs(), "mqtt connect failed");
                }
                connected = false;
                tokio::time::sleep(backoff).await;
                backoff = (backoff * 2).min(MAX_BACKOFF);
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
        assert!(o.credentials().is_none());

        cfg.mqtt.username = Some("u".into());
        cfg.mqtt.password = Some("p".into());
        let login = options(&cfg).credentials().unwrap();
        assert_eq!(login.username, "u");
        assert_eq!(login.password, "p");
    }
}
