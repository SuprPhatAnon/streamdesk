# Streamdesk

Standalone Go application. This repo is independent of `../twitchbot`; that Java project's instructions do not apply here.

- Embed frontend assets from `web/`; no frontend build step or remote CDN is needed.
- Use Twitch EventSub webhooks at https://phatstream.phat.wtf/eventsub for the k3s deployment; retain EventSub WebSockets for local development. Authorize all channel features and chat reception as phatanon (29918156); request the user-approved broader channel-management grants for phatanon, and send Helix replies only as PhatBotSlim (phatbotslim), authorized separately with chat and user-approved moderator scopes. Require its known account ID 611325223; do not fall back to PhatAnon for sending. The user confirmed phatbotslim is unbanned and requested switching back from PhatBotSlims. Remove credentials for other bot identities without contacting them. Use local WebSockets for OBS/dashboard updates.
- Chat commands send replies only, except the user-requested !so command, which sends a native Twitch shoutout as PhatBotSlim for moderators/broadcaster. Never implement chat-based setting changes without a new user request.
- Never print or return OAuth codes, access/refresh tokens, client secrets, or OBS stream keys. Streamdesk never needs a stream key.
- Credentials and settings live in ignored `data/`, with owner-only permissions and atomic file replacement.
- Keep the Go listeners bound to loopback, Host/Origin validation, OAuth state checks, and the required mutation header intact. Hosted dashboard/OBS access requires HTTPS authentication and a trusted client IP in 10.0.0.0/8; reject cluster/SNAT addresses. Only the signature-verified EventSub webhook is publicly accessible.
- Keep `X-Clacks-Overhead: GNU Terry Pratchett` on all HTTP responses.
- Test behavioral changes with `go test -race ./...`, `go vet ./...`, and relevant browser verification. Keep README functionality/setup descriptions current.

- Keep `/garden-lab` synchronized with every live chat-garden change (commands, artwork, roles, pairing, timers, and character preferences). Share client rules where practical and update both live-garden and playground browser checks in the same change. The lab must remain isolated from live Twitch, roster, and dashboard mutations.
