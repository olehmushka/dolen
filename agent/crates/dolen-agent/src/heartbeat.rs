//! Writes a heartbeat to the buffer every `heartbeat_interval_s`.

use std::time::Duration;

use chrono::Utc;
use tokio::time::{Instant, MissedTickBehavior};

use crate::buffer::Buffer;
use crate::message::Heartbeat;

/// Runs forever; the first heartbeat is written immediately. `buffered` is
/// the number of messages still waiting for the broker. Failures are logged
/// and the loop goes on.
pub async fn run(buffer: &Buffer, hub_id: &str, interval: Duration) {
    let started = Instant::now();
    let mut ticker = tokio::time::interval(interval);
    ticker.set_missed_tick_behavior(MissedTickBehavior::Delay);
    loop {
        ticker.tick().await;
        let uptime_s = started.elapsed().as_secs();
        let buffered = match buffer.len() {
            Ok(n) => Some(n),
            Err(e) => {
                tracing::warn!(error = %e, "buffer count failed");
                None
            }
        };
        let hb = Heartbeat::new(hub_id, Utc::now(), uptime_s, buffered);
        match hb
            .outgoing()
            .map_err(|e| e.to_string())
            .and_then(|o| buffer.push(&o).map_err(|e| e.to_string()))
        {
            Ok(_) => {
                tracing::debug!(msg_id = %hb.msg_id, uptime_s, ?buffered, "heartbeat buffered")
            }
            Err(e) => tracing::error!(error = %e, "heartbeat lost"),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::config::BufferConfig;

    fn buffer(dir: &tempfile::TempDir) -> Buffer {
        Buffer::open(&BufferConfig {
            path: dir.path().join("b.db"),
            max_messages: 100,
            max_age_s: 3600,
        })
        .unwrap()
    }

    #[tokio::test(start_paused = true)]
    async fn writes_on_interval_with_buffered_count() {
        let dir = tempfile::tempdir().unwrap();
        let buf = buffer(&dir);
        let _ = tokio::time::timeout(
            Duration::from_secs(25),
            run(&buf, "hub-1", Duration::from_secs(10)),
        )
        .await; // ticks at 0, 10, 20
        let mut got = Vec::new();
        while let Some(r) = buf.peek_oldest().unwrap() {
            assert_eq!(r.topic, "dolen/v0/hub-1/heartbeat");
            let hb = Heartbeat::from_json(&r.payload).unwrap();
            assert_eq!(hb.msg_id, r.msg_id);
            got.push((hb.uptime_s, hb.buffered));
            buf.delete(r.id).unwrap();
        }
        assert_eq!(got, [(0, Some(0)), (10, Some(1)), (20, Some(2))]);
    }
}
