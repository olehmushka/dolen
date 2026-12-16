//! On-disk store-and-forward buffer (ADR 0005, #16).
//!
//! Every outgoing message is written here first. The sender publishes the
//! oldest row and deletes it only after the broker's PUBACK, so a message
//! survives broker outages and agent restarts and is replayed oldest first
//! with the same bytes, therefore the same `msg_id` and `ts`.
//!
//! SQLite in WAL mode. The buffer is bounded by a message count and an age;
//! past either, the oldest rows are dropped with a warn log line.

use std::path::Path;
use std::sync::Mutex;

use chrono::{DateTime, Utc};
use rusqlite::{Connection, OptionalExtension, params};
use tokio::sync::Notify;

use crate::config::BufferConfig;
use crate::message::Outgoing;

#[derive(Debug, thiserror::Error)]
pub enum BufferError {
    #[error("buffer io {path}: {source}")]
    Io {
        path: String,
        source: std::io::Error,
    },
    #[error("buffer sqlite: {0}")]
    Sqlite(#[from] rusqlite::Error),
}

/// One buffered message.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Row {
    pub id: i64,
    pub topic: String,
    pub payload: Vec<u8>,
    pub msg_id: String,
}

pub struct Buffer {
    conn: Mutex<Connection>,
    max_messages: u64,
    max_age_ms: i64,
    /// Wakes the sender after a push.
    notify: Notify,
}

const SCHEMA: &str = "
CREATE TABLE IF NOT EXISTS outbox (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    topic      TEXT    NOT NULL,
    payload    BLOB    NOT NULL,
    msg_id     TEXT    NOT NULL,
    created_ms INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS outbox_created ON outbox (created_ms);
";

impl Buffer {
    /// Opens or creates the buffer at `cfg.path` and drops expired rows.
    /// The directory is created with mode 0700 and the file is made 0600.
    pub fn open(cfg: &BufferConfig) -> Result<Self, BufferError> {
        let io = |source| BufferError::Io {
            path: cfg.path.display().to_string(),
            source,
        };
        if let Some(dir) = cfg.path.parent().filter(|d| !d.as_os_str().is_empty()) {
            create_private_dir(dir).map_err(io)?;
        }
        let conn = Connection::open(&cfg.path)?;
        restrict_file(&cfg.path).map_err(io)?;
        let mode: String = conn.query_row("PRAGMA journal_mode=WAL", [], |r| r.get(0))?;
        if !mode.eq_ignore_ascii_case("wal") {
            tracing::warn!(%mode, "buffer: sqlite did not switch to WAL");
        }
        conn.execute_batch("PRAGMA synchronous=NORMAL; PRAGMA busy_timeout=5000;")?;
        conn.execute_batch(SCHEMA)?;
        let buf = Self {
            conn: Mutex::new(conn),
            max_messages: cfg.max_messages,
            max_age_ms: i64::try_from(cfg.max_age_s.saturating_mul(1000)).unwrap_or(i64::MAX),
            notify: Notify::new(),
        };
        buf.prune_expired(Utc::now())?;
        Ok(buf)
    }

    fn conn(&self) -> std::sync::MutexGuard<'_, Connection> {
        // A panic while holding the lock leaves SQLite consistent (each call
        // is one statement or transaction), so a poisoned lock is safe to reuse.
        self.conn.lock().unwrap_or_else(|p| p.into_inner())
    }

    /// Stores `msg`, applies the age and size limits, then wakes the sender.
    /// Returns how many older rows were dropped.
    pub fn push(&self, msg: &Outgoing) -> Result<u64, BufferError> {
        let dropped = {
            let mut conn = self.conn();
            let tx = conn.transaction()?;
            tx.execute(
                "INSERT INTO outbox (topic, payload, msg_id, created_ms) VALUES (?1, ?2, ?3, ?4)",
                params![
                    msg.topic,
                    msg.payload,
                    msg.msg_id,
                    msg.created.timestamp_millis()
                ],
            )?;
            let dropped = expire(&tx, self.max_age_ms, msg.created)? + cap(&tx, self.max_messages)?;
            tx.commit()?;
            dropped
        };
        self.notify.notify_one();
        Ok(dropped)
    }

    /// Drops rows older than the max age, relative to `now`.
    pub fn prune_expired(&self, now: DateTime<Utc>) -> Result<u64, BufferError> {
        let conn = self.conn();
        Ok(expire(&conn, self.max_age_ms, now)?)
    }

    /// The oldest row, which the sender publishes next.
    pub fn peek_oldest(&self) -> Result<Option<Row>, BufferError> {
        let conn = self.conn();
        Ok(conn
            .query_row(
                "SELECT id, topic, payload, msg_id FROM outbox ORDER BY id LIMIT 1",
                [],
                |r| {
                    Ok(Row {
                        id: r.get(0)?,
                        topic: r.get(1)?,
                        payload: r.get(2)?,
                        msg_id: r.get(3)?,
                    })
                },
            )
            .optional()?)
    }

    /// Deletes a row after its PUBACK. Deleting a missing row is not an error.
    pub fn delete(&self, id: i64) -> Result<(), BufferError> {
        self.conn()
            .execute("DELETE FROM outbox WHERE id = ?1", [id])?;
        Ok(())
    }

    /// Messages waiting to be delivered.
    pub fn len(&self) -> Result<u64, BufferError> {
        let n: i64 = self
            .conn()
            .query_row("SELECT COUNT(*) FROM outbox", [], |r| r.get(0))?;
        Ok(u64::try_from(n).unwrap_or(0))
    }

    pub fn is_empty(&self) -> Result<bool, BufferError> {
        Ok(self.len()? == 0)
    }

    /// Resolves after the next [`Buffer::push`] (or at once if one happened
    /// since the last wait).
    pub async fn pushed(&self) {
        self.notify.notified().await;
    }
}

fn expire(conn: &Connection, max_age_ms: i64, now: DateTime<Utc>) -> rusqlite::Result<u64> {
    let cutoff = now.timestamp_millis().saturating_sub(max_age_ms);
    let oldest: Option<String> = conn
        .query_row(
            "SELECT msg_id FROM outbox WHERE created_ms < ?1 ORDER BY id LIMIT 1",
            [cutoff],
            |r| r.get(0),
        )
        .optional()?;
    let Some(oldest) = oldest else { return Ok(0) };
    let n = conn.execute("DELETE FROM outbox WHERE created_ms < ?1", [cutoff])? as u64;
    tracing::warn!(
        dropped = n,
        oldest_msg_id = %oldest,
        max_age_s = max_age_ms / 1000,
        reason = "max_age",
        "buffer dropped expired messages"
    );
    Ok(n)
}

fn cap(conn: &Connection, max_messages: u64) -> rusqlite::Result<u64> {
    let count: i64 = conn.query_row("SELECT COUNT(*) FROM outbox", [], |r| r.get(0))?;
    let max = i64::try_from(max_messages).unwrap_or(i64::MAX);
    let over = count - max;
    if over <= 0 {
        return Ok(0);
    }
    let oldest: String =
        conn.query_row("SELECT msg_id FROM outbox ORDER BY id LIMIT 1", [], |r| {
            r.get(0)
        })?;
    let n = conn.execute(
        "DELETE FROM outbox WHERE id IN (SELECT id FROM outbox ORDER BY id LIMIT ?1)",
        [over],
    )? as u64;
    tracing::warn!(
        dropped = n,
        oldest_msg_id = %oldest,
        max_messages,
        reason = "cap",
        "buffer full, dropped oldest messages"
    );
    Ok(n)
}

#[cfg(unix)]
fn create_private_dir(dir: &Path) -> std::io::Result<()> {
    use std::os::unix::fs::DirBuilderExt;
    std::fs::DirBuilder::new()
        .recursive(true)
        .mode(0o700)
        .create(dir)
}

#[cfg(not(unix))]
fn create_private_dir(dir: &Path) -> std::io::Result<()> {
    std::fs::create_dir_all(dir)
}

#[cfg(unix)]
fn restrict_file(path: &Path) -> std::io::Result<()> {
    use std::os::unix::fs::PermissionsExt;
    std::fs::set_permissions(path, std::fs::Permissions::from_mode(0o600))
}

#[cfg(not(unix))]
fn restrict_file(_: &Path) -> std::io::Result<()> {
    Ok(())
}

#[cfg(test)]
mod tests {
    use std::io::Write;
    use std::sync::{Arc, Mutex as StdMutex};

    use chrono::Duration;

    use super::*;

    fn cfg(dir: &tempfile::TempDir, max_messages: u64) -> BufferConfig {
        BufferConfig {
            path: dir.path().join("sub/buffer.db"),
            max_messages,
            max_age_s: 3600,
        }
    }

    fn msg(i: u32, created: DateTime<Utc>) -> Outgoing {
        Outgoing {
            topic: "dolen/v0/hub-1/heartbeat".into(),
            payload: format!("{{\"n\":{i}}}").into_bytes(),
            msg_id: format!("id-{i}"),
            created,
        }
    }

    fn drain(b: &Buffer) -> Vec<String> {
        let mut out = Vec::new();
        while let Some(r) = b.peek_oldest().unwrap() {
            out.push(r.msg_id);
            b.delete(r.id).unwrap();
        }
        out
    }

    /// Captures formatted log output for the duration of `f`.
    fn logs<R>(f: impl FnOnce() -> R) -> (R, String) {
        #[derive(Clone, Default)]
        struct W(Arc<StdMutex<Vec<u8>>>);
        impl Write for W {
            fn write(&mut self, b: &[u8]) -> std::io::Result<usize> {
                self.0.lock().unwrap().extend_from_slice(b);
                Ok(b.len())
            }
            fn flush(&mut self) -> std::io::Result<()> {
                Ok(())
            }
        }
        let w = W::default();
        let w2 = w.clone();
        let sub = tracing_subscriber::fmt()
            .with_writer(move || w2.clone())
            .with_ansi(false)
            .finish();
        let r = tracing::subscriber::with_default(sub, f);
        let out = String::from_utf8(w.0.lock().unwrap().clone()).unwrap();
        (r, out)
    }

    #[test]
    fn wal_mode_and_private_file() {
        let dir = tempfile::tempdir().unwrap();
        let c = cfg(&dir, 10);
        let b = Buffer::open(&c).unwrap();
        let mode: String = b
            .conn()
            .query_row("PRAGMA journal_mode", [], |r| r.get(0))
            .unwrap();
        assert_eq!(mode, "wal");
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            let m = std::fs::metadata(&c.path).unwrap().permissions().mode();
            assert_eq!(m & 0o777, 0o600);
            let m = std::fs::metadata(c.path.parent().unwrap())
                .unwrap()
                .permissions()
                .mode();
            assert_eq!(m & 0o777, 0o700);
        }
    }

    #[test]
    fn fifo_and_survives_reopen() {
        let dir = tempfile::tempdir().unwrap();
        let now = Utc::now();
        {
            let b = Buffer::open(&cfg(&dir, 10)).unwrap();
            for i in 0..3 {
                b.push(&msg(i, now)).unwrap();
            }
            assert_eq!(b.len().unwrap(), 3);
            let first = b.peek_oldest().unwrap().unwrap();
            assert_eq!(first.msg_id, "id-0");
            assert_eq!(first.payload, b"{\"n\":0}");
            // Peek does not remove.
            assert_eq!(b.len().unwrap(), 3);
        }
        let b = Buffer::open(&cfg(&dir, 10)).unwrap();
        b.push(&msg(3, now)).unwrap();
        assert_eq!(drain(&b), ["id-0", "id-1", "id-2", "id-3"]);
        assert!(b.is_empty().unwrap());
    }

    #[test]
    fn cap_drops_oldest_with_log_line() {
        let dir = tempfile::tempdir().unwrap();
        let b = Buffer::open(&cfg(&dir, 3)).unwrap();
        let now = Utc::now();
        for i in 0..3 {
            assert_eq!(b.push(&msg(i, now)).unwrap(), 0);
        }
        let (dropped, out) = logs(|| b.push(&msg(3, now)).unwrap());
        assert_eq!(dropped, 1);
        assert!(out.contains("WARN"), "{out}");
        assert!(
            out.contains("buffer full, dropped oldest messages"),
            "{out}"
        );
        assert!(out.contains("oldest_msg_id=id-0"), "{out}");
        assert!(out.contains("reason=\"cap\""), "{out}");
        assert_eq!(drain(&b), ["id-1", "id-2", "id-3"]);
    }

    #[test]
    fn max_age_drops_expired_with_log_line() {
        let dir = tempfile::tempdir().unwrap();
        let c = cfg(&dir, 100);
        let b = Buffer::open(&c).unwrap();
        let now = Utc::now();
        b.push(&msg(0, now - Duration::hours(3))).unwrap();
        b.push(&msg(1, now - Duration::minutes(30))).unwrap();
        // The push of id-1 already expired id-0 (3 h old, max age 1 h).
        let (dropped, out) = logs(|| b.push(&msg(2, now)).unwrap());
        assert_eq!(
            dropped, 0,
            "the old row was already expired by the push of id-1"
        );
        assert!(out.is_empty(), "{out}");
        assert_eq!(b.len().unwrap(), 2);

        // Later, the 30 min old one expires too.
        let (n, out) = logs(|| b.prune_expired(now + Duration::minutes(45)).unwrap());
        assert_eq!(n, 1);
        assert!(out.contains("reason=\"max_age\""), "{out}");
        assert!(out.contains("oldest_msg_id=id-1"), "{out}");
        assert_eq!(drain(&b), ["id-2"]);
        drop(b);

        // Open also prunes.
        let b = Buffer::open(&c).unwrap();
        b.conn()
            .execute(
                "INSERT INTO outbox (topic, payload, msg_id, created_ms) VALUES ('t', x'00', 'old', 0)",
                [],
            )
            .unwrap();
        drop(b);
        let b = Buffer::open(&c).unwrap();
        assert!(b.is_empty().unwrap());
    }

    #[tokio::test]
    async fn push_wakes_waiter() {
        let dir = tempfile::tempdir().unwrap();
        let b = Buffer::open(&cfg(&dir, 10)).unwrap();
        b.push(&msg(0, Utc::now())).unwrap();
        // The permit from the push is stored, so this returns at once.
        tokio::time::timeout(std::time::Duration::from_secs(1), b.pushed())
            .await
            .unwrap();
    }
}
