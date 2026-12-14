# dialup-bbs (NoBrowser)

> **English** | [한국어](README.ko.md)

> A retro dial-up style community server accessible **exclusively over SSH (`ssh -p 2222`) — no web browser required.**

Inspired by 1990s dial-up BBS systems (`go <channel>` line CLI) combined with user-created, self-moderated topic channels where **anyone can create a channel and manage it as Owner/Moderator**.

Because the server exposes **zero HTTP/web ports**, it stays invisible to search engines, web crawlers, and web spam bots — acting like a quiet terminal hideout that anyone can still join instantly using their built-in `ssh` client.

```text
ATZ
OK
ATDT 01410...
CONNECT 56000 / V.90

==========================================================
   [ DIALUP-BBS ]  Terminal-Only Community v0.3
   User: Alice (@alice)  |  Online: 3  |  Screen: 80 cols
==========================================================
  1. Channel Directory          2. Search Channels
  3. Create Channel             4. Public Live Chat
  5. Online Users               6. Settings (Nick/Theme/Output/Lang/Key)

  [Popular Posts] (Enter #num to read)
  #12 [/dev] SSH key auto-login feels so clean (★5)
----------------------------------------------------------
  #num | find | my | dm | room | chat @ID | go <ch> | lang | logout | h | x
Select >> go dev
```

## Why `dialup-bbs`?

- **1. No Browser · No Search Indexing**: No HTTP port is opened — zero search-engine scraping, web spam bots, popups, or ad trackers.
- **2. Zero-Install Access**: Anyone on Windows (PowerShell), macOS, or Linux can connect in one command with their built-in `ssh` client.
- **3. End-to-End SSH Encryption + No OS Shell Escape**: All traffic is encrypted via SSH, and the Go server handles SSH channels directly without spawning `/bin/sh` or any system shell.
- **4. Ultra-Lightweight Single Binary**: Powered by Pure Go + embedded SQLite (`modernc.org/sqlite`) with no CGO, external database, or web server required — runs comfortably on a low-cost VPS or home server.
- **5. 1-Second Guest Browsing + Passwordless SSH Key Auto-Login (`1:N` PCs)**: Visitors can jump in with `Enter` / `guest`, while members enjoy automatic SSH public-key login across multiple machines via one-time `link` codes.
- **6. Self-Moderated Channels + Built-In Safety Tools**: Users can open and moderate their own channels, backed by server-wide PII blocking, spam keyword filters, flood/duplicate guards, report-threshold bans, a single-owner `/admin` console, and optional `AES-256-GCM` audit logs.
- **7. Extensible Multi-Language Support (`MIT`)**: Ships with embedded JSON locales (`ko`, `en`, `ja`) via `embed.FS` and runtime `lang` switching — adding a new language only requires dropping in one JSON file.

## Community Usage Guide

### 1. Connect in 10 Seconds

Open your terminal (PowerShell, iTerm2, Linux/macOS Terminal, etc.) and connect:

```bash
ssh -p 2222 <server-host>
```

- **Browse as Guest**: Press `Enter` or type `guest` to browse channels and join live chat immediately with a temporary nickname.
- **Create an Account**: Type `join` to register an ID, password, and nickname. If your machine has a local SSH public key (e.g., `~/.ssh/id_ed25519.pub`), future connections **log you in automatically without a password**.
- **Link Additional PCs (`1:N`)**: On your primary machine, go to `6 → 4 → code` to generate a one-time link code, then type `link <code>` on the login screen of your new machine.
- **Switch Language Anytime**: Type `lang en`, `lang ko`, or `lang ja` (or just `lang` to pick interactively) on the login screen, in the Main Plaza, or in Settings (`6 → 5`). Member preferences are saved in SQLite.

### 2. Everyday Workflows

- **Reading & Posting**
  - In the Main Plaza, type `#<post-id>` (e.g., `#12`) to jump straight into a popular or recent post.
  - Enter a channel with `go <channel-id>` (e.g., `go dev`) or `1` (Channel Directory).
  - Inside a board, type `w` to compose a post (end with `.` on its own line to publish), `u` to upvote, `c` to comment, `find <keyword>` to search, and `my` to review your posts and comments.
- **Creating & Moderating Your Own Channel**
  - Select `3` in the Main Plaza to create a channel and become its **Channel Owner**.
  - Inside your channel, use `/manage` to appoint/remove **Moderators**, `/notice <id>` to pin announcements, `/del <id>` to delete posts, and `/ban <@user|post-id>` to ban disruptive users from your channel.
- **Real-Time Chat, Secret Rooms & 1:1 DMs**
  - **Public Plaza Chat**: Press `4` in the Main Plaza to chat with everyone online.
  - **Channel Chat**: Type `chat` inside any channel board to join that channel's dedicated chat room.
  - **Invite-Code Secret Rooms**: Type `room` in the Main Plaza to create a private room with a random invite code (and optional password), and share `room <code>` with friends.
  - **1:1 Live Chat & Async DMs**: Members can start a live 1:1 room with `chat @username`, or send asynchronous direct messages via `dm` / `msg @username <message>`.
- **Personalizing Your Terminal (`6` Settings)**
  - `1` Nickname · `2` Color Theme (Hitel Blue / Terminal Green / Mono) · `3` Output Mode (Instant / 90s Dial-up Typewriter) · `4` Linked SSH Devices · `5` UI Language (`ko` / `en` / `ja`)

### 3. Great Use Cases

- **Developer / Linux / Security Hangouts**: A distraction-free, terminal-native hangout with no web links or search indexing.
- **Private Team, Study Group, or Club Boards**: Spin up a self-contained community in minutes using a single binary and one SSH port.
- **Retro BBS & International Text Communities**: Classic 56K modem intro, typewriter output mode, `#id` jump navigation, and built-in multi-language switching.

### 4. Server Owner Quick Start

- Set `BBS_OWNER_ADMIN=<your-account-id>` in `.env` and start the server.
- When logged in as that account, **`0. [Admin Console]`** appears in the Main Plaza (also reachable via `/admin`) with dashboard stats, report queue actions, spam blocklist management, post blind/delete, global bans, live session kick, and audit log status.

---

## Core Features

- **SSH-Only Line CLI**: Built on `golang.org/x/crypto/ssh` with full CJK 2-column width and backspace handling (`go-runewidth`)
- **Guest + Member + SSH Public Key Auto-Login (`1 Account : N PCs`)**:
  - Instant guest access (`Enter` or `guest`)
  - Automatic SSH public-key authentication (`1 PC = 1 Account`, multi-device linking via `6 → 4`)
  - Password fallback (`bcrypt`) with 5-attempt lockout, progressive backoff, timing-attack mitigation, and per-IP concurrent connection limits
- **User-Created Channels & Delegation**: Channel Owners and Moderators can pin notices (`/notice`), delete posts/comments (`/del`), manage moderators (`/manage`), and issue channel bans (`/ban`)
- **Live Chat Hub & Direct Messages**: Go goroutine/channel-based real-time chat (`/who`, `/rooms`, `/join`, `/mkroom`, `/invite`, `/report`, `/leave`) plus persistent 1:1 DMs (`dm`)
- **Multi-Language (`embed.FS` JSON i18n)**: Built-in `ko`, `en`, and `ja` catalogs with runtime `lang` switching and zero-friction open-source locale contributions
- **Moderation & Abuse Prevention**:
  - Two-tier bans (channel bans + report-threshold global bans using `HMAC-SHA256` IP hashes — **no plaintext IPs stored by default**)
  - Sliding-window rate limiting, consecutive duplicate flood guard, PII auto-blocking, and configurable spam keyword filtering
- **Optional Encrypted Audit Logging**: When `BBS_AUDIT_LOG_ENABLED=true`, connection/post/comment/chat IPs are encrypted with `AES-256-GCM`, auto-purged after `BBS_AUDIT_RETENTION_DAYS` (default 90 days), and decryptable only offline on the server host via `--audit-export`
- **Single Binary + Pure Go SQLite**: Uses `modernc.org/sqlite` — builds cleanly without CGO/GCC

## Quick Start

### 1. Run Locally (Go 1.24+)

```bash
cp .env.example .env
# Recommended: set a random BBS_IP_HASH_SECRET in .env
go run ./cmd/bbs-server
```

Connect from another terminal:

```bash
ssh -p 2222 localhost
```

### 2. Build Single Binary

```bash
go build -o bbs-server ./cmd/bbs-server
./bbs-server
```

### 3. Run with Docker

```bash
docker build -t dialup-bbs .
docker run -d \
  -p 2222:2222 \
  -e BBS_IP_HASH_SECRET="replace-with-your-random-secret" \
  -v $(pwd)/data:/app/data \
  --name dialup-bbs \
  dialup-bbs
```

## Environment Variables (`.env`)

| Variable | Default | Description |
| :--- | :--- | :--- |
| `BBS_ADDR` | `:2222` | SSH server listen address |
| `BBS_HOST_KEY_PATH` | `./data/ssh_host_key` | SSH host private key path (auto-generated on first run) |
| `BBS_DB_PATH` | `./data/bbs.db` | SQLite database file path |
| `BBS_IP_HASH_SECRET` | `dev-secret-change-me` | `HMAC-SHA256` secret for IP hashing |
| `BBS_REPORT_THRESHOLD` | `3` | Distinct reporters within 24h required to trigger a global auto-ban |
| `BBS_BAN_HOURS` | `24` | Default duration (hours) for auto-bans and channel bans |
| `BBS_OWNER_ADMIN` / `BBS_ADMIN_USERS` | *(empty)* | Sole server owner admin ID (`BBS_OWNER_ADMIN` takes precedence; single owner only) |
| `BBS_OPERATOR_CONTACT` | `operator@example.com` | Operator contact shown in `policy` (terms/privacy/takedown requests) |
| `BBS_AUDIT_LOG_ENABLED` | `false` | When `true`, stores AES-256-GCM encrypted IP audit logs |
| `BBS_AUDIT_ENC_KEY` | *(empty)* | Encryption/decryption key for audit logs (required when enabled) |
| `BBS_AUDIT_RETENTION_DAYS` | `90` | Days to retain audit logs before automatic purge |
| `BBS_MAX_CONNS_PER_IP` | `5` | Max concurrent SSH connections per IP (DoS/brute-force protection) |
| `BBS_DEFAULT_LANG` | `ko` | Default UI language code (`ko` / `en` / `ja`, extensible via `internal/i18n/locales/*.json`) |

## Command Reference

- **Login Screen**: `Enter` or `guest` (guest) · `join` (sign up) · `login` or `<ID>` (member login) · `link <code>` (link new PC) · `lang [code]` (switch language) · `policy` (terms/privacy) · `x` (quit)
- **Main Plaza**: `1~6` (menu) · `#<id>` / `read <id>` (open post directly) · `find <keyword>` (global post search) · `my` (my posts & comments) · `dm` / `msg <@ID> <text>` (1:1 DM) · `room [code]` (secret chat room) · `chat <@ID>` (1:1 live chat) · `go <channel>` (jump to channel) · `lang [code]` (switch language) · `login` / `logout` · `policy` · `/admin` (owner) · `t` (refresh) · `h` (help) · `x` (`NO CARRIER` disconnect)
- **Settings (`6`)**: `1` (nickname) · `2` (theme) · `3` (instant / dial-up typewriter output) · `4` (SSH device management: `code`, `bind`, `del`) · `5` (language)
- **Channel Board**: `<post-id>` (read) · `w` (write post; `.` to publish) · `find <keyword>` (channel search) · `chat` (channel chat room) · `n` / `p` (next/prev page) · `r` (report) · `b` / `t` (back to plaza)
- **Post View**: `u` (upvote/unvote) · `c` (comment) · `r` (report) · (author) `e` (edit post) · `d` (delete post) · `ec <comment-id>` (edit comment) · `dc <comment-id>` (delete comment)
- **Channel Owner / Moderator**: `/manage` · `/del <id>` · `/notice <id>` · `/ban <@ID|post-id>`
- **Server Owner Admin**: `0` (Main Plaza) or `/admin` (Admin Console) · `/blind <id>` · `/unblind <id>`
- **Live Chat**: `/who` · `/rooms` · `/join <plaza|channel|secret-code|@ID>` · `/mkroom [title]` · `/invite <@ID>` · `/report <nick>` · `/leave`

## Mobile Access & Dedicated App (`mobile/`)

- **Narrow Portrait Layout**: Automatically adapts down to `36 cols` for mobile portrait screens.
- **Any SSH Client**: Connect immediately from Termius, Termux, or any mobile SSH app on port `2222`.
- **Dedicated Flutter SSH Client (`mobile/`)**: Built with `dartssh2` + `xterm`, auto-connects to the server baked in at build time (`--dart-define=BBS_HOST/BBS_PORT`), generates an Ed25519 key for auto-login, and provides quick-action terminal buttons (`↵`, `t`, `b`, `#`, `go `, `1~6`, `w`, `chat`).
- **CI APK Builds**: Set GitHub Repository Variables (`BBS_HOST`, `BBS_PORT`) and push to trigger [mobile-build.yml](.github/workflows/mobile-build.yml) for automatic `app-release.apk` builds.

## Offline Audit Export (Server Host Only)

Audit logs cannot be decrypted over SSH. For lawful compliance requests, decrypt locally on the server host:

```bash
./bbs-server --audit-export --audit-limit 50
./bbs-server --audit-export --audit-post-id 12
```

## Contributing New Languages (i18n)

Translation files under `internal/i18n/locales/` are embedded into the binary via `embed.FS` (`ko.json`, `en.json`, `ja.json` included by default).

To add a new language:
1. Copy `internal/i18n/locales/en.json` to `internal/i18n/locales/<lang-code>.json` (e.g., `es.json`, `de.json`, `fr.json`).
2. Translate `"lang.name"` and all message keys, keeping `printf` format verbs (`%s`, `%d`) in the same order.
3. Run `go test ./internal/i18n/...` to verify key and format-verb parity.
4. Rebuild — the new locale automatically appears in `lang` and `BBS_DEFAULT_LANG`.

## License

[MIT License](LICENSE)
