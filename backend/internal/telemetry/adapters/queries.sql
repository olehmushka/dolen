-- name: InsertHeartbeat :execrows
INSERT INTO heartbeats (msg_id, hub_id, home_id, ts, received_at, agent_version, uptime_s, buffered)
VALUES (@msg_id, @hub_id, @home_id, @ts, @received_at, @agent_version, @uptime_s, @buffered)
ON CONFLICT (msg_id, ts) DO NOTHING;

-- name: InsertNetworkCheck :execrows
INSERT INTO network_checks (msg_id, hub_id, home_id, ts, received_at, check_kind, target, ok, latency_ms, error)
VALUES (@msg_id, @hub_id, @home_id, @ts, @received_at, @check_kind, @target, @ok, @latency_ms, @error)
ON CONFLICT (msg_id, ts) DO NOTHING;

-- name: InsertPowerReading :execrows
INSERT INTO power_readings (msg_id, hub_id, home_id, node_id, ts, received_at, mains_present, power_w, current_a, voltage_v)
VALUES (@msg_id, @hub_id, @home_id, @node_id, @ts, @received_at, @mains_present, @power_w, @current_a, @voltage_v)
ON CONFLICT (msg_id, ts) DO NOTHING;

-- name: InsertPowerOutage :execrows
INSERT INTO power_outages (msg_id, hub_id, home_id, node_id, ts, received_at, state, started_at, ended_at)
VALUES (@msg_id, @hub_id, @home_id, @node_id, @ts, @received_at, @state, @started_at, @ended_at)
ON CONFLICT (msg_id, ts) DO NOTHING;
