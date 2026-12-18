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
| `home_id` | The UUIDv7 of the home that owns a row. Every table with device data has it. | tenant id |
| row-level security | The Postgres feature that hides rows of other homes from a query. | RLS (in specs) |
| Dolen CA | The certificate authority of Dolen: one root CA and one intermediate CA. | PKI |
| root CA | The top Dolen CA certificate and key. The key stays offline with Oleh. | |
| intermediate CA | The Dolen CA that `step-ca` runs on the remote host. The root CA signs it. It signs device certificates. | issuing CA |
| mTLS | TLS where the client also shows a certificate, and the server checks it. | two-way TLS |
| dev CA | A throwaway Dolen CA for the local stack. `make up` creates it in `deploy/dev-ca/`, which git ignores. Its keys are never used anywhere real. | test CA |
| enrolment | The request in which a new device sends its CSR and gets a claim code. | registration |
| admin command | A backend CLI command that Oleh runs on the remote host, for example `claim` or `revoke`. | |
| notification | One push message that tells a person that an alert opened or resolved. | alert |
| `Notifier` | The backend port that sends a notification. ntfy is its first adapter. | |
| ntfy topic | The ntfy channel of one home. Its name is random and cannot be guessed. | |
| `Authorizer` | The backend port that decides if a user may do an action on a home or a home group (M3). | |
| outbox | A table that records a change in the same transaction, so a worker can send it to another service later. | queue |
| remote host | The Oracle Cloud VM that runs the backend and the broker. | server, cloud |
| playbook | A file in `docs/playbooks/` with numbered steps that Oleh runs by hand. | runbook |
| `step-ca` | The Smallstep CA server on the remote host. It holds the intermediate CA and issues, renews and revokes device certificates. | |
| Caddy | The web server on the remote host that ends public TLS on port 443 for the enrol API and ntfy. | proxy, gateway |
| ntfy.sh relay | The public ntfy.sh service that wakes the ntfy app on an iPhone through Apple push. It never gets the notification text. | |
| CSR | A certificate signing request: the public key that a device sends at enrolment. | |
| CRL | The certificate revocation list that `step-ca` writes and the broker loads. | |
| admin web page | The small backend web page for Oleh, reachable only through an SSH tunnel (row O). | admin panel, dashboard |
| release tag | A git tag `backend-vX.Y.Z` or `agent-vX.Y.Z` that Oleh pushes. It starts the release workflow. | version tag (for the git tag) |
| image digest | The `sha256:` hash that names one exact container image or multi-arch index in a registry. | image hash, image ID |

## Security

| Term | Meaning | Do not use for this |
| --- | --- | --- |
| threat model | The file `docs/security/threat-model.md`: the data flow diagram and the threats with their mitigations. | |
| STRIDE | Six threat types: spoofing, tampering, repudiation, information disclosure, denial of service and elevation of privilege. | |
| data flow diagram | The diagram of elements, the flows between them and the trust boundaries. | architecture diagram |
| trust boundary | A line where data passes between parts that different parties control, for example home and remote host. | perimeter |
| threat | One way an attacker or a failure can harm Dolen, with one STRIDE type and one id. | risk |
| mitigation | What Dolen does to stop or limit a threat. | control, fix |
| accepted threat | A threat that Dolen does not mitigate, with a reason that Oleh approves. | |
| ETSI EN 303 645 | The European standard of baseline security for consumer IoT. The checklist maps its items to provisions of V3.1.3. | ETSI (alone) |
| provision | One numbered requirement of ETSI EN 303 645, for example `5.5-1`. | clause, control |
| vulnerability report | A private report of a security problem through GitHub private vulnerability reporting (`SECURITY.md`). | bug report |
| maintainer | The person who handles vulnerability reports for Dolen. `SECURITY.md` uses this word, not a name. | |
| supported version | A release tag that gets security fixes. Only the latest tag of each component is supported. | |
| attestation | A signed statement about an artifact, bound to its digest. Dolen attests provenance and an SBOM for each release image. | signature (alone) |
| provenance | An attestation that names the repo, workflow, commit and release tag that built an artifact (SLSA v1). | build info |
| SBOM | A software bill of materials: the list of packages in an artifact. Dolen uses SPDX JSON. | dependency list |
| Sigstore | The free public signing service. It gives the release workflow a short-lived certificate and logs each signature in a public transparency log. | |
| safe harbour | The promise in `SECURITY.md` that Dolen does not take legal action against good-faith research. | |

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
