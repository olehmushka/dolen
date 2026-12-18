# Vision

Dolen is quiet home power and network monitoring: hidden until it matters.

A small hub at home (Raspberry Pi with a UPS HAT, running the Rust agent) watches the network, and cheap ESP32 power nodes with CT clamps watch the mains. When power or internet fails, the hub still has battery to raise the alert. The rest of the time, Dolen stays silent.

## Direction after M1

Decided by Oleh 2026-12-18. Dolen serves several homes: Oleh's families first, about 5 homes in Ukraine. A person may watch more than one home. The software runs before any hardware is bought, on an always-on machine that the home already has. Dolen stays free to run, has no payments, and does not use Telegram. Plan: [roadmap.md](roadmap.md).
