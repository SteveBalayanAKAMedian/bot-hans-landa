# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project mission

`bot-hans-landa` is a self-hosted Telegram bot that prunes inactive members from a single chat. A member with no observed activity in the last 60 days becomes a kick candidate. The admin reviews candidates in DM and confirms each kick by tapping a button.

## Critical platform constraint — read before touching anything

**The Telegram Bot API does not expose message read receipts to bots, nor a user's "online" / "last seen" state.** A silent lurker who reads every word but never posts, reacts, votes, or taps a button leaves zero server-side trace. This is a deliberate Telegram privacy choice and cannot be worked around within the Bot API. Do not design as if these signals exist.

Activity must be inferred from the four signals the Bot API *does* expose for users in a group chat:

1. The user **sent a message** in the chat.
2. The user **added a reaction** (`MessageReactionUpdated`). Requires the bot to be admin in the chat, otherwise the event is not delivered.
3. The user **voted** in a non-anonymous poll.
4. The user **pressed an inline button** on a bot-posted message in the chat.

Any of the four within the activity window = "active". None = candidate.

There is also **no ephemeral / per-user-visible message in a group chat** (unlike Slack/Discord). The only per-user-visible surface is `answerCallbackQuery` with `ShowAlert=true` (a popup, fires only in response to a button press) or a DM. Consequently, the admin's kick controls live in the bot's DM with the admin, not in the group.

## Locked-in decisions

| Decision | Value |
|---|---|
| Language | Go (toolchain bumps to 1.25 because of `modernc.org/sqlite`) |
| Telegram library | `github.com/go-telegram/bot` v1.20.0 |
| SQLite driver | `modernc.org/sqlite` (pure Go, no CGO — keeps the Docker image static) |
| Deployment | Docker container, self-hosted on the user's machine |
| Scope | Single chat (`CHAT_ID` env), single admin (`ADMIN_USER_ID` env) |
| Activity window | 60 days (configurable via `ACTIVITY_WINDOW_DAYS`) |
| Sweep cadence | Weekly (`SWEEP_INTERVAL_HOURS=168`) |
| Engagement-post cadence | Fortnightly (`ENGAGEMENT_INTERVAL_HOURS=336`) |
| Kick semantics | Permanent ban (`BanChatMember` without follow-up unban). Admin manually unbans if re-inviting. |
| Approval UI | Per-candidate DM to admin with `[Kick] [Skip]` buttons. Not posted in group. |
| Allowlist | `spared` table; managed via DM commands `/spare`, `/unspare`, `/sparelist` |
| Admin DM bootstrap | Admin must `/start` the bot once in DM before the bot can DM them (Telegram anti-spam) |
| Bot's chat role | Admin (required for `MessageReactionUpdated` delivery and for `BanChatMember`) |

## Architecture

```
cmd/bot/main.go                      entrypoint: config → storage → bot → schedulers
internal/config/                     env-driven configuration loader
internal/storage/                    SQLite store (members, spared, meta tables)
internal/handlers/activity.go        message / reaction / poll-vote → Store.Touch
internal/handlers/members.go         chat_member updates → Seed on join, MarkLeft on leave
internal/handlers/admin.go           DM commands gated on ADMIN_USER_ID + private chat
internal/sweep/sweep.go              weekly ticker, candidate DM, kick/skip callbacks
internal/engagement/engagement.go    fortnightly group post (placeholder content) + button callback
```

**Update routing**: `WithDefaultHandler` dispatches non-command messages, reactions, poll answers, and chat-member updates by type. `RegisterHandler` is used for command messages (`/start`, etc.) and for callback queries by data prefix (`kick:`, `skip:`, `eng:`). Specific handlers run before the default handler — so registered commands never reach the dispatcher.

**Callback data conventions**:

- `kick:<user_id>` — sweep DM kick button. Admin-only (server-side gated on `cq.From.ID`).
- `skip:<user_id>` — sweep DM skip button. Admin-only.
- `eng:<variant>` — engagement-post button. Anyone may press; press records activity.

**Observability of members**: the bot can only track users it has observed at least once. Existing members at install time who never post / react / vote / press a button are invisible to the bot and cannot be tracked or kicked. This is a Telegram Bot API limitation (no `getChatMembers` endpoint), not a bug. Acceptable because the bot's purpose is to remove people whose absence of activity is provable; we cannot make claims about users we have never seen.

## Build, lint, run

```bash
# Local development (requires .env populated):
set -a; source .env; set +a
go run ./cmd/bot

# Verify before commit:
go vet ./...
go build ./...
gofmt -l .   # should print nothing

# Docker (production target):
cp .env.example .env  # then fill in TELEGRAM_TOKEN, CHAT_ID, ADMIN_USER_ID
docker compose up -d --build
docker compose logs -f bot
```

## Deployment checklist

1. Create the bot via `@BotFather`; obtain the token.
2. Disable bot privacy mode in `@BotFather` (`/setprivacy` → `Disable`) so the bot can see all messages in the group.
3. Add the bot to the target chat and **promote it to admin** with at least `Restrict members` and `Manage chat` rights. Without admin status, `MessageReactionUpdated` events are not delivered and `BanChatMember` will fail.
4. Find `CHAT_ID` (supergroups start with `-100`) and `ADMIN_USER_ID` via `@userinfobot` or by forwarding a message into the bot's logs.
5. Populate `.env` from `.env.example`.
6. `docker compose up -d --build`.
7. As the admin, send `/start` to the bot in a private chat. The bot can now DM you.
