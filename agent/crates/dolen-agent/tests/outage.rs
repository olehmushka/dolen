//! Broker outage acceptance test (#16): messages written while the broker is
//! down are delivered after it returns, oldest first, with the same bytes
//! (so the same `msg_id` and `ts`), and nothing is deleted before its PUBACK.
//! The MQTT connection is a fake `Link`; the buffer is the real SQLite one.

use std::cell::RefCell;
use std::future::Future;
use std::time::Duration;

use chrono::Utc;
use dolen_agent::buffer::Buffer;
use dolen_agent::config::BufferConfig;
use dolen_agent::message::{CheckKind, Heartbeat, NetworkCheck, Outgoing};
use dolen_agent::mqtt::{Link, LinkEvent, PublishError, send};
use tokio::sync::mpsc;

/// Fake broker connection. While up, a publish is recorded and answered
/// with `Sent` and (unless `drop_acks` > 0) `Acked`.
struct FakeLink {
    events: mpsc::UnboundedSender<LinkEvent>,
    state: RefCell<State>,
}

#[derive(Default)]
struct State {
    up: bool,
    next_pkid: u16,
    /// Acks to swallow, as if the connection died before the PUBACK.
    drop_acks: usize,
    delivered: Vec<(String, Vec<u8>)>,
}

impl Link for FakeLink {
    fn publish(&self, topic: &str, payload: Vec<u8>) -> Result<(), PublishError> {
        let mut s = self.state.borrow_mut();
        if !s.up {
            return Err(PublishError {
                topic: topic.into(),
                reason: "down".into(),
            });
        }
        s.next_pkid += 1;
        let pkid = s.next_pkid;
        s.delivered.push((topic.into(), payload));
        let _ = self.events.send(LinkEvent::Sent(pkid));
        if s.drop_acks > 0 {
            s.drop_acks -= 1;
        } else {
            let _ = self.events.send(LinkEvent::Acked {
                pkid,
                ok: true,
                reason: "Success".into(),
            });
        }
        Ok(())
    }
}

impl FakeLink {
    fn up(&self) {
        self.state.borrow_mut().up = true;
        self.events.send(LinkEvent::Connected).unwrap();
    }
    fn down(&self) {
        self.state.borrow_mut().up = false;
        self.events.send(LinkEvent::Disconnected).unwrap();
    }
    fn delivered(&self) -> Vec<(String, Vec<u8>)> {
        self.state.borrow().delivered.clone()
    }
}

fn setup() -> (
    tempfile::TempDir,
    Buffer,
    FakeLink,
    mpsc::UnboundedReceiver<LinkEvent>,
) {
    let dir = tempfile::tempdir().unwrap();
    let buffer = Buffer::open(&BufferConfig {
        path: dir.path().join("buffer.db"),
        max_messages: 1000,
        max_age_s: 3600,
    })
    .unwrap();
    let (tx, rx) = mpsc::unbounded_channel();
    let link = FakeLink {
        events: tx,
        state: RefCell::default(),
    };
    (dir, buffer, link, rx)
}

/// Alternating heartbeats and network checks, as the agent produces them.
fn message(i: u64) -> Outgoing {
    if i.is_multiple_of(2) {
        Heartbeat::new("hub-1", Utc::now(), i, Some(0))
            .outgoing()
            .unwrap()
    } else {
        NetworkCheck::new(
            "hub-1",
            Utc::now(),
            CheckKind::Ping,
            "192.0.2.1",
            Err("timeout".into()),
        )
        .outgoing()
        .unwrap()
    }
}

async fn settle() {
    tokio::time::sleep(Duration::from_millis(50)).await;
}

async fn until_empty(buffer: &Buffer) {
    tokio::time::timeout(Duration::from_secs(5), async {
        while !buffer.is_empty().unwrap() {
            tokio::time::sleep(Duration::from_millis(5)).await;
        }
    })
    .await
    .expect("buffer did not drain");
}

/// Runs the sender next to `script` until the script ends.
async fn with_sender(
    link: &FakeLink,
    rx: &mut mpsc::UnboundedReceiver<LinkEvent>,
    buffer: &Buffer,
    script: impl Future<Output = ()>,
) {
    tokio::select! {
        () = send(link, rx, buffer) => panic!("sender stopped"),
        () = script => {}
    }
}

fn msg_id(payload: &[u8]) -> String {
    let v: serde_json::Value = serde_json::from_slice(payload).unwrap();
    v["msg_id"].as_str().unwrap().to_owned()
}

#[tokio::test]
async fn broker_outage_delivers_buffered_messages_afterwards() {
    let (_dir, buffer, link, mut rx) = setup();
    let sent: Vec<Outgoing> = (0..7).map(message).collect();

    with_sender(&link, &mut rx, &buffer, async {
        // Broker up: messages go straight through.
        link.up();
        for m in &sent[..2] {
            buffer.push(m).unwrap();
        }
        until_empty(&buffer).await;
        assert_eq!(link.delivered().len(), 2);

        // Broker down: everything stays on disk, nothing is delivered.
        link.down();
        for m in &sent[2..] {
            buffer.push(m).unwrap();
        }
        settle().await;
        assert_eq!(buffer.len().unwrap(), 5);
        assert_eq!(link.delivered().len(), 2);

        // Broker back: the backlog drains in order.
        link.up();
        until_empty(&buffer).await;
    })
    .await;

    let delivered = link.delivered();
    assert_eq!(delivered.len(), 7);
    for (m, (topic, payload)) in sent.iter().zip(&delivered) {
        assert_eq!(&m.topic, topic);
        // Same bytes, therefore the same msg_id and ts.
        assert_eq!(&m.payload, payload);
        assert_eq!(m.msg_id, msg_id(payload));
    }
}

#[tokio::test]
async fn buffer_survives_agent_restart_during_outage() {
    let (dir, buffer, link, mut rx) = setup();
    let sent: Vec<Outgoing> = (0..3).map(message).collect();
    for m in &sent {
        buffer.push(m).unwrap();
    }
    drop(buffer);

    // New process: reopen the same file, broker comes up.
    let buffer = Buffer::open(&BufferConfig {
        path: dir.path().join("buffer.db"),
        max_messages: 1000,
        max_age_s: 3600,
    })
    .unwrap();
    with_sender(&link, &mut rx, &buffer, async {
        link.up();
        until_empty(&buffer).await;
    })
    .await;
    let ids: Vec<_> = link.delivered().iter().map(|(_, p)| msg_id(p)).collect();
    let want: Vec<_> = sent.iter().map(|m| m.msg_id.clone()).collect();
    assert_eq!(ids, want);
}

#[tokio::test]
async fn lost_puback_resends_same_message_after_reconnect() {
    let (_dir, buffer, link, mut rx) = setup();
    let sent: Vec<Outgoing> = (0..3).map(message).collect();

    with_sender(&link, &mut rx, &buffer, async {
        // The first publish reaches the broker but the PUBACK is lost.
        link.state.borrow_mut().drop_acks = 1;
        for m in &sent {
            buffer.push(m).unwrap();
        }
        link.up();
        settle().await;
        // Not acked, so not deleted, and nothing overtakes it.
        assert_eq!(buffer.len().unwrap(), 3);
        assert_eq!(link.delivered().len(), 1);

        link.down();
        link.up();
        until_empty(&buffer).await;
    })
    .await;

    let ids: Vec<_> = link.delivered().iter().map(|(_, p)| msg_id(p)).collect();
    // First message twice with the same msg_id (backend dedups), then the rest in order.
    let want = [0, 0, 1, 2].map(|i| sent[i].msg_id.clone());
    assert_eq!(ids, want);
    assert_eq!(link.delivered()[0].1, link.delivered()[1].1);
}

#[tokio::test]
async fn refused_message_is_dropped_not_retried_forever() {
    let (_dir, buffer, link, mut rx) = setup();
    with_sender(&link, &mut rx, &buffer, async {
        link.state.borrow_mut().drop_acks = 1;
        buffer.push(&message(0)).unwrap();
        buffer.push(&message(1)).unwrap();
        link.up();
        settle().await;
        // Broker answers the first publish (pkid 1) with an error reason.
        link.events
            .send(LinkEvent::Acked {
                pkid: 1,
                ok: false,
                reason: "NotAuthorized".into(),
            })
            .unwrap();
        until_empty(&buffer).await;
    })
    .await;
    assert_eq!(link.delivered().len(), 2);
}
