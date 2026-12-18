# ADR 0008: Alert delivery through ntfy

- Status: accepted (by Oleh on 2026-12-18)
- Date: 2026-12-18
- Deciders: Oleh

## Context
In M1 an alert goes only to the backend log and to `GET /alerts`. M2 must deliver an alert to Oleh's phone within 3 minutes of internet down (M2 exit criterion). M3 adds families and their phones.

Oleh decided on 2026-12-18: self-hosted ntfy now and web push in M3. Dolen does not use Telegram or any service tied to Russia. Families mostly have only phones, both Android and iPhone.

Constraints: 0 USD, no personal data in the database (checklist P1, P5), the repo is public.

## Options
1. Telegram bot. Pros: easy, popular in Ukraine. Cons: tied to Russia by origin, and its servers see every message. Rejected by Oleh.
2. Public ntfy.sh. Pros: no server to run. Cons: topics are public by name, and ntfy.sh sees every message. Cost: free with limits.
3. Self-hosted ntfy with access control. Pros: Dolen keeps the message text; Android and iPhone apps exist; a simple HTTP publish API. Cons: one more service; iPhone delivery needs the ntfy.sh relay. Cost: free, Apache-2.0 and GPLv2.
4. Gotify. Pros: small, self-hosted. Cons: no iPhone app. Rejected.
5. Email. Pros: everyone has it. Cons: free SMTP relays have low limits and spam filters; slow for an alert; stores an email address.
6. Signal. Pros: strong privacy. Cons: no official bot API; `signal-cli` is unofficial and needs a phone number.
7. Web push. Pros: no third-party app; standard. Cons: needs the web UI and a service worker (M3); on iPhone it works only from a PWA on the home screen.

## Decision
Option 3 now and option 7 in M3. Self-hosted ntfy keeps the alert text on the remote host, and it works on Android and iPhone today.

Port (row H):
1. The `alerting` `app` layer declares a `Notifier` port: `Notify(ctx, Notification) error`.
2. A notification has the `home_id`, the alert id, the alert kind, the state (open or resolved) and the time.
3. The ntfy adapter implements the port. In M3 a web push adapter implements it too, and a fan-out sends to both.

Delivery:
1. When an alert opens or resolves, the backend writes a notification row in the same transaction.
2. A worker sends each notification row and marks it sent. It retries with backoff for 1 hour, then marks the row failed and logs it.
3. Delivery is at least once. A phone may show one notification twice after a retry.
4. The message text names the alert kind and the time, for example "Internet down since 14:02". It has no address, name or IP.
5. The message has a link to the alert in the web UI from M3. In M2 it has no link.

ntfy server:
1. ntfy runs in the compose stack on the remote host, behind the public TLS endpoint (ADR 0009).
2. `auth-default-access` is `deny-all`. No anonymous client can read or write a topic.
3. Each home has one topic. The topic name is `home-` plus 128 random bits, so a person cannot guess it.
4. The backend has one access token with write access to home topics only. The token is a SOPS secret.
5. Each phone user has a ntfy user with read access to the topics of their homes. In M2 Oleh is the only user.
6. The backend stores the topic name per home. It stores no phone number, email or device token (checklist P5).

iPhone delivery:
1. iOS stops background apps, so ntfy sends iPhone alerts through the ntfy.sh relay and Apple push. The setting is `upstream-base-url`.
2. For each message, ntfy.sh receives only the message id and a SHA-256 hash of the topic URL. It never receives the message text.
3. The ntfy app on the phone then gets the text from Dolen's ntfy over TLS.
4. ntfy.sh and Apple can see when a home gets an alert. This is accepted for M2. Web push in M3 gives a second channel.
5. Android delivery uses the ntfy app with its own connection to Dolen's ntfy. It needs no relay.

## Consequences
- Easier: one HTTP call per alert; the same port takes web push in M3 and escalation in M4.
- Harder: ntfy users and tokens are a second user list until M3. The M3 login ADR decides how Dolen users map to ntfy users.
- Harder: if the remote host is down, no alert arrives. The phone app shows no error for this; a check from outside the remote host is a later item.
- Glossary: adds notification, `Notifier` and ntfy topic.
- Checklist: changes P5. It no longer names Telegram; the notification target is the ntfy topic name, deleted with its home. Row B adds an item: ntfy has `deny-all`, and the backend token can only write.
- Revisit if the ntfy.sh relay changes what it receives. Revisit also if web push covers all phones, or a family needs alerts without an app.
