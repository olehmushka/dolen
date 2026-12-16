//! Publishes a heartbeat every `heartbeat_interval_s`.

use std::time::Duration;

use chrono::Utc;
use tokio::time::{Instant, MissedTickBehavior};

use crate::message::{Heartbeat, heartbeat_topic};
use crate::mqtt::Publisher;

/// Runs forever; the first heartbeat goes out immediately. Publish failures
/// are logged and the loop goes on.
pub async fn run<P: Publisher>(publisher: &P, hub_id: &str, interval: Duration) {
    let started = Instant::now();
    let topic = heartbeat_topic(hub_id);
    let mut ticker = tokio::time::interval(interval);
    ticker.set_missed_tick_behavior(MissedTickBehavior::Delay);
    loop {
        ticker.tick().await;
        let uptime_s = started.elapsed().as_secs();
        let hb = Heartbeat::new(hub_id, Utc::now(), uptime_s, None);
        let payload = match hb.to_json() {
            Ok(p) => p,
            Err(e) => {
                tracing::error!(error = %e, "encode heartbeat");
                continue;
            }
        };
        match publisher.publish(&topic, payload) {
            Ok(()) => tracing::debug!(%topic, msg_id = %hb.msg_id, uptime_s, "heartbeat queued"),
            Err(e) => tracing::warn!(error = %e, "heartbeat dropped"),
        }
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Mutex;

    use super::*;
    use crate::mqtt::PublishError;

    #[derive(Default)]
    struct Recorder {
        sent: Mutex<Vec<(String, Vec<u8>)>>,
        fail: bool,
    }

    impl Publisher for Recorder {
        fn publish(&self, topic: &str, payload: Vec<u8>) -> Result<(), PublishError> {
            self.sent.lock().unwrap().push((topic.to_owned(), payload));
            if self.fail {
                return Err(PublishError {
                    topic: topic.into(),
                    reason: "down".into(),
                });
            }
            Ok(())
        }
    }

    async fn run_for(rec: &Recorder, secs: u64) {
        let _ = tokio::time::timeout(
            Duration::from_secs(secs),
            run(rec, "hub-1", Duration::from_secs(10)),
        )
        .await;
    }

    #[tokio::test(start_paused = true)]
    async fn publishes_on_interval() {
        let rec = Recorder::default();
        run_for(&rec, 25).await; // ticks at 0, 10, 20
        let sent = rec.sent.lock().unwrap();
        assert_eq!(sent.len(), 3);
        let mut uptimes = Vec::new();
        for (topic, payload) in sent.iter() {
            assert_eq!(topic, "dolen/v0/hub-1/heartbeat");
            let hb = Heartbeat::from_json(payload).unwrap();
            assert_eq!(hb.hub_id, "hub-1");
            uptimes.push(hb.uptime_s);
        }
        assert_eq!(uptimes, [0, 10, 20]);
    }

    #[tokio::test(start_paused = true)]
    async fn keeps_going_when_publish_fails() {
        let rec = Recorder {
            fail: true,
            ..Default::default()
        };
        run_for(&rec, 25).await;
        assert_eq!(rec.sent.lock().unwrap().len(), 3);
    }
}
