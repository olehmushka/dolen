# Roadmap after M1

Status: draft for Oleh's review, 2026-12-18. Longer version with options and reasons: the "Dolen roadmap after M1" doc in the Claude project.

## Strategy

Dolen gets real data from Oleh's home before any hardware is bought. The home agent runs there on an always-on Linux machine. Family homes have only the router always on, so they join with a Pi hub (H1), decided 2026-12-18. Work runs on two tracks:

- Software track: runs now, one milestone at a time.
- Hardware track: starts when Oleh buys the hardware. Each step may start after any software milestone.

Scope limits, decided 2026-12-18:

- Dolen monitors power and network only. No new sensor types (temperature, humidity).
- Dolen has no payments. It is for Oleh's families: about 5 homes in Ukraine in year one, built to grow.
- Hosting and tools must be free.
- Dolen does not use Telegram or any service tied to Russia.
- Security follows ETSI EN 303 645 and OWASP ASVS level 2. Some security work goes beyond what 5 homes need, by choice.

## Software track

| Milestone | Goal | Main parts |
| --- | --- | --- |
| [M2](milestones/m02.md) | Secure remote foundation | Oracle Always Free (EU), TLS, own CA and device certificates, claim-code pairing, `home_id` and row-level security, ntfy alerts, home agent packages, signed release images with SBOM (ADR 0010) |
| M3 | Homes and users | Own passkeys plus Google login, invites, roles and home groups in OpenFGA, web UI (Go templates + htmx, installable PWA), web push, hash-chained audit log |
| M4 | Insights and data rights | Monthly ISP report, outage history, power-cut schedule plugin (DTEK first), export and delete, alert escalation (signed releases moved to M2) |
| Later | Mobile app | After the web UI is stable |

## Hardware track

| Step | Goal |
| --- | --- |
| H1 | Pi hub with UPS HAT and RTC; the home agent moves onto it. Families join here, with an easy install and QR pairing |
| H2 | ESP32 power node firmware with CT clamp; replaces the simulator |
| H3 | Signed over-the-air updates; the device refuses downgrades |
