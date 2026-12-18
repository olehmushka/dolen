# Glossary

The controlled vocabulary for new spec text (see "Writing specs" in [process.md](process.md)). Each term has one meaning. Use these words, not synonyms.

Older docs use some words loosely, for example "agent" for two things. Do not rewrite them. Use the terms below in new text.

## Product and system

| Term | Meaning | Do not use for this |
| --- | --- | --- |
| hub | The Raspberry Pi in the home. It runs the home agent. | gateway, box |
| home agent | The Rust program on the hub (`agent/`). It runs network checks and sends messages. | "agent" alone |
| power node | The ESP32 with a CT clamp. It measures mains power and sends messages to the hub. In M1 a script simulates it. | sensor, "node" alone |
| device | A hub or a power node. Use the specific term when only one applies. | |
| backend | The Go server (`backend/`). It stores messages and opens alerts. | server, API (for the whole program) |
| broker | The MQTT broker (Mosquitto). | queue |
| message | One JSON payload on one MQTT topic, as `api/` defines it. | event, packet |
| `msg_id` | The UUIDv7 that the producer gives a message when it creates it. | |
| `ts` | The time when the producer created the message, in UTC. | |
| `received_at` | The time when the backend received the message, in UTC. | |
| reading | A `power_reading` message: the power state at one time. | sample, measurement |
| outage | A period with no mains power, as a `power_outage` message reports it. | power cut (in specs) |
| internet down | The home agent cannot reach any check target for longer than the threshold. | offline |
| hub silent | The backend gets no message from a hub for longer than the threshold. | |
| alert | A record that the backend opens when a rule matches. An alert is open or resolved. | alarm, notification |
| home | The tenant: one house or flat with its devices and data. A person may belong to several homes. | household, location, structure |
| home group | A group of homes under one owner. A home group may contain other home groups. | estate, organization |
| claim code | A one-time, short-lived code that binds a new device to one home. | pairing code |
| device certificate | The X.509 certificate that the Dolen CA signs for one device. The broker identifies the device by it. | device password |
| ntfy | The self-hosted push service that delivers alerts to phones. | |

## Work process

| Term | Meaning | Do not use for this |
| --- | --- | --- |
| Claude thread | One Claude session that works on one issue. | "agent" alone |
| coordinator | The Claude session in the project chat. It routes work and keeps memory. | |
| brief | The issue body, from the task form. It is the specification for one task. | ticket, story |
| ADR | A decision record in `docs/adr/`. | |
| milestone | A set of issues with one goal, in `docs/milestones/mNN.md`. | sprint, phase |

## Requirement words

| Word | Meaning |
| --- | --- |
| must | Required. A brief or PR that does not do it is not done. |
| must not | Forbidden. |
| may | Allowed, not required. |

Do not use "should" in a requirement. Write "must" or "may".

## Add a term

Add a term in the same PR as the spec that first uses it. Give it one meaning in one sentence of 25 words or fewer.
