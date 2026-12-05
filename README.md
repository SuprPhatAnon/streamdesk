# Streamdesk

Source: [SuprPhatAnon/streamdesk](https://github.com/SuprPhatAnon/streamdesk) · Main branch: `main` · [MIT license](LICENSE)

A Twitch control room and transparent OBS overlay for a configurable Twitch streamer and bot (default: **phatanon (29918156)** and **PhatBotSlim (611325223)**), written in Go. No Java, database server, external frontend CDN, or stream key. The phatcluster k3s deployment receives signed EventSub webhooks at `https://phatstream.phat.wtf/eventsub`. WebSockets push updates to OBS and the dashboard. Local development can still use EventSub WebSockets.

## What it does

- Queued alerts for incoming raids, follows, cheers/bits, new subscriptions, gift batches, resubscriptions, and custom channel point redemptions.
- Per-event enable switches, message templates, colors, durations, minimum bits, position, scale, and optional chime/volume.
- Individual reward overrides loaded from existing Twitch rewards, plus creation, editing, availability controls, and automatic game groups for rewards owned by Streamdesk.
- A midroll ad countdown using Twitch's `started_at + duration_seconds`. Survives browser refreshes and application restarts, then hides automatically. It reflects the channel-wide break, not every viewer's personal ad experience.
- Configurable chat replies, per-command cooldowns, and optional moderator/broadcaster restrictions. Replies are sent as PhatBotSlim using Helix and an app access token. **Chat commands cannot change settings.**
- A management page with live preview, recent alerts, subscription health, and test buttons. Tests are visibly labeled and appear on connected OBS overlays too. They do not send Twitch chat messages or start ads.
- Private credential storage with owner-only permissions, separate PhatAnon and PhatBotSlim authorization, OAuth state and account validation, automatic refresh, hourly token validation, signed webhook verification, subscription reconciliation, and duplicate notification suppression.

## Run

Requires Go 1.26 or newer.

```sh
go build -o bin/streamdesk .
./bin/streamdesk
```

- Management: <http://127.0.0.1:8095/>
- OBS browser source: <http://127.0.0.1:8095/overlay>, width **1280**, height **720**.
- On this machine, `Streamdesk Alerts` has already been added to the current OBS scene, above the existing sources. The previous scene is backed up under `~/.config/obs-studio/settings-backups/`. The `scripts/configure_obs.py` helper requires OBS to be closed and an existing browser source to use as its template.

Keep the browser source active when hidden if you want uninterrupted event handling. Optional sound is off by default. Enable OBS browser audio control if you want it in the mixer.

The executable embeds all frontend assets. `-listen` accepts loopback IPs only; `-data` selects the private data directory (default `./data`). Without hosting flags, this is a single-user local application. Host and Origin checks reject DNS rebinding and cross-origin writes; mutations require a custom request header. Hosted mode adds HTTPS-origin validation, private-network restrictions, and password authentication; use the supplied proxy and NetworkPolicy together.

## Launch-time Twitch accounts

Set these environment variables before starting Streamdesk:

| Variable | Default |
| --- | --- |
| `STREAMDESK_STREAMER_NAME` | `phatanon` |
| `STREAMDESK_STREAMER_ID` | `29918156` |
| `STREAMDESK_BOT_NAME` | `phatbotslim` |
| `STREAMDESK_BOT_ID` | `611325223` |

Names are Twitch logins, without `@`; surrounding whitespace is trimmed and case is normalized. Unset or blank names use the defaults. A custom name requires its matching numeric Twitch ID; default names retain their known IDs. Invalid configuration or using the same account for both roles stops startup. Twitch authorization checks both the configured login and ID. These values are read once at launch; restart to change them.

```sh
STREAMDESK_STREAMER_NAME=your_channel STREAMDESK_STREAMER_ID=123456789 \
STREAMDESK_BOT_NAME=your_bot STREAMDESK_BOT_ID=987654321 \
./bin/streamdesk -data data-your-channel
```

Replace the example names and IDs with your accounts. Both the systemd unit (`Environment=`) and k3s manifest (`env`) include explicit default values that you can edit. Dashboard labels and authorization messages follow the configured accounts. Authorize the streamer and bot separately after switching. Startup removes mismatched saved grants atomically without contacting those accounts, preserving application credentials and any matching grant. There is never a fallback to the streamer for sending chat. Use a separate `-data` directory for another channel to keep its rewards, watch time, and other channel-specific state separate.

The account names below describe the default deployment; with overrides, those roles belong to your configured streamer and bot.

## Connect Twitch

1. Register a **confidential** application at <https://dev.twitch.tv/console/apps> (or use an application you own).
2. Add the exact OAuth redirect URL shown under **Twitch connection → Application setup**, `https://phatstream.phat.wtf/auth/callback` on k3s, or `http://localhost:8095/auth/callback` locally.
3. Enter the application client ID and secret in that form. Saved secrets are never returned to the browser. A blank secret preserves the existing one.
4. Select **Connect phatanon** and authorize PhatAnon for channel features. A login with any other account ID is rejected. Then select **Connect PhatBotSlim**, sign into that account, and approve its chat and moderator permissions. Existing PhatAnon grants do not need reconnecting.
5. Check that each event subscription is enabled. If Twitch rejects an event, its HTTP status appears in the dashboard; confirm scopes and channel eligibility, then reconnect.

PhatAnon supplies all channel and chat-reading permissions. Its OAuth grant includes the existing event scopes (`channel:read:redemptions`, `channel:read:subscriptions`, `moderator:read:followers`, `bits:read`, `channel:read:ads`, `user:read:chat`, `user:write:chat`, `channel:bot`, `user:bot`) plus the requested broader management grants:

- Rewards/redemptions, ad scheduling and commercials, broadcast configuration, polls, predictions, raids, and stream scheduling.
- Moderator/VIP roles, clips/videos, extensions, and Guest Star.
- AutoMod/settings, bans/timeouts, blocked terms, chat deletion/settings, Shield Mode, shoutouts, suspicious users, unban requests, and warnings.
- Channel charity, editors, goals, Hype Train, chatters, and broadcast/moderation data.

The exact scope list is in `twitch.go`. These grants prepare authorization for broader management; this permission change does not add new dashboard controls or chat-based setting changes. Stream keys are never requested. Outgoing chat replies require PhatBotSlim authorization for `user:read:chat`, `user:write:chat`, and `user:bot`. PhatBotSlim also requests moderator grants for announcements, AutoMod, bans/timeouts, blocked terms, message deletion, chat modes, Shield Mode, shoutouts, suspicious users, unban requests, warnings, and moderation reads. Broadcaster-only channel-management permissions are not requested from PhatBotSlim. Reconnect it to approve these additional grants. Existing chat authorization continues to send replies while moderator grants are pending. OAuth grants do not assign the Twitch moderator role; the bot must also be a moderator in the channel to use moderator operations. The dashboard status reports the need to reconnect.

PhatBotSlim authorizes through `/auth/twitch?role=bot`. By default, Twitch's validated login must be `phatbotslim` and its account ID must be `611325223` (launch-time overrides use their configured login and ID). The account identity is stored in saved credentials and checked on reconnect, refresh validation, and sending. The user restored phatbotslim after its suspension was lifted. Credentials for the previous PhatBotSlims account are removed atomically on startup without contacting that account; authorize PhatBotSlim again to resume replies. PhatAnon continues to authorize all event subscriptions and channel management. Chat webhook `user_id` remains PhatAnon's ID; outgoing `sender_id` uses the authorized PhatBotSlim ID with an app access token. Replies pause until PhatBotSlim is authorized, with no fallback sender. Bot authorization is validated independently at startup, hourly, and before sending so a missing bot grant does not interrupt channel events. App-token sends retain source-channel-only replies during shared chat.

Channel points, subscriptions, bits, and ads depend on Twitch channel eligibility. Disconnect locally removes both accounts’ saved tokens; revoke the app in Twitch Connections to revoke their grants as well. Credentials are stored as private plaintext in `data/credentials.json`; exclude this directory from sharing and backups intended for others. No token, client secret, or stream key is included in API responses, browser sockets, or application logs.

## Live control center

Open **Live control** (`/live`) from the dashboard. It uses the same private-network HTTPS login and provides:

- Large OBS scene buttons and the current program scene. Clicking a scene changes the program output immediately, including in Studio Mode. Scene state refreshes every three seconds.
- Twitch ad duration selection (30–180 seconds), a **Run ad now** button, a countdown to the next scheduled break, current ad time remaining, and the manual-ad cooldown. Twitch schedule refreshes every 30 seconds; signed ad-start events supply the actual start and duration. Starting ads uses PhatAnon's broadcaster authorization. Offline channels and known cooldowns cannot start ads; Twitch also enforces channel eligibility. Ambiguous request failures apply a conservative cooldown rather than automatically retrying a possibly successful ad.
- Read-only chat (last 200 messages), including bot replies, with message deletions and chat clears reflected in the feed.
- Channel-point redemptions (last 100), including user input, cost, and fulfillment/cancellation status updates. This is a monitoring feed; it does not fulfill or refund rewards.

Enable **Tools → WebSocket Server Settings → Enable WebSocket Server** and password authentication in OBS (v5 protocol). In the live page’s **OBS connection**, enter `ws://10.1.0.252:4455` and its WebSocket password. Streamdesk connects from k3s, so the streaming PC must accept this private-network connection. Only private/loopback destinations are allowed; public destinations are rejected at connection time. WSS is supported with normal certificate verification. OBS passwords remain in owner-only `data/obs.json` and never appear in API responses or browser sockets. Blank passwords preserve the saved password only when the address is unchanged. No OBS stream key is read or requested.

Live ad state and cooldowns persist in `data/live-ads.json`; overlay test ads do not affect them. Chat and redemption feeds are in memory and begin empty after a restart. Counts for Checkin and chat commands retain their separate durable storage. Overlay preview/test controls stay in the main dashboard and do not populate live feeds. Live controls never create chat-based setting commands or start/stop an OBS stream.

## Viewer check-ins

In **Rewards → Reward alerts**, load the Twitch rewards and add an override for the check-in reward. Enable **Count check-ins per viewer** and save. Each new redemption increments that viewer’s lifetime count for this reward and queues a PhatBotSlim chat reply. Customize the reply using `{user}`, `{checkins}`, and `{reward}`; the default is “{user}, check-in #{checkins}! Welcome in!” The lifetime count appears in chat. Each check-in overlay also plays a beet punch-card GIF with two rows of five: check-ins 1–10 punch successive spots, 10 completes the card, and 11 starts over (`(count - 1) % 10 + 1`). The card plays once in the center of the OBS canvas and stays visible until the alert finishes, including when its text notification is hidden. Previews show the first punch without changing counts. The ten GIFs are embedded from `web/checkins/`; no external image service or frontend build is required. Saved viewer counts are also available under **Viewer check-ins** on the reward card.

Counts use Twitch user IDs, so account renames retain their history, and reward IDs, so renaming the reward is safe. Counts begin when this action is enabled; prior redemptions are not backfilled. Counting continues when overlay alerts are disabled, but stops when the check-in action is disabled or its override is removed. Re-enabling the same reward resumes its saved counts. Test previews never increment counts or send chat replies. Canceled redemption notifications are ignored; later refunds do not subtract earlier check-ins. Twitch’s reward limits still control how often viewers may redeem.

Counts and redemption receipts are saved together in owner-only `data/checkins.json` using atomic replacement. Keep this file with private data backups. Persistent receipts prevent duplicate counts across delivery retries and restarts, even when Twitch message IDs differ. Storage failures return a retryable webhook error without counting or announcing success. Receipts are retained for the lifetime of the counters. Chat announcements use the existing paced queue; counts remain saved if chat is unavailable or the queue is full, and announcements are not replayed after restart.

## Dashboard navigation

The dashboard is organized into **Overview**, **Alerts**, **Media**, **Chat**, **Rewards**, and **Connection**. **Open live control** opens the separate streaming control page.

- **Overview**: overlay preview, test alerts, preview text, OBS URL, and recent activity.
- **Alerts**: default alerts, subscription tiers, bits overrides, layout and sound, and emote effects.
- **Media**: upload, preview, search, filter, and delete media; see which alerts use each file.
- **Chat**: commands and first-chat greetings.
- **Rewards**: local reward alerts/check-ins and a separate tab for managing rewards on Twitch.
- **Connection**: channel/bot authorization, application setup, and subscription status.

Tabs retain edits without saving and support keyboard arrows, Home/End, direct links, and browser back/forward. The save bar shows pending changes and saves dashboard settings across all tabs. An invalid field opens its tab before showing validation. Failed saves keep your edits, and edits made during a save remain pending. Twitch reward/group actions and application credentials have their own save controls; reward actions apply directly to Twitch. **Preview & test** returns to Overview without discarding edits. Previews use saved settings and can also appear in OBS.

## Templates and chat

Alert placeholders: `{user}`, `{bits}`, `{tier}`, `{count}`, `{months}`, `{reward}`. User content is rendered as text, never HTML. A matching reward ID overrides the default redeem rule, including its enabled setting.

The built-in `!commands` reply lists itself and all enabled configured commands alphabetically. Moderator-only commands are labeled `(mods)`; disabled commands are omitted. The list updates automatically when settings change and uses a 15-second global cooldown. Long lists are split into messages of at most 400 characters through the existing paced bot queue. Listing commands does not run them or increment their counters. `!commands` is reserved and cannot be overridden by a custom command.

Chat commands match the first word, case-insensitively. `!hello` is included as an example. As an easter egg, every command also accepts `upsidedowni` in place of `!` (for example, `upsidedownihello` or `upsidedowniso @username`). Commands remain defined and listed with `!`; both prefixes share permissions, cooldowns, and counters. Replies support `{user}` and `{channel}`. The cooldown is global per command (5–3600 seconds); outgoing replies are queued and paced at one every two seconds. Moderators and the broadcaster can use restricted commands; other users cannot. Commands from another channel's shared chat are ignored. The app ignores messages from the authorized bot account to prevent command loops while allowing manual PhatAnon commands. No IRC connection is used.

Settings apply when saved. Disabled alerts are dropped, not queued for later. The overlay caps its queue at 30 alerts and drops queued alerts older than two minutes. History is limited to 50 in-memory alerts. Reloading the overlay restores settings and the active ad timer, but does not replay historical alerts. Webhook signatures use HMAC-SHA256 with constant-time comparison. Requests older than ten minutes or more than one minute in the future are rejected. Duplicate EventSub IDs are suppressed for 15 minutes in memory. An omitted, empty, or null optional channel-points `reward_id` is treated as the same unfiltered subscription during verification and reconciliation, preventing duplicate-subscription 409 errors. Nonempty reward filters remain distinct. Webhook subscriptions are reconciled every minute, retaining enabled subscriptions and fresh pending verifications. Failed subscriptions and verifications pending longer than two minutes are replaced only for this callback and channel. Upgrades remove only this callback’s former phatbotslim chat-reading subscription and replace it with a PhatAnon subscription. Keep `webhook-secret.json` with your private data backups; losing it requires recreating this callback’s subscriptions. Events missed while the application is offline cannot be recovered; a missed ad-start event cannot reconstruct the exact active-ad countdown from the upcoming schedule alone.

## Command counters

Configured chat commands can also play OBS alerts. Under a command, turn on **Enable command alert**, then use **Video & sound** to select video/audio uploaded in **Media**, including weighted alternatives, volume, position, size, and playback timing. The command's normal chat reply still sends. Alerts share command permissions, cooldowns, and counters, including the `upsidedowni` prefix. Disabled commands, rejected uses, and full reply queues do not trigger media. The master alert switch suppresses command overlays without suppressing chat replies. **Preview saved alert** plays the saved overlay configuration without sending chat, changing cooldowns, or counting a use.

Every alert rule has **Show notification**, including command alerts, reward overrides, bits overrides, and subscription tiers. Turn it off to hide the on-screen text card while video, audio, and speech continue playing normally. Existing alerts keep their text cards; newly enabled command alerts start with the card hidden. This toggle does not disable alerts or remove dashboard history.

Each chat command has an optional **Track lifetime and stream counts** toggle. Include `{lifetime}` and `{stream}` in its reply to show the updated counts, for example `Deaths: {stream} this stream, {lifetime} lifetime.` Counts are per command across all viewers, keyed by the lowercase command name. Removing a command or disabling counters preserves its history; reusing the same name resumes it. Renaming a command uses a separate counter.

Only enabled commands that pass access restrictions and cooldowns and have space in the reply queue increment. Previews, duplicate chat message IDs, other channels’ shared chat, and the bot's own messages never count. Counts measure accepted command uses, not confirmed Twitch message delivery. A later sending failure does not roll them back. Offline uses increment lifetime only and render `{stream}` as zero.

Streamdesk checks Twitch's current broadcast ID at startup, every 30 seconds, and before accepting each counted command. The same broadcast retains its stream count across restarts and reconnects; a new broadcast ID resets all stream counts while retaining lifetime totals. If Twitch's stream status cannot be verified, counted commands wait for successful webhook retry rather than using a potentially stale stream count. No new Twitch scopes or stream keys are needed. Ordinary commands remain independent of stream lookup.

Counters, the last broadcast ID, and processed message receipts are stored atomically in owner-only `data/command-counters.json`. Include this file in private backups. Receipts persist to prevent duplicate increments after restart. Counts begin when enabled; past chat messages are not backfilled. The dashboard shows both counts and current stream status, updating over its existing WebSocket.

## First-chat greetings

In **Chat → First-chat greetings**, choose **+ Add user** and enter a Twitch username (case-insensitive, without `@`; display names are not used for matching). **Enable greeting** controls that user's entry. Independently turn on **Send chat message** and/or **Enable First-chat alert**. Both messages support `{user}` and `{channel}`. Alerts have the same video/audio selections, weighted alternatives, playback timing, speech, and **Show notification** controls as other alerts. The master alert switch suppresses the overlay only; it does not suppress an enabled chat greeting. Save all changes before previewing. **Preview saved alert** never sends chat or consumes the user's greeting.

A greeting fires on the first eligible chat after its entry is enabled during a verified live broadcast. Offline messages, other channels' shared chat, and PhatBotSlim's own messages are ignored. A first message can still run a normal command. Streamdesk verifies the current Twitch broadcast for matching users and stores greeted Twitch user IDs by broadcast, along with delivery receipts, in private, atomically replaced `data/first-chats.json`. Restarts, reconnects, and editing/removing/re-adding a greeted user's entry do not repeat that broadcast's greeting. A new broadcast allows another greeting. Prior chat before configuration or while Streamdesk was offline cannot be backfilled.

Persistence or stream-verification failures emit neither part and permit retry. A full bot queue also leaves the greeting eligible for retry. Once accepted, the greeting is recorded before effects are emitted: subsequent delivery or playback failures, or a crash after saving, do not replay it. Entries with both effects off still record the first eligible live chat, so enabling an effect later in that same broadcast does not greet again. Include `first-chats.json` in private state backups.

## Death statistics

The built-in `!deathstats` command reports average deaths per tracked stream (two decimal places), year-to-date deaths, and month-to-date deaths. It reads accepted uses of the enabled, counted `!dead` command and also accepts `upsidedownideathstats`. Anyone can use it, with a five-second global cooldown. It appears in `!commands`, cannot be overridden, and never changes counts or settings.

At the first successful stream-status check with `!dead` counting enabled after this upgrade, its lifetime and stream counts reset once, as requested. Old counts had no dates or stream history. Other command counters and duplicate-message receipts remain intact. The reset, tracking start date, daily totals, and stream totals persist atomically together in `data/command-counters.json`; restarts do not reset them again.

MTD and YTD use calendar boundaries in `America/New_York`, including daylight saving time, and the date when a command use is accepted. They include accepted offline uses, matching the lifetime counter. The average uses live deaths across all distinct broadcasts observed while `!dead` counting is enabled, including zero-death broadcasts and the current broadcast. Offline uses do not contribute to that average. A broadcast first observed midstream is tracked from that point; streams missed entirely while Streamdesk is down cannot be counted. With no observed streams the average is `n/a`. Every reply includes the tracking start date so partial months/years are clear. Disabling the command or counters pauses collection; previously saved statistics remain available.

## phatcluster / k3s

Deployment files: `Dockerfile`, `deploy/k3s/streamdesk.yaml`, and `deploy/k3s/traefik-client-ip.yaml`. The target context is `phat-cluster`, node `phat-server` (`10.80.0.85`), namespace `streamdesk`. The deployment uses one replica with Recreate updates, a local-path PVC, non-root containers, read-only container filesystems, Traefik TLS, and the existing `letsencrypt-prod` issuer. The application binds to `127.0.0.1:8095` and the dedicated webhook listener to `127.0.0.1:8097`; only the proxy is exposed as a Service.

- Dashboard: `https://phatstream.phat.wtf/`
- OBS overlay: sign into the dashboard and click **Copy URL** below the preview. Paste the complete private URL into an OBS Browser Source (1280 × 720). OBS uses a separate browser session, so the plain `/overlay` address cannot inherit your dashboard login.
- Public Twitch webhook: `https://phatstream.phat.wtf/eventsub`
- Dashboard: HTTP Basic authentication over HTTPS, username `bryan`, restricted to `10.0.0.0/8`. The server stores a salted PBKDF2-SHA256 password hash (600,000 iterations).
- Public DNS points to the existing HTTPS ingress; private DNS must resolve the hostname to `10.80.0.85`. HTTP port 80 must reach Traefik for certificate validation.

The proxy accepts traffic only from Traefik via NetworkPolicy and replaces the application's client-IP header with Traefik's `X-Real-IP`. Never enable insecure forwarded-header trust on Traefik. Cluster pod/service ranges (`10.42.0.0/16`, `10.43.0.0/16`) and the node's own address are denied for management, even though they fall inside `10/8`. The approved `traefik-client-ip.yaml` HelmChartConfig sets the shared Traefik Service to `externalTrafficPolicy: Local`, preserving client IPs. This also affects other ingress services; keep a Traefik endpoint on each ingress node if the cluster gains nodes. If ingress SNAT hides the original address, management fails closed with 403. Fix client-IP preservation/private routing before opening access; do not broaden the allowlist. The webhook has independent Host, path, body-size, timestamp, signature, and channel checks and cannot access management routes. Proxy access/error logging is disabled to avoid recording OAuth callback codes.

Build and publish through the existing private registry (use a new immutable tag for each release):

```sh
# Keep this tunnel running in another terminal:
kubectl --context phat-cluster -n container-registry port-forward service/registry-service 30500:5000 --address 127.0.0.1

docker build -t localhost:30500/streamdesk:YOUR_TAG .
docker push localhost:30500/streamdesk:YOUR_TAG
# Update the image in deploy/k3s/streamdesk.yaml to the published digest.
kubectl --context phat-cluster apply -f deploy/k3s/traefik-client-ip.yaml
kubectl --context phat-cluster apply -f deploy/k3s/streamdesk.yaml
kubectl --context phat-cluster -n streamdesk rollout status deployment/streamdesk
```

Set the initial dashboard password, or rotate it, without displaying it:

```sh
python3 scripts/configure_dashboard_password.py --cluster
kubectl --context phat-cluster -n streamdesk rollout restart deployment/streamdesk
kubectl --context phat-cluster -n streamdesk rollout status deployment/streamdesk
```

The helper creates a new random login in ignored, owner-only `data/dashboard-login.json` on your local machine and sends it through kubectl stdin. Open that file privately to use the login in your browser/password manager. It does not retrieve an existing password. Server-side state and Twitch grants remain in `/state/data` on the PVC. No Twitch credentials are copied from other applications. Sign into the dashboard, save your Twitch app configuration, and authorize PhatAnon to activate events, and PhatBotSlim to activate chat replies. A fresh deployment intentionally receives no Twitch events until authorization is complete.

For a manual password, run `/streamdesk -data=/state/data -set-admin-password` through `kubectl exec -i` and supply it through stdin, never as a command argument. Passwords must be 16–1024 characters. Restart the deployment after changing it. Keep private data backed up; the local-path PVC is tied to the single cluster node.

For hosted browser verification without touching a live stream:

```sh
npm install --prefix /tmp/streamdesk-browser playwright
STREAMDESK_BROWSER_TEST=1 NODE_PATH=/tmp/streamdesk-browser/node_modules go test -race ./...
```

This starts an isolated HTTPS test server with a test-only password and verifies dashboard/overlay authentication, secure WebSockets, settings, alerts, ad restoration, and responsive layout. For a read-only check of the running deployment using your private local login, run `NODE_PATH=/tmp/streamdesk-browser/node_modules node scripts/deployment-check.cjs`. That check does not change settings or emit test alerts. Restart the deployment after editing its proxy ConfigMap, since the configuration is mounted with `subPath`.

## User service (Linux)

An example service is in `deploy/streamdesk.service`. Adjust its paths if needed, then:

```sh
mkdir -p ~/.config/systemd/user
cp deploy/streamdesk.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now streamdesk.service
```

It starts with your user session. Rebuild and run `systemctl --user restart streamdesk` after updates. `systemctl --user stop streamdesk` stops it. Service state is in the repository's ignored `data/` directory.

## Tests

```sh
go test -race ./...
go vet ./...
node --check web/admin.js
node --check web/overlay.js
```

Tests cover event mapping, duplicate suppression, filters, reward overrides, persisted settings/ad timers, chat permissions/cooldowns, token refresh with 401 retry, disabled bot credential cleanup, separate bot sending, least-privilege bot scopes, account pinning, and validation, subscription conditions, OAuth state rejection, WebSocket broadcasts, cross-origin protections, and credential redaction.

Browser smoke test (requires Node and Chrome):

```sh
npm install --prefix /tmp/streamdesk-browser playwright
./bin/streamdesk -listen 127.0.0.1:8096 -data /tmp/streamdesk-test-data
# In another terminal:
NODE_PATH=/tmp/streamdesk-browser/node_modules node scripts/browser-smoke.cjs
```

The browser test edits the test server's settings and sends labeled previews. Never aim it at a live stream.

## Protocol references

- [Twitch EventSub webhook verification](https://dev.twitch.tv/docs/eventsub/handling-webhook-events/)
- [Twitch chat and bot authorization](https://dev.twitch.tv/docs/chat/authenticating/)
- [Twitch EventSub WebSockets](https://dev.twitch.tv/docs/eventsub/handling-websocket-events/)
- [Event types, scopes and conditions](https://dev.twitch.tv/docs/eventsub/eventsub-subscription-types/)
- [OAuth authorization code flow](https://dev.twitch.tv/docs/authentication/getting-tokens-oauth/)
- [Token validation requirements](https://dev.twitch.tv/docs/authentication/validate-tokens/)
- [Helix API / Send Chat Message](https://dev.twitch.tv/docs/api/reference/#send-chat-message)

The hosted OBS link contains a private overlay-only credential. Keep the complete link private. It exchanges the URL credential for a Secure, HttpOnly cookie and removes the credential from the displayed page URL. OBS retains the complete source URL for reconnects. Overlay access remains restricted to the private network; its separate WebSocket exposes only visual settings, alerts, and the overlay ad timer. It cannot read dashboard state or invoke controls. The credential persists in owner-only `data/overlay-secret.json`; to revoke existing links, remove that file and restart Streamdesk, then copy the new URL into OBS.

On wide screens (1100px and wider), the live control center fills the viewport: scenes and ads share the left column, with chat and point redemptions alongside them. Feeds scroll independently so controls stay visible. Expanded OBS connection settings and unusually long scene lists scroll within the controls column. Narrow screens retain the stacked layout.

The live chat renders BetterTTV and 7TV global and PhatAnon's enabled channel emotes, including animated images and zero-width modifiers. Public provider metadata is cached in memory and refreshed every 15 minutes; failed refreshes retain each source's last successful set. Channel aliases override globals; 7TV wins collisions within a scope. Emote codes match case-sensitive whitespace-delimited tokens. Unknown codes and failed images stay readable as text. The live page and OBS overlay allow images from the two providers' CDNs; no browser extension or extra Twitch permission is needed.

Provider references: [BTTV API](https://betterttv.com/developers) and [7TV API implementation](https://github.com/SevenTV/SevenTV/tree/main/apps/api/src/http/v3).

Automatic chat mode uses Twitch stream-online/offline events: normal chat is restored immediately on stream start, and emote-only is enabled one minute after an offline event. A restart within that minute cancels the pending change. Only `emote_mode` changes; follower/subscriber/slow-mode settings are preserved. Updates use PhatAnon's existing `moderator:manage:chat_settings` permission, not the chat bot's token. The live chat panel shows the countdown, applied state, or retry error.

The deadline persists in private `data/chat-mode.json`. Stream status polling recovers missed events and startup state, and the app verifies the stream is still offline before enabling emote-only. On first installation while already offline, the one-minute countdown begins when that state is verified. Twitch/API outages delay changes and are retried; stream-start changes happen when the event arrives, subject to Twitch API availability. See [Update Chat Settings](https://dev.twitch.tv/docs/api/reference/#update-chat-settings) and [stream events](https://dev.twitch.tv/docs/eventsub/eventsub-subscription-types/#streamonline).

## Reward management and game groups

Open **Rewards → Manage rewards** on the dashboard and select **Refresh rewards**. Streamdesk identifies ownership using Twitch's `only_manageable_rewards` query. Managed rewards can be created (disabled initially), edited, enabled/disabled, and paused/resumed. Details include title, points, prompt, background color, required input, fulfillment behavior, per-stream/per-viewer limits, and cooldown. Local alert toggles remain separate from Twitch availability.

**Create managed copy** recreates a Twitch-created reward with a new ID and a unique “(Streamdesk)” title. Copies begin disabled and preserve API-configurable details, local alert/check-in actions, and shared lifetime check-in totals. Pending redemption history, Twitch's per-stream usage/cooldown state, and custom images are not transferred. Copies start unpaused; pause manually if needed before activation. Custom images must be set through Twitch. Disable the original in the Twitch dashboard before enabling its replacement; both manual controls and automatic groups enforce this check. Renaming the original in Twitch frees its exact title if you want to rename the managed copy to match.

Copy plans and recovery links persist atomically in private `data/reward-copies.json`; retrying the same copy recovers a prior creation instead of duplicating it. Check-in receipts retain the actual reward ID, while linked copies share the original lifetime counter. Original rewards are never deleted or changed by the copy operation.

**Automatic game groups** bind managed rewards to a Twitch game/category. Search the category, select rewards, and save. Matching automatic groups are enabled and other automatic groups are disabled **even while offline**. Ungrouped rewards stay manual. Shared members are enabled if any of their automatic groups matches. Pause/resume is always manual. Turning off automation or removing a group leaves current availability unchanged and returns rewards to manual control unless another automatic group still includes them.

Groups persist in private `data/reward-groups.json`. Signed `channel.update` v2 events trigger category changes, with a 30-second polling fallback and restart reconciliation. Failed category/ownership lookups leave availability unchanged; individual update failures are shown and retried. An enabled original blocks activation of a copied reward until it is disabled in Twitch. A missing or no-longer-manageable grouped reward is reported without changing unowned rewards.

Tests use mock Twitch for reward mutations. `scripts/rewards-browser.cjs` verifies creation/copy controls, pause/resume, group selection, and mobile layout through `STREAMDESK_BROWSER_TEST=1 go test -race ./...`.

## Predictions

The live control page includes **Predictions** alongside chat and redemptions. Expand **Start a prediction**, enter a question (45 characters maximum), 2–10 outcomes (one per line, 25 characters each), and a 30–1800 second entry window. Controls can lock entries, resolve to a selected winner, or cancel and refund points. Resolving and canceling require confirmation in the page. The controls use PhatAnon's existing `channel:manage:predictions` grant. No prediction is created automatically.

The OBS overlay shows a compact bottom-center segmented bar with each outcome's **percentage of channel points**, plus the question and entry countdown/status. Empty pools show 0% and “Waiting for points”; rounded percentages total 100% once points are committed. Locked predictions remain visible until resolved or canceled. Results/refunds appear for 15 seconds, then hide. Reloading the overlay restores current prediction state without replaying old results.

Prediction begin/progress/lock/end EventSub notifications trigger a short-batched authoritative Helix refresh, with a 15-second fallback poll. Predictions created directly in Twitch are included. The app reloads the current prediction from Twitch after restart; failed API reads preserve the prior display and show an error in live controls. Creates, payouts, and refunds are never automatically retried. Unknown mutation outcomes are reconciled with a read before the UI allows a new action; Twitch and server-side state guards prevent duplicate active predictions or changes to ended predictions.

Only aggregate outcome titles, point/user totals, and prediction status/timestamps are sent to the overlay; individual predictors and their contributions are discarded. The overlay credential cannot invoke prediction controls. Browser tests run the lifecycle against mock Twitch and verify a 75/25 bar, reconnect recovery, and access restrictions without creating real channel predictions. Provider contract: [Twitch prediction API](https://dev.twitch.tv/docs/api/reference/#create-prediction).

## Incoming raids

Incoming raids to PhatAnon trigger an overlay alert with the raider’s name and viewer count, appear in dashboard alert history, and show a notice on Live Controls. Configure the raid message (`{user}` and `{count}`), color, duration, or enabled state with the other dashboard alerts; the Raid preview uses sample data. Existing saved settings receive an enabled raid rule automatically. Twitch retries are deduplicated. Outgoing raids and raids to other channels do not trigger this alert, and no chat messages or outgoing raids are sent.

Both hosted webhooks and local EventSub WebSockets subscribe to `channel.raid` with `to_broadcaster_user_id`. See [Twitch’s raid event documentation](https://dev.twitch.tv/docs/eventsub/eventsub-subscription-types/#channelraid).

## Alert videos, sounds, and bits amounts

Alert detail text appears only when the viewer supplies a message (such as a cheer, resubscription, or reward input); empty details stay hidden and previews do not add sample text.

Every notification alert (follows, cheers, subscriptions, gifts, resubs, incoming raids, and point redemptions) has **Video & sound** settings. Upload MP4/WebM videos or MP3/WAV/OGG sounds in the dedicated **Media** section, then choose those files in an alert’s **Video & sound** settings. Upload controls are available only in **Media**. Each specific reward override can use its own media. Use **Add video alternative** or **Add sound alternative** to select multiple files (up to 50 per type). Under **Media selection**, choose **Separate pools — one video and one sound** (the default) or **Combined pool — one video or sound**. A combined pool randomly picks exactly one file from all configured videos and sounds. Separate pools pick one of each independently. Switching modes preserves your files and weights. This option is available on every alert, including first-chat greetings, commands, rewards, and Bits/subscription overrides. Optional integer weights range from 1–1000; blank means 1, so weight 3 is three times as likely as weight 1. In combined mode, weights apply across all video and sound choices, rather than choosing a media type first. Fill or remove empty rows before saving. The choice is made once on the server so all overlays receive the same selection. Existing single-file assignments still work. Select both to play a video and a separate sound together, optionally mute the video’s audio, adjust media volume, and **Save all changes**. Videos appear at their configured position on the transparent OBS overlay alongside the usual alert. No chat commands change media settings.

**Bits amount overrides** support exact amounts and minimum thresholds. An enabled exact match wins; otherwise the largest enabled matching minimum wins. If none matches, the normal bits alert applies. Duplicate amount/match pairs are rejected. The main Bits & cheers toggle disables all bits alerts; its minimum applies to the default alert only. **Preview saved alert** on an override previews its configured amount. Previews are sent to OBS as well as the dashboard, and always use saved settings.

Media plays once with each queued alert. In each reward’s **Video & sound** settings, choose **Video position** (four corners or center), **Video size (%)** (10–50% of canvas width and height, preserving proportions), and **Playback timing**. Videos default to a compact 30% box at bottom right. Redeems default to **Match video / sound length**, which finishes when both selected tracks end, even when shorter or longer than the configured alert duration. Random alternatives use the actual selected tracks. Other alerts default to **Use alert duration**; either mode can be chosen per alert. Fixed timing cuts off playback at the configured duration (2–120 seconds). Missing or failed media uses that duration as a fallback; loading times out after 16 seconds and every alert has a 120-second safety limit. Speech must also finish before the alert ends. Disable notifications or use **Clear** to stop playback immediately. Per-alert media volume is multiplied by the master volume; 0 mutes it. The **Play alert chime** checkbox controls the synthesized chime only. A selected sound or unmuted video replaces that chime. Browser autoplay policies may block sound in the dashboard preview; use OBS to verify final playback. MP3 uploads support both ID3-tagged files and files that start directly with MPEG Layer III audio frames. Files must use codecs supported by the OBS browser; uploads validate file type, but do not transcode or guarantee codec support.

Uploads are limited to 200 MiB each and a 1 GiB library. Files are stored atomically under private `data/media/` on the persistent volume, with owner-only permissions and content-hash filenames. The **Media** section supports multiple-file uploads, search, video/sound/unused filters, and private browser playback previews that do not trigger OBS alerts. Each file lists its attachments across default alerts, subscription tiers, Bits overrides, rewards, commands, and first-chat greetings, with links to their settings. Saved attachments, unsaved additions, and removals awaiting save are labeled separately. Reuse files from alert dropdowns; delete unused files in **Media**. Saved and draft attachments disable deletion; the server also rejects deletion of saved attachments. Uploads and deletions apply immediately; assigning or detaching files requires **Save all changes**. The overlay credential can read media files (including byte-range playback) but cannot list the library, upload, delete, or manage settings. URLs and local filesystem paths cannot be configured as alert media. Refresh the OBS browser source after this upgrade to load media playback support.

## Subscription tiers

**Alerts → Subscriptions** provides separate Prime, Tier 1, Tier 2, and Tier 3 overrides for both new subscriptions and resubscriptions. Enable **Customize** for a tier to copy its current default, then edit its message, duration, color, video, sound, and volume. Save before using **Preview saved alert**. Uncheck Customize to return to the default. The main subscription/resub enable toggle remains the master switch. Gift batches keep the existing gift alert. Existing settings require no migration and keep their current defaults.

New-sub and resub alerts use `channel.chat.notification` to read Twitch’s `is_prime` flag. The overlapping `channel.subscribe` and `channel.subscription.message` notifications are ignored for alerts, preventing duplicates; chat gifts and notifications originating in another shared-chat channel are also ignored. If Twitch omits the optional Prime flag for a level-1 non-gift resub, the default resub alert is used and `{tier}` reads `Tier 1 / Prime`, rather than guessing. Twitch’s documented subscription event format is described in the [EventSub reference](https://dev.twitch.tv/docs/eventsub/eventsub-reference/). Existing chat grants cover the new subscription.

## Native shoutout command

Broadcaster and moderators can use `!so username` or `!so @username` to send a native Twitch shoutout as **PhatBotSlim**. Command names and usernames are case-insensitive. `!commands` lists it as moderator-only. Viewer, bot, preview, and other-channel shared-chat commands cannot trigger it. `!so` is reserved and cannot be replaced by a custom reply.

The bot requires `moderator:manage:shoutouts` authorization and moderator status in PhatAnon's channel. Twitch requires the source channel to be live with viewers and rejects self-shoutouts, so `!so PhatAnon` in PhatAnon's channel explains the restriction. Successful requests show Twitch’s native shoutout; failures return a short chat explanation as PhatBotSlim. No fallback to PhatAnon is used.

A five-second command guard limits repeated requests. Twitch permits one shoutout every two minutes and the same target once every sixty minutes. Streamdesk persists local cooldowns and chat-message receipts, bounds/ages queued requests, and does not automatically retry uncertain delivery. Local state is stored privately in `data/shoutouts.json`; Twitch remains authoritative for shoutouts made through other tools. See [Send a Shoutout](https://dev.twitch.tv/docs/api/reference/#send-a-shoutout).


### Chat garden

**Chat → Chat garden** controls the pixel-art garden in the existing OBS overlay and Overview preview. PhatBotSlim’s special robot-beet legend is 32px. Chatters are 48px, followers 57px, subscribers 72px, and legends 99px at 100% scale. Moderator badges add mallets, VIP badges add wings, and configured legendary members use their uploaded artwork. PhatAnon uses a built-in crowned beet with scepter. The Twitch login `kiwibern27` starts with KiwiBern27’s crowned kiwi and scepter. Legends use no separate addons. Characters face their travel direction, drift slowly, hop with a slight squash, and display names above their artwork. A compact command reference sits inside the ground strip.

**Legendary members** in the same dashboard section lets you add a Twitch username and upload artwork, rename a member, replace an image, or remove their legend assignment. Each Add/Save/Remove action applies immediately, independently of **Save all changes**, and updates members already visible in OBS. PNG, JPEG, and GIF uploads are limited to 8 MiB and 2048 × 2048 pixels; transparent PNG is recommended. Images are validated and stored as PNG, with GIFs using the first frame. The registry and images persist in private `data/garden-legends.json` and `data/garden-images/`. Up to 100 legends and 256 MiB of image storage are supported. Unused uploaded images are removed after replacement/removal. Removing a legend restores their normal role-based character, and removing the default Kiwi does not recreate her on restart. Matching uses the Twitch login, not a display-name claim. **Preview saved garden** includes all configured legends.

Choose position, width, character scale, name labels, and the page interval. Existing width, position, enablement, and page interval settings remain intact. Legacy beet sizing and hidden-name settings migrate to the approved 100% pixel-character scale with names shown; both remain adjustable in the dashboard. Up to 60 characters are displayed per page; pairs stay on the same page. **Preview saved garden** shows all four tiers and role addons for 30 seconds without changing real membership or sending chat. **Clear** dismisses the preview and restores the live garden. Save settings before previewing. The playground link opens the separate local simulator.

PhatAnon (account ID `29918156`) always appears while the stream is verified live, even before anyone chats and when Twitch’s chatter list omits him. His crowned beet with scepter uses legend sizing and stays on every garden page; `!leave` cannot remove him. When KiwiBern27 is present, she and PhatAnon automatically pair, taking priority over other pairings. They stay paired while both are present; manual `!together` changes cannot split or steal this pair. Matching uses Twitch login, not display name. Jail and ad jail still separate their movement when only one is jailed; they reunite when both are on the same side. Kiwi leaving or losing chat presence removes her from the visible pair; returning restores it. Other people appear only after chatting during the current verified live stream and while Twitch reports them present. PhatBotSlim (known account ID `611325223`) is included after chatting, while present, with its fixed robot-beet artwork; bot messages still cannot execute garden commands or trigger replies to itself. Other channels’ shared-chat messages are excluded. The existing 30-second chatter poll refreshes membership, and stale presence expires within 90 seconds. Ordinary departures can return without another message. The roster, explicit leave state, and pair relationships survive restarts in private, atomically saved `data/garden.json`; a new broadcast starts a fresh roster. Explicit character choices are saved separately within that file by Twitch user ID and survive new broadcasts, absences, and username changes. Existing saved choices migrate automatically. Restarted overlays wait for verified presence. Subscriber, moderator, and VIP status follows chat badges. Follower status is checked with the broadcaster’s authorized [Get Channel Followers](https://dev.twitch.tv/docs/api/reference/channels/#get-channel-followers) endpoint, cached for five minutes, with up to ten checks per five-second cycle; new follow/subscription events update existing members immediately. Failed lookups retain known roles.

Built-in garden commands operate in the verified live channel. Commands affect the sender except `!jail [name]`, which anyone can use on another present member:

- `!dance`: four seconds of quick hops and side-to-side movement in place.
- `!leave`: hide the sender until `!rejoin`, even if they keep chatting or remain in the presence list.
- `!rejoin`: restore that member’s appearance and roles without restoring a broken pair.
- `!adjail`: jail yourself until the current confirmed ad break ends. Takes no arguments and has no cooldown. Ignored silently outside an active ad break (including overlay test ads). Repeating it does not stack time, and an existing longer sentence is preserved. Uses the same countdown and pairing behavior as jail; no chat reply is sent.
- `!jail [name]`: send a present garden member to the fenced area on the right for five minutes; omit the name to jail yourself. Everyone can use it, with no cooldown. Each additional use adds five minutes to the remaining sentence and sends the extension message. Duplicate deliveries of the same Twitch message do not add time twice. A countdown stays visible under the jailed member’s name, even with name labels disabled.
- `!change` without a selection replies with usage, available types, an example, and `!change random`, even during the garden action cooldown or after leaving. `!change <type>`: choose strawberry, tomato, carrot, eggplant, pumpkin, or cucumber. The choice persists until another choice, becoming a legend, or `!change random`. Random clears the saved preference and restores automatic selection, stable within each stream. Paired members on the same side of the jail fence change together and each saves the choice; legends keep their custom artwork. Removing or renaming a legend assignment does not restore an earlier regular-character choice.
- `!hug <name>`: quickly approach another active member and display small hearts. Paired members act together.
- `!together [name]`: pair with another member; omit the name (or name the current partner) to separate. Naming a new unpaired member switches partners. Pairs share actions until either member uses `!together` or `!leave`; a third party cannot break their pairing.

Jail preserves a pair’s relationship: they move separately while on opposite sides of the fence and reunite when both are jailed or both are free. Actions and character changes are shared only on the same side; hugs cannot cross the fence, and pairing changes wait until both sentences end. Explicit `!leave` still ends the pair; leaving and rejoining does not clear a sentence. Sentence deadlines persist across restarts and reconnects, count down while absent, and reset with the roster on a new broadcast. **Chat → Chat garden** includes separate **Jail arrival message** and **Jail extension message** fields, supporting `{user}` and `{remaining}` (minutes:seconds). Blank fields use defaults. Save changes to apply them. Messages use the existing paced PhatBotSlim reply queue.

Names match Twitch logins or unique display names case-insensitively and accept `@`. Invalid commands receive a short reply through the existing PhatBotSlim queue; successful actions are visual. Commands other than `!jail` and `!adjail` have a two-second per-member cooldown; none can edit dashboard settings. They appear in `!commands` when the garden is enabled and cannot be overridden by custom replies. Artwork is embedded locally; OBS credentials can fetch the eleven approved bundled garden assets and uploaded PNG images, but cannot manage legendary members or access the playground or dashboard. Reconnecting does not replay expired actions. Reduced-motion mode keeps characters still while membership, artwork changes, and hearts continue to work.

### Garden playground (standalone prototype)

Open `/garden-lab` on your Streamdesk server (for example, `http://127.0.0.1:8095/garden-lab`) after rebuilding and restarting. This separate testing page uses embedded pixel-art characters and browser-local simulated members; it does not connect to Twitch, persist a roster, or change the live chat garden or OBS overlay. Explicit character choices persist in this browser by simulated name (the live garden uses Twitch user IDs). Hosted access uses the normal dashboard authentication and trusted-client checks.

The right-hand controls add chat members (48px), followers (57px), subscribers (72px), and legends (99px). Choose a garden character or let the page pick one. Moderator and VIP checkboxes add a mallet and compact wings to non-legend characters, independently of size. Legends use only their predefined artwork, without addons even when they have moderator or VIP roles. Mallet handles are anchored to each character’s hand and layered behind the grip, keeping alignment consistent across tiers. The initial legend is KiwiBern27, using her predefined crowned kiwi with scepter; only one KiwiBern27 can be present. Names appear above the characters. Characters wander slowly along the bottom at 3–6.75px per second, hop 4–9px over 1.7–2.7 seconds per hop, and briefly widen on landing. Addons scale proportionally with the character. Pause/resume, name labels, individual removal, clear, and a six-member demo make comparison easier. The test caps the crowd at 60 members and starts paused when the browser requests reduced motion. Reloading restores the demo, including the permanent PhatAnon royal beet and the 32px PhatBotSlim robot beet. The PhatBotSlim button adds the bot back after removal; duplicates are prevented. Clear garden keeps PhatAnon present. PhatAnon and KiwiBern27 automatically pair in the demo and whenever both simulated members are present, with the same jail separation and reunion behavior as the live garden.

Artwork and addons flip with travel direction while names stay readable. The command tester selects a member to send `!dance` (four seconds of quick hops and side-to-side movement in place), `!leave` (remove that member), `!hug Name` (approach another member and show a small heart), or `!together Name` (approach and move together with slightly overlapping artwork and synchronized hops). Targets match names case-insensitively and accept an optional `@`; ambiguous names and self-targets are rejected. Pairs share dances, hugs, and character changes and remain together after actions finish. Only `!together` (without a name to separate, or with a name to switch partners) or either member leaving separates them. Already paired targets must separate before joining someone else. `!change Type` switches both paired characters to strawberry, tomato, carrot, eggplant, pumpkin, or cucumber, or use `!change random` for a random selection, while preserving sizes and roles; legends keep their custom artwork. Departed members remain selectable as “left”; `!rejoin` restores the same character, size, and roles without restoring a former pairing. Clear garden, Load demo, and reload reset the local roster/history but retain saved character choices. **Reset saved character choices** clears them explicitly; `!change random` clears the selected member’s preference (and their partner’s when on the same side of the fence). Pause also pauses command animation. `!jail [name]` supports self-jailing, targeting another present member, unlimited five-minute extensions, editable local arrival/extension message previews, a fenced zone, and a countdown beneath the name. Pairs stay saved across jail and reunite on the same side; actions cannot cross the fence. Names/countdowns remain visible while jailed, including with names turned off. Jail time continues while motion is paused. **Start simulated ad break** starts a local 1–180 second timer for testing `!adjail`; it never starts real ads. **Advance clock 5 minutes** tests extensions and release without waiting. **Start new simulated stream** restores departed members and resets sentences/pairs while retaining selected characters. Local legend promotion accepts optional PNG/JPEG/GIF artwork (8 MiB, 2048 × 2048 maximum), clears the old choice, and removes role addons; removing legend status restores automatic selection. Local artwork is not uploaded and resets on reload. These commands and controls are local simulations, not connected to Twitch chat or dashboard settings.

The lab and live garden share `web/garden-common.js` for character types, command reference, fence bounds, countdown formatting, and jail message defaults. Garden changes must update both experiences and their browser checks; a Go parity test checks the shared vocabulary against the server commands/types/default messages.

Artwork is bundled in `web/garden-lab-assets/`; there is no frontend build or CDN. Browser verification: `STREAMDESK_BROWSER_TEST=1 NODE_PATH=/tmp/streamdesk-browser/node_modules go test -race -run TestGardenLabBrowser .`.

### Watch time

The built-in `!watchtime` command replies as PhatBotSlim with the caller's lifetime tracked hours and minutes. It is available to everyone, has a five-second cooldown, appears in `!commands`, and cannot be overridden. It never changes settings.

Every 30 seconds while PhatAnon is live, Streamdesk reads all pages of Twitch's Get Chatters API using PhatAnon's `moderator:read:chatters` permission. Accounts present in two consecutive successful samples earn the elapsed time; the configured bot is excluded. Silent chat participants count, but this measures live chat presence, not confirmed video playback. Twitch may delay joins/leaves; anonymous viewers and people disconnected from chat cannot be tracked. Shared-chat messages from other channels do not trigger the command.

Totals start at deployment and persist by Twitch user ID in owner-only, atomically saved `data/watchtime.json`. Offline time, restarts, incomplete/failed polls, and gaps over 90 seconds are not credited. No historical watch time can be recovered. The authenticated `GET /api/watchtime` endpoint exposes tracking health and the number of recorded viewers without revealing individual totals.


### Amy text to speech

Every alert, reward override, bit rule, and subscription tier has optional **Enable text to speech (Amy)** controls under **Video & sound**. The voice is `en_US-amy-medium`. Choose viewer message only, alert message only, or both; adjust speech speed (75–150%) and volume (0–100%), then save. Existing alerts remain unchanged until TTS is enabled. Viewer-only speech stays silent for blank input. Optional **Preview viewer message** text is used only for previews and is never filled automatically.

Speech replaces uploaded audio and mutes video audio for that alert. Master volume multiplies speech volume. Alerts stay visible until their selected playback timing and speech have both finished (120-second maximum); generation failures time out and leave the normal alert visible. **Clear** or disabling alerts immediately stops speech and cancels pending playback.

The k3s deployment runs Piper 1.8.0 as a loopback-only sidecar with the Amy model included. Streamdesk connects with `-tts-url=http://127.0.0.1:8098`; omit the flag to disable synthesis in local development. No external TTS account, API key, or per-message bill is needed. Input is plain text, capped at 240 Unicode characters. Only recent server-created alerts can request audio; the overlay cannot submit arbitrary synthesis text. Generated WAVs use a bounded, short-lived memory cache, not the persistent media library.

Build the sidecar with `docker build -t streamdesk-piper deploy/piper`. Piper is GPL-3.0-or-later; the included Amy MODEL_CARD links to its dataset information: https://huggingface.co/rhasspy/piper-voices/blob/main/en/en_US/amy/medium/MODEL_CARD.

Native Twitch chat emotes (global, channel/subscriber, and animated) render from EventSub message fragments on Live controls, alongside BTTV and 7TV. Native emote IDs take precedence over third-party names, and unavailable images fall back to their text. Twitch images are allowed only from its official CDN on the live page.


Scheduled ad breaks now receive an automatic warning at approximately three minutes remaining: PhatBotSlim posts “Ads start in about 3 minutes.” and Amy speaks the same words through the OBS browser source without displaying an alert card. The warning uses master volume and respects disabled alerts for speech. Clear stops it immediately. It uses a separate audio player so it does not replace or postpone the regular alert queue.

Warnings require a freshly verified live stream and Twitch ad schedule. A one-second scheduler checks the three-minute threshold, with a 30-second grace window; missed warnings are not sent late. Manually starting an immediate ad cannot receive a three-minute advance warning. Receipts in private, atomically saved `data/ad-warnings.json` prevent repeat announcements after restarts; a rescheduled break has its own timestamp. Queued chat warnings are dropped if the schedule changes, the stream ends, or their window expires. Delivery is best effort: receipts are saved before dispatch to avoid duplicate announcements after a crash, and an OBS browser source must be connected for speech.


## Bouncing chat emotes

Chat emotes bounce around the existing OBS overlay as viewers use them, independently of the alert queue and redeem videos. Native Twitch emotes (including animated emotes), BTTV, and 7TV are supported; provider aliases follow the same matching rules as Live Controls. Zero-width modifiers travel with the preceding emote (up to four image layers). Repeated emotes are allowed: each occurrence creates a separate bouncing copy, including repeats in the same message or subsequent messages, subject to the total count limits. Unknown text is ignored. Only resolved image URLs are sent to the overlay, with no chat text or viewer identities.

Under **Alerts → Emotes**, enable or disable the effect and adjust size (24–128px), lifetime (2–20 seconds), maximum on screen (1–200), and speed (40–2,400px/second). New defaults are enabled, 64px, eight seconds, 80 emotes, and 900px/second; existing saved speeds are preserved. Choose bounce, explosion, rain, fountain, spiral, or a random effect for chat. Event bursts default to 48 emotes and explosions; follows, subscriptions, resubs, gift subs, cheers, raids, and reward redemptions each have an effect selector and Off option. Events respect the corresponding alert rule and Bits threshold. Bursts randomly sample the channel’s Twitch, BTTV, and 7TV emotes, excluding standalone zero-width modifiers and global emotes. The catalog refreshes every 15 minutes and retains successful results during outages. If no channel emotes are available, event bursts are skipped. **Save all changes**, then use **Preview saved emote bounce** to send a sample to the dashboard and OBS without posting to chat. Separate preview buttons test each effect; previews use a generic sample if the channel catalog is unavailable. Refresh the OBS browser source after upgrading.

Up to eight emotes per message and 20 per second are admitted; extra emotes are dropped instead of queued. Each overlay also enforces its on-screen maximum, replacing the oldest emotes with new arrivals for burst effects (plain bounce drops extras). Event bursts are capped by the saved burst count and on-screen maximum. Emotes fade out at the end of their lifetime. **Clear**, disabling alerts or the effect, and chat moderation clear active emotes. Reconnecting does not replay old chat. With reduced motion enabled in the browser, emotes appear and fade without moving. Failed images are removed automatically. Image requests are restricted to the same Twitch, BTTV, and 7TV CDN hosts used by Live Controls.


### Guess the number

Broadcaster and moderators can run a three-minute chat game in the existing OBS overlay:

- `!startgame number 100` chooses a secret integer from **0–99**; `!startgame number 1000` uses **0–999**. Any integer range size from 2 to 1,000,000,000 is accepted.
- Chatters guess by posting a plain whole number in range. Each chatter has one current guess; another number replaces it. Changed guesses receive a new tie-break position; repeating the same number preserves priority.
- All current guesses appear at their values on a number line. Name labels stay fixed, stacking overlapping guesses from oldest at the top to newest at the bottom. Crowded stacks can be scrolled manually; every guess stays plotted and names never rotate. The countdown runs for exactly three minutes, even if someone guesses the target early.
- At the deadline, the closest guess wins. Equal distances (including identical guesses) favor the earliest current guess accepted by Streamdesk. The overlay reveals the answer and winner, and the bot announces the result in chat. A round with no guesses has no winner.
- `!resetgame number` stops the game, clears guesses, and hides the display immediately. Results otherwise stay visible until reset or a new round. Starting while a round is active asks the moderator to reset first.

Bot messages and remote shared-chat messages cannot play or control the game. The game is independent of garden presence and does not start or modify ads. Private, atomically saved `data/number-game.json` preserves the target, deadline, and guesses across restarts; the target never enters the dashboard/OBS feed before completion. The server finishes games without incoming chat or an open browser. `/game-lab` is an authenticated, isolated playground using the same display; its controls never send chat or modify the real game. Garden behavior remains unchanged.

Number-game wins are tracked per Twitch user ID, both lifetime and separately for each verified Twitch stream. The winner’s counts appear in the result and chat announcement. Counts persist across rounds, resets, and restarts; completion and the win increment are saved atomically to prevent double counting. A round belongs to the stream in which it started. Offline rounds count toward lifetime wins only. Tracking begins with newly completed rounds; past results are not reconstructed. The isolated game playground keeps separate browser-local scores and provides a new simulated stream button.
