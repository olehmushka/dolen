//! Dolen home agent. Usage: `dolen-agent [--config <path>]`.
//! Config path falls back to `$DOLEN_AGENT_CONFIG`, then `/etc/dolen/agent.toml`.

use std::path::PathBuf;
use std::time::Duration;

use anyhow::{Context, bail};
use dolen_agent::config::{CONFIG_ENV, Config, DEFAULT_CONFIG_PATH};
use dolen_agent::{heartbeat, message, mqtt};
use tracing_subscriber::EnvFilter;

#[tokio::main(flavor = "current_thread")]
async fn main() -> anyhow::Result<()> {
    tracing_subscriber::fmt()
        .json()
        .with_env_filter(
            EnvFilter::try_from_env("DOLEN_LOG").unwrap_or_else(|_| EnvFilter::new("info")),
        )
        .init();

    let path = config_path(std::env::args().skip(1))?;
    let cfg = Config::load(&path).with_context(|| format!("load config {}", path.display()))?;
    tracing::info!(
        version = message::AGENT_VERSION,
        hub_id = %cfg.hub_id,
        broker = %format!("{}:{}", cfg.mqtt.host, cfg.mqtt.port),
        heartbeat_interval_s = cfg.heartbeat_interval_s,
        "dolen-agent starting"
    );

    let (publisher, conn) = mqtt::connect(&cfg);
    let interval = Duration::from_secs(cfg.heartbeat_interval_s);
    tokio::select! {
        () = heartbeat::run(&publisher, &cfg.hub_id, interval) => {}
        r = shutdown_signal() => r?,
    }

    tracing::info!("shutting down");
    publisher.disconnect();
    if tokio::time::timeout(Duration::from_secs(3), conn)
        .await
        .is_err()
    {
        tracing::warn!("mqtt did not disconnect in time");
    }
    Ok(())
}

fn config_path(mut args: impl Iterator<Item = String>) -> anyhow::Result<PathBuf> {
    match (args.next().as_deref(), args.next(), args.next()) {
        (None, _, _) => Ok(std::env::var_os(CONFIG_ENV)
            .map(PathBuf::from)
            .unwrap_or_else(|| PathBuf::from(DEFAULT_CONFIG_PATH))),
        (Some("--config"), Some(p), None) => Ok(PathBuf::from(p)),
        _ => bail!("usage: dolen-agent [--config <path>]"),
    }
}

async fn shutdown_signal() -> anyhow::Result<()> {
    let mut term = tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate())
        .context("install SIGTERM handler")?;
    tokio::select! {
        r = tokio::signal::ctrl_c() => r.context("wait for SIGINT")?,
        _ = term.recv() => {}
    }
    Ok(())
}
