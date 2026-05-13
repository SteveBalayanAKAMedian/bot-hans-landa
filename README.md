# bot-hans-landa

A self-hosted Telegram bot that prunes inactive members from a single chat. Activity is tracked passively over a rolling 60-day window. The admin reviews kick candidates in DM and confirms each removal with a button press — the bot never kicks autonomously.

## At a glance

- Single-chat, single-admin, self-hosted (Docker).
- Tracks four activity signals: **sent messages**, **reactions**, **non-anonymous poll votes**, **inline-button presses** on bot posts.
- Weekly background sweep DMs the admin one message per candidate with `[Kick]` `[Skip]` buttons.
- Fortnightly engagement post in the group gives quieter members an easy way to register a tick.
- `/spare` allowlist lets the admin permanently shield specific members.

## Important platform constraints

Two facts about the Telegram Bot API that shaped the entire design — read these before raising issues:

1. **Read receipts are not exposed to bots.** A member who reads every word but never engages leaves no server-side trace. There is no API to learn who has "read" a message in a group. The four signals above are the *only* surfaces the platform exposes, full stop.
2. **No `getChatMembers` endpoint.** A bot cannot enumerate the members of a chat — it can only discover them as they act. Pure lurkers who pre-date the bot's install are invisible to it until they post / react / vote / press a button at least once.

Both are deliberate Telegram platform choices; they apply to every bot, not just this one. Designs that assume otherwise are not implementable.

## How activity is counted

A member is **active** if any of the following occurred inside the activity window (default 60 days):

| Signal | Underlying event | Prerequisite |
|---|---|---|
| Sent a message in the chat | `Message` | Bot privacy mode disabled in BotFather |
| Added a reaction | `MessageReactionUpdated` | Bot is admin in the chat |
| Voted in a non-anonymous poll | `PollAnswer` (non-empty `OptionIDs`) | — |
| Pressed an inline button on a bot post | `CallbackQuery` with `eng:` data prefix | — |

Any member with none of the four within the window is a candidate at the next weekly sweep.

## Project layout

```
.
├── bootstrap.sh                  First-time setup and re-deploy helper
├── compose.yaml                  docker compose: one service, volume-mounted SQLite
├── Dockerfile                    Multistage; distroless static runtime
├── go.mod / go.sum               Module + lockfile (Go 1.25+)
├── cmd/bot/
│   └── main.go                   Entrypoint: wires config, storage, handlers, schedulers
└── internal/
    ├── config/                   Env-driven configuration loader
    ├── storage/                  SQLite store: members, spared, meta tables
    ├── handlers/
    │   ├── activity.go           Records message / reaction / poll-vote activity
    │   ├── members.go            ChatMember updates: seed on join, mark left on leave
    │   └── admin.go              DM commands gated on ADMIN_USER_ID
    ├── sweep/                    Weekly ticker, candidate DM, Kick/Skip callbacks
    └── engagement/               Fortnightly group post + button-press callback
```

## Architecture

A single Go binary connects to Telegram via long-polling using [`go-telegram/bot`](https://github.com/go-telegram/bot) v1.20. Update events flow into the bot's default handler, which fans them out by type to per-domain handlers in `internal/handlers/`. Any user action that counts as activity calls `storage.Store.Touch`, which upserts the user's row in the `members` SQLite table with a fresh `last_seen_unix` timestamp.

Two goroutines run on tickers:

- **Sweep** (default: weekly). Selects members whose `last_seen_unix` is older than `ACTIVITY_WINDOW_DAYS` and who are not on the spared list, fetches the chat's current administrators (always exempted), and DMs the admin one Telegram message per remaining candidate. Each DM carries a `[Kick]` and `[Skip]` inline-keyboard button.
- **Engagement** (default: fortnightly). Posts a message in the chat with inline buttons. Any press records the presser as active. Content is a placeholder for now.

Inline-button callbacks are routed by data prefix:

- `kick:<user_id>` — admin-only; calls `BanChatMember` and edits the candidate DM to `[KICKED]`.
- `skip:<user_id>` — admin-only; just edits the DM to `[SKIPPED — will re-check next sweep]`.
- `eng:<variant>` — open to everyone; records activity for the presser.

Non-admins who press `kick:` or `skip:` get a per-user *"Admin only."* alert via `answerCallbackQuery(show_alert=true)` and nothing else happens. This is the only per-user-visible message surface Telegram exposes to bots; there is no ephemeral group message in the Bot API.

## Admin commands

All commands are issued in a private chat (DM) with the bot, by the configured `ADMIN_USER_ID`. Commands from any other user, or in any other chat, are silently ignored.

| Command | Effect |
|---|---|
| `/start` | Bootstrap the DM channel. The admin must do this once before the bot can DM them. |
| `/status` | Counts: tracked members, currently in chat, spared, current candidates, last sweep time. |
| `/spare @username` | Add a user to the no-kick allowlist. The user must have been observed by the bot at least once. |
| `/unspare @username` | Remove a user from the allowlist. |
| `/sparelist` | List everyone on the allowlist. |

## Configuration

All configuration is via environment variables loaded from `.env` (see `.env.example`).

| Variable | Required | Default | Notes |
|---|---|---|---|
| `TELEGRAM_TOKEN` | yes | — | Token from `@BotFather`. Treat as a secret. |
| `CHAT_ID` | yes | — | The group/supergroup chat ID; supergroup IDs start with `-100`. |
| `ADMIN_USER_ID` | yes | — | Numeric Telegram user ID authorised to control the bot. |
| `DB_PATH` | yes | `/var/lib/bot-hans-landa/bot.db` | SQLite file path inside the container. |
| `ACTIVITY_WINDOW_DAYS` | yes | `60` | Inactivity threshold. |
| `SWEEP_INTERVAL_HOURS` | yes | `168` | Sweep cadence (168 = weekly). |
| `ENGAGEMENT_INTERVAL_HOURS` | yes | `336` | Engagement-post cadence (336 = fortnightly). |

## Setup

### 1. Register the bot with BotFather

Open a chat with `@BotFather`:

1. `/newbot` — pick a display name and a globally unique `@username` ending in `bot`. Save the HTTP API token it replies with.
2. `/setprivacy` → select your bot → **Disable**. Without this, the bot only sees messages addressed to it; activity tracking will be broken.
3. *(Optional)* `/setcommands` → paste:

   ```
   start - Bootstrap admin DM channel
   status - Show current activity counts
   spare - Add a user to the no-kick list
   unspare - Remove a user from the no-kick list
   sparelist - List all spared members
   ```

### 2. Find your IDs

- **Your user ID:** DM `@userinfobot` and send anything; it replies with your numeric ID.
- **Chat ID:** add `@userinfobot` to the group briefly, post any message in the chat, note the chat ID it reports, remove it.

### 3. Add the bot to the chat

Add the bot as a regular member, then promote it to admin with at least the **Restrict members** permission (required for `BanChatMember`). Without admin status, reaction events are not delivered and kick attempts fail.

### 4. Configure and run

```bash
cp .env.example .env
# Edit .env: TELEGRAM_TOKEN, CHAT_ID, ADMIN_USER_ID
./bootstrap.sh
```

`bootstrap.sh` validates `.env`, builds the image, and starts the container.

```bash
docker compose logs -f bot   # follow logs
docker compose down          # stop
./bootstrap.sh               # re-deploy after code changes
```

### 5. Bootstrap the admin DM

From your admin Telegram account, send `/start` to the bot in a private chat. Without this, the bot cannot DM you, and weekly sweep notifications fail with `403 Forbidden: bot can't initiate conversation with a user`.

## Storage

Three SQLite tables, all created automatically on first start:

- `members(user_id, username, first_name, last_seen_unix, last_seen_kind, in_chat, joined_unix)` — one row per observed user; `last_seen_kind` records *which* signal last refreshed them.
- `spared(user_id, spared_at_unix, spared_by_user_id)` — allowlist.
- `meta(key, value)` — small key/value store for bookkeeping (`last_sweep_at`, etc.).

The database file lives at `DB_PATH` inside the container, on a named Docker volume (`bot-data`) so it survives container rebuilds.

## Local development (without Docker)

```bash
set -a; source .env; set +a
go run ./cmd/bot
```

Pre-commit sanity checks:

```bash
go vet ./...
go build ./...
gofmt -l .   # should print nothing
```

## Known limitations

- **Pre-existing pure lurkers are invisible.** No `getChatMembers` endpoint, no workaround inside the Bot API.
- **Reactions require bot to be admin.** Without admin status, `MessageReactionUpdated` events are not delivered.
- **Privacy mode must be disabled in BotFather** to receive ordinary group messages.
- **Kick is permanent.** `BanChatMember` with no follow-up unban. Kicked users cannot rejoin via invite link unless the admin manually `/unban`-s them.
- **Single chat, single admin.** Multi-tenancy would require schema changes and config rework.

## License

No license declared. All rights reserved by default until a `LICENSE` file is added.
