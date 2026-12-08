<div align="center">

<img src="docs/screenshots/ccmux-logo.png" alt="ccmux" width="520" />

_A cross-device tmux session manager for AI coding agents._

**Run your coding agents from any device — even your phone.**

ccmux is one TUI for every coding-agent session you've got running — Claude Code, Codex, Cursor, and more. If you've used tmux, the mental model is one sentence: **ccmux is a tmux session manager built for coding agents.** tmux keeps each session alive in the background; ccmux is the single dashboard over all of them — color-coded by what each agent is doing, on every device you own. Start, resume, and supervise them all from your Mac, your laptop, or your phone. No tmux session names to memorize, no `claude --resume <hash>` to type, no SSH-then-attach gymnastics. It runs over your tailnet and attaches over SSH or Mosh. Setup is one command.

[![CI](https://github.com/skzv/ccmux/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/skzv/ccmux/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/badge/go-1.26+-00ADD8.svg)](https://go.dev/)
[![License: FSL-1.1-MIT](https://img.shields.io/badge/license-FSL--1.1--MIT-blue.svg)](LICENSE)
[![Status: alpha](https://img.shields.io/badge/status-alpha-orange.svg)](#status)
[![Made with Charm](https://img.shields.io/badge/made_with-Charm-FF66CC.svg)](https://charm.sh/)

<img src="docs/vhs/out/cuj00_hero.gif" alt="ccmux full tour: dashboard with five parallel agent sessions, attach to Claude Code, then tour Conversations, Notes, Agents, Settings, Network." width="900" />

</div>

## 🚀 Install

```bash
curl -fsSL https://raw.githubusercontent.com/skzv/ccmux/main/scripts/install.sh | sh
ccmux setup
```

Drops `ccmux` + `ccmuxd` in `~/.local/bin`. `ccmux setup` finishes first-run setup for Tailscale, agent CLIs, and the background daemon.

Other paths:

- Homebrew (macOS, or Linuxbrew on Linux):

  ```bash
  brew trust --tap skzv/tap
  brew install skzv/tap/ccmux
  ```

  Homebrew 6 refuses formulae from third-party taps until you vouch for the tap, so `brew trust` comes first — without it the install stops with `Refusing to load formula skzv/tap/ccmux from untrusted tap skzv/tap`. Once per machine. (It's `skzv/tap`, not `skzv/homebrew-tap` — Homebrew drops the prefix.)
- From source: `git clone https://github.com/skzv/ccmux.git && cd ccmux && make setup`.

Works on macOS, Linux, and Windows via WSL2. Source builds require Go 1.26+.

---

## The loop

It's 11pm. The session you started this morning on your Mac is still running — your laptop's lid has been closed for hours, but the daemon held a `caffeinate` lock and Claude kept thinking.

Your phone vibrates: Claude is asking a question. You tap the notification, you're attached. You answer, hit `Ctrl-b d`, lock the phone.

Tomorrow morning on the train, you open your laptop, type `ccmux` — the same session is right there, exactly where you left it. **Three device transitions. Zero CLI commands.**

That's ccmux. The same session, the same TUI, on every device. No host config, no session-name memory, no `claude --resume`. Just press `Enter` on the row you want.

---

## 🎛️ One view. Every session, every project, every device.

<div align="center">
<img src="docs/vhs/out/cuj02_dashboard.gif" alt="ccmux dashboard showing parallel sessions color-coded by state (active / idle / needs_input), Devices panel listing every machine on the tailnet, and Claude's 5-hour usage panel." width="900" />
</div>

Color-coded by state — **active**, **idle**, **needs your input**. The Devices panel shows every other ccmux-running machine on your tailnet right next to it. The usage panel tallies Claude's 5-hour quota and per-agent prompt counts. `ccmux usage` prints the same 5-hour block, and the daemon's API serves it to phones as `claude_block`. Live updates as each session moves through states.

---

## 🔁 Same session. No commands in between.

The "start on Mac, continue on phone" loop, end to end:

<div align="center">

<img src="docs/vhs/out/cuj03_attach_detach.gif" alt="ccmux on desktop: select a session, press Enter to attach to Claude Code running inside tmux, then Ctrl-b d to detach and return to the dashboard." width="900" />

<em>your Mac — attach with <code>Enter</code>, detach with <code>Ctrl-b d</code></em>

<br/><br/>

<img src="docs/vhs/out/cuj08_phone.gif" alt="ccmux TUI running in a 430-pixel phone-width terminal — single-column dashboard layout, same keys as desktop, attaches over Mosh." width="240" />

<em>your phone — same TUI, narrower (Blink, Termius, or the Moshi app)</em>

</div>

tmux is the session store; ccmux is the lens. The phone-width layout collapses everything into a single scrollable column when ccmux runs in a narrow terminal. Mosh makes the connection survive cell→wifi roaming, lid-close, walking-out-of-range — so you can detach the phone on the train and reattach two stops later.

---

## 🆕 Spawn from any device.

<div align="center">
<img src="docs/vhs/out/cuj01_new_project.gif" alt="ccmux new project flow: open the Projects tab, press n, pick an agent (Claude / Codex / Antigravity / Cursor), submit, ccmux creates the directory and attaches you to the new session." width="900" />
</div>

Open the Projects tab, press `n`. Pick which device should host the new project — local, or any reachable peer running `ccmuxd` on your tailnet. The remote daemon creates the directory natively and starts the agent. ccmux SSH-attaches you in. You never typed `ssh`, never typed `mkdir`, never typed `tmux new-session`.

The new-project form also picks the agent (Claude, Codex, Cursor, and more) for this project — the choice sticks at `<project>/.ccmux/agent`.

---

## 💬 Every conversation. One tap.

<div align="center">
<img src="docs/vhs/out/cuj04_resume.gif" alt="ccmux Conversations screen showing past Claude / Codex / Antigravity threads sorted by recency. Selecting one and pressing Enter resumes the agent with the correct session ID." width="900" />
</div>

ccmux remembers every past Claude / Codex / Antigravity thread, sorted by recency. Press `2` for the Conversations screen, navigate, press `Enter`. The daemon resumes the agent with the correct session ID. You don't type `claude --resume <hash>` ever again.

Headless agent runs (`claude -p`, `codex exec`, SDK invocations) are filtered out by default so a scripted workflow doesn't drown the list — press `H` to toggle them back on.

---

## 🤖 Every agent. One workflow.

<div align="center">
<img src="docs/vhs/out/cuj05_pick_agent.gif" alt="ccmux new-project form: cycle Claude / Codex / Antigravity / Cursor with arrow keys, the agent picker writes the per-project choice into .ccmux/agent." width="900" />
</div>

Pick per project which AI runs it — ccmux works with [Claude Code](https://claude.ai/code), [Codex](https://github.com/openai/codex), [Antigravity CLI](https://antigravity.google/download), [Gemini CLI](https://geminicli.com/), [Cursor](https://cursor.com/cli), [pi](https://pi.dev), [Grok](https://x.ai/cli), [Muse Code](https://ccmux.ai/docs/muse-code/), and more, speaking each one's launch and resume dialect. The choice is sticky, stored at `<project>/.ccmux/agent`. The dashboard, daemon state-detection, and dispatch all follow per-project. Press `a` in the Projects tab to switch the selected project's agent (cycles claude → codex → antigravity → cursor → pi → grok).

Dashboard rows on non-default agents get a small `[codex]`, `[antigravity]`, `[cursor]`, `[pi]`, or `[grok]` tag so a single glance tells you what's running where.

---

### Gemini CLI

Gemini CLI and Antigravity CLI are separate agents in ccmux. Gemini remains
available to Gemini Code Assist Standard/Enterprise customers and paid API users;
see [Google’s transition announcement](https://developers.googleblog.com/an-important-update-transitioning-gemini-cli-to-antigravity-cli/).

Install with `npm install -g @google/gemini-cli`, sign in through `gemini`, then
run `ccmux new gemini-demo --agent gemini` or pick Gemini CLI in the project menu.
Existing `.ccmux/agent` files containing `gemini` launch Gemini again. Projects
explicitly set to `antigravity` continue to launch `agy`; use the Projects agent
picker to change them if needed.

ccmux reads Gemini’s JSON/JSONL history, previews, and token usage from
`~/.gemini/tmp/`. Resume uses `gemini --resume <session-id>` in the project directory
recorded by Gemini. If an old transcript has no recoverable project location,
open that project in Gemini CLI once to register it before resuming from ccmux.
Settings and authentication stay native: press `e` on the Gemini Agents tab to
edit `~/.gemini/settings.json`, and use `gemini` to sign in. An optional
command setting selects a specific installation independently of Antigravity:

```toml
[agents.gemini]
command = "/absolute/path/to/gemini"
```

### Muse Code

Install Meta's CLI with `brew install --cask muse-code`, then run `muse login`.
Start a fresh project with `ccmux new muse-demo --agent muse`, or select Muse Code
in the new-project form. Reopen a project to continue its latest session, or
choose an exact conversation in Conversations (`ccmux resume <id>` in the CLI).

Muse history, previews, search, message counts, and token usage come from native
session logs. Press `/` in Conversations to search project paths, previews, or IDs;
use `ccmux list-conversations --query "cache"` from the CLI. Child-agent usage is included once; unavailable cost is shown
explicitly. `ccmux usage --json` exposes the same recorded totals as the dashboard.
Deleting an inactive conversation removes its complete session and derived cache;
Muse's native locks protect active sessions and child agents.

Read the guide in [English](https://ccmux.ai/docs/muse-code/),
[中文](https://ccmux.ai/zh/docs/muse-code/), [Español](https://ccmux.ai/es/docs/muse-code/),
[日本語](https://ccmux.ai/ja/docs/muse-code/), [한국어](https://ccmux.ai/ko/docs/muse-code/),
[Français](https://ccmux.ai/fr/docs/muse-code/), [Deutsch](https://ccmux.ai/de/docs/muse-code/),
[Português](https://ccmux.ai/pt-br/docs/muse-code/), or [Русский](https://ccmux.ai/ru/docs/muse-code/).

## 📝 Project notes, terminal-native.

<div align="center">
<img src="docs/vhs/out/cuj06_notes.gif" alt="ccmux notes screen browsing markdown files in the project tree, showing a Glamour-rendered preview and a ripgrep search for refresh token." width="900" />
</div>

Per-project Notes tab — every `.md` file in the project, organized as a collapsible folder tree, with markdown rendered inline by [Glamour](https://github.com/charmbracelet/glamour). Folders open **collapsed** so a deep notes tree doesn't bury you: `→`/`l` expands a folder (or drills in), `←`/`h` collapses it (or jumps out to the parent). Want it all open? Launch with `ccmux --expand-notes` or set `[notes] expand_folders = true`. Ripgrep-backed `/` search matches literal text, ignoring case (also available without ripgrep). Plain markdown on disk is the source of truth. No sync service. No cloud. Press `e` to edit a note in `$EDITOR`; ccmux reads notes, writing them is the agent's job.

Notes follow you across devices: press `H` to toggle which machine you're viewing notes from — the local box or any reachable ccmuxd peer on your tailnet. The list, preview, and search all re-scope to the selected device (read-only for remote). Scriptable too: `ccmux notes list|read|search <project> [--host <name>]`.

---

## 🩺 Manage your agents.

<div align="center">
<img src="docs/vhs/out/cuj09_agents.gif" alt="ccmux Agents screen showing Claude, Codex, and Antigravity with install status, sign-in status, and per-agent config root path." width="900" />
</div>

One screen for "is my agent installed and signed in?" Per-agent CLI version, config root, login status, and a command palette to re-run setup or open the config directory.

If you've moved Claude Code with `CLAUDE_CONFIG_DIR` or Codex with `CODEX_HOME`, ccmux follows: conversation history, resume, delete, usage and the config tabs all read from there, and fall back to `~/.claude` and `~/.codex` when they're unset. `CURSOR_HOME` does the same for `~/.cursor`, though Cursor has no documented variable for that directory, so it only tells ccmux where yours lives. A leading `~` is expanded; a relative path is ignored.

launchd and systemd don't read your shell profile, so `ccmux daemon install` copies `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `CURSOR_HOME` and `ANTIGRAVITY_HOME` from your shell into the background service when they're set. Set one after installing? Run `ccmux daemon install` once more so the daemon sees it too.

---

## ⚙️ Setup is a flow, not a README.

<div align="center">
<img src="docs/vhs/out/cuj10_setup_doctor.gif" alt="ccmux setup wizard interactively checking and offering to install tmux, mosh, tailscale, claude, gh — then running ccmux doctor as a non-interactive verification pass." width="900" />
</div>

`ccmux setup` is the interactive wizard. It checks `tmux` / `mosh` / `tailscale` / `claude` / `gh` and offers to `brew install` whatever's missing. The first time you launch `ccmux` on an unconfigured machine it offers to run setup for you (decline once and it won't ask again; set `CCMUX_NO_SETUP_NUDGE=1` to always skip the prompt). For dotfiles / provisioning, `ccmux setup --yes` runs non-interactively — it takes the recommended answer at every prompt (install deps, generate the SSH key, install the daemon autostart) and skips the integrations that can't be scripted (Moshi pairing, Tailscale/`gh` browser auth). `ccmux doctor` is the non-interactive health check — perfect for scripting or when something stops working.

---

## 🔄 Updates are in-place.

<div align="center">
<img src="docs/vhs/out/cuj11_update.gif" alt="ccmux dashboard showing an update-available banner; running ccmux update pulls the latest tag, rebuilds, and reloads the daemon." width="900" />
</div>

Dashboard shows a banner when a new release lands. `ccmux update` git-pulls the checkout, rebuilds, reloads `ccmuxd`. Flags: `--dry-run`, `--skip-pull`, `--no-restart`. The Devices panel tags any tailnet peer running a behind-version of ccmuxd so you see at a glance which machines need an update.

---

## 📱 Mobile setup

The way to use ccmux on your phone today is the **[Moshi](https://getmoshi.app/) app**. Moshi holds a Mosh connection to your Mac alive through roaming and lid-close, raises a real push notification when an agent needs you, and shows a live picker of your sessions — tap one and you're attached to ccmux's TUI on your phone.

<div align="center">
<img src="docs/screenshots/moshi.png" alt="ccmux running inside the Moshi app on an iPhone: a live ccmux session, the status line reading 'reachable via Moshi', and Moshi's on-screen key bar (Ctrl / Esc / Tab) at the bottom." width="260" />
<br/>
<em>ccmux in the Moshi app — a live session on your phone, attached over Mosh</em>
</div>

```bash
ccmux moshi-setup
```

Installs [moshi-hook](https://getmoshi.app/) on the Mac, runs **Easy Pair** (a QR code appears in your terminal — scan it with the Moshi iOS app, done), and wires the Claude Code hooks that turn `needs_input` events into **categorized** push notifications (approval_required vs task_complete). Tap the notification, the Moshi app shows your live tmux session list, pick one, attach, answer, detach. No tokens to copy.

Plain BEL fallback works in any iOS terminal client (Blink Shell, Termius) — you lose the categories, that's it. For headless / scripted setups: `ccmux moshi-setup --token <token>` bypasses the QR flow.

> Building your own mobile client? `ccmuxd` exposes an HTTP API (list / attach over a WebSocket PTY / send-keys / events / notes / usage, plus a pairing + push flow) — see the [HTTP API reference](docs/02_Architecture/05_HTTP_API.md).

---

## 🛰️ Multi-machine (auto-discovered)

```bash
# On the always-on Mac Mini:
ccmux daemon install                       # ccmuxd survives reboot
# edit ~/.config/ccmux/config.toml: listen_tailnet = true

# On the laptop — nothing to do:
ccmux                                      # dashboard already lists the Mini
```

Every refresh, ccmux runs `tailscale status --json`, probes each online non-mobile peer for a `ccmuxd /v1/health`, and merges the responders into the host list. Install ccmux on a new device, start its daemon, and it shows up on every other device on your tailnet within seconds.

Peers with the same name stay separate. Device pickers and session confirmations include their addresses when names collide, so each action targets the selected machine.

The Devices panel on the Dashboard shows every device on your tailnet:

- 🟢 **peers running ccmuxd** — with their reported version + an "update available" tag whenever they lag this build
- ⚪ **peers NOT running ccmuxd** (Macs/Linux boxes you haven't installed on yet) — with a one-line "ccmux not installed" hint
- 📱 **phones / iPads** — with a "connect via Moshi app" hint (the iOS Moshi app is their picker; they don't run ccmux directly)

Attaching to an auto-discovered peer execs `ssh -t <host> -- tmux attach -t <name>` (cross-platform PATH prepend so Homebrew/Snap/Linuxbrew tmux is found). A host you've pinned with `ccmux host add <name> <address>` attaches with `mosh` instead — tolerates roaming and stalls (`--mosh=false` keeps it on plain ssh).

> Manually pinning a host with `ccmux host add` still works — useful for non-Tailscale hosts, or to force a specific port: `--port` is the remote ccmuxd port (default 7474), `--ssh-port` its sshd port (default 22), `--user` the SSH user (or write the address as `user@host`). Ports go in the flags, not the address. Discovered hosts and pinned hosts coexist on the dashboard without duplicates.

---

## ⚙️ Config

`~/.config/ccmux/config.toml` — the knobs that matter:

```toml
lang = "zh"                          # UI language: "en" | "zh"; empty = follow $LANG

[projects]
root = "~/Projects"                  # where ccmux looks for projects

[daemon]
poll_interval_seconds = 2
idle_seconds_for_needs_input = 3
listen_tailnet = false               # set true on your server-mode host
tailnet_port = 7474

[sleep]
mode = "safe"                        # "safe" | "dangerous" | "very_dangerous"
low_battery_cutoff = 20              # dangerous mode auto-downgrades below this

[notifications]
bell = true                          # ring local terminal BEL on needs_input
```

> **Notifications:** the bell rings whenever an agent finishes a turn and waits for input (`needs_input`) and `bell = true`, regardless of whether moshi-hook is paired. Typing into a prompt, resizing a pane or restarting the daemon doesn't ring it, and a restart (or `ccmux update`) doesn't forget which sessions you've already looked at or how many prompts each has had. The audible chime at your desk and the push on your phone are complementary, not duplicates. Set `bell = false` if you'd rather rely on phone pushes alone. An agent you start by hand in any tmux session (`claude` in a plain shell) is watched too, for as long as it runs. The exact rules are in the [HTTP API reference](docs/02_Architecture/05_HTTP_API.md) under "What counts as a turn".

> **Sleep-mode notes:**
>
> - `safe` — `caffeinate -s` on macOS (Apple's policy keeps it AC-only). `systemd-inhibit --what=sleep:idle` on Linux.
> - `dangerous` — `caffeinate -d -i -m -s` on macOS, works on battery too. Daemon polls battery once a minute and downgrades to `safe` when below `low_battery_cutoff` (so a forgotten laptop doesn't run flat).
> - `very_dangerous` — adds `sudo -n pmset -a disablesleep 1` (macOS) / `sudo -n systemctl mask sleep.target …` (Linux). Requires passwordless sudo for the specific command; silently degrades to `dangerous` if sudo prompts. Always reverted when ccmuxd exits cleanly.
>
> Example sudoers entry (run `sudo visudo -f /etc/sudoers.d/ccmux`):
>
> ```
> # macOS
> %admin ALL=(ALL) NOPASSWD: /usr/bin/pmset -a disablesleep *
> # Linux
> %sudo ALL=(ALL) NOPASSWD: /bin/systemctl mask *, /bin/systemctl unmask *
> ```

`projects.root` and `subscription.tier` are also editable inline from the Settings screen — `↑/↓` to move, `Enter` to edit, `e` to open `$EDITOR` for the prose-heavy fields. After editing, run `ccmux update` to reload the daemon with the new config.

Comment the file however you like. When ccmux saves it (a Settings row, `ccmux host add`, `ccmux language`), it only touches the values that changed, so your comments, blank lines and key order stay where you left them. A setting you left out of the file stays out until you change it; the only line a save adds on its own is `schema_version`, the first time. `ccmux host remove` takes the comment above that `[[host]]` with it. Same for `~/.codex/config.toml` when you flip YOLO or effort in the Codex tab.

> **Language / 语言:** the TUI follows `$LANG`/`$LC_ALL` by default (`zh*` → Simplified Chinese, anything else → English). Set `lang = "en"` or `"zh"` to override — from config.toml or the Settings screen, where the switch applies immediately. Untranslated strings fall back to English.

---

## ✨ Full feature list

<details>
<summary>Click to expand</summary>

### 🎛️ Session management

- Live dashboard of every agent session across every project, with state (active / idle / **needs_input**) and per-row agent tags
- One-key attach, kill, rename, **Quick Reply** (`i` / `ccmux send <session> <text...>`), and **per-session notification mute** (`m` / `ccmux mute <session> [--off]`, persisted via `@ccmux_muted`)
- **Live ANSI preview** (`p`) with 120-line scrollable scrollback (`Ctrl-u` / `Ctrl-d` / `PgUp` / `PgDn` / `G` / mouse wheel) — works seamlessly on both local and remote Tailscale sessions
- **Global `Ctrl-P` quick-jump / command palette** — fuzzy-jump straight to any session, project across hosts, or action (including live theme cycling) from any screen
- `/` filters the session list by name, project, host, or agent — Enter attaches to the highlighted match, `esc` clears. Same match from the CLI: `ccmux list --filter <text>`
- Two projects with the same folder name (`~/Projects/api` and `~/work/api`) get separate sessions. Whichever started first keeps `c-api`, the other gets `c-api-<tag>`, and ccmux matches each one to its project by directory
- Per-session "keep awake" pin — the daemon holds a sleep-prevention lock while any pinned or active session is alive
- **Three sleep-prevention modes** — `safe`, `dangerous`, `very_dangerous` (sudo-gated; system-wide override that survives lid-close)

### 🏗️ New projects & Git worktrees

- `ccmux new <name>` — creates the directory + starts the agent (`--agent`, else `agents.default` from config, else Claude). **No CLAUDE.md, no docs/ tree, no git init.** Bootstrapping is the agent's job. From a script (no terminal), `new`, `resume` and `shell` start the session and print `created <name>; attach with: ccmux attach <name>` instead of attaching.
- **Parallel Git worktrees (`w` / `ccmux worktree new|list|remove [--host <name>]`)** — press `w` on any local or remote Git project to list, attach, create, or remove linked worktrees under `<project>/.worktrees/<branch>` (automatically added to `.git/info/exclude` alongside `.ccmux/`), with `⎇ <branch>` badges on session rows.
- **Open a project = see its history.** Enter on a project lists running sessions _and_ past conversations.
- **Conversations list hides automation noise.** Headless `claude -p` / SDK runs and `codex exec` invocations are filtered by default. Press `H` to toggle. Antigravity transcripts are read natively from `~/.gemini/antigravity-cli/` (SQLite conversation summaries + `transcript.jsonl` / `transcript_full.jsonl` with real token usage).
- **Create on any device.** Press `n` in Projects, pick a host, the remote daemon does the work.
- **Every subdirectory of your projects root shows up** — no marker file required. `git · CLAUDE · docs/` tags tell you which dirs are real software projects vs scratch dirs.

### 🤝 Multi-agent

- Per-project agent stored in `<project>/.ccmux/agent` — sticky across sessions
- New-project form cycles Claude / Codex / Antigravity / Cursor / pi / Grok with `←/→`
- Press `a` in Projects to switch the selected project's agent
- Dashboard rows on non-default agents get a small `[codex]`, `[antigravity]`, `[cursor]`, `[pi]`, or `[grok]` tag
- Daemon state-detection (active / idle / needs_input) dispatches per agent for correct heuristics
- `ccmux doctor` enumerates installed agents; setup wizard points at the right install command for each
- Moshi push integration is currently Claude-only — Codex / Antigravity sessions get the audible terminal bell (still triggers a generic iOS push). Phase-2 work tracked in [`docs/01_Specs/02_Multi_Agent.md`](docs/01_Specs/02_Multi_Agent.md)

### 🔌 MCP server

- `ccmux-mcp` ships alongside ccmux in the same install — a Model Context Protocol server agents can plug into to see and act on every session
- Wire it into Claude Code with `ccmux mcp register` (or press `w` on the Agents → Claude tab; also offered by `ccmux setup`), or by hand: `claude mcp add --scope user ccmux -- ccmux-mcp`. `ccmux mcp unregister` takes it out again (`ccmux uninstall` does that for you). Other MCP-aware clients: point a stdio server at the `ccmux-mcp` binary
- Read-only by default: `list_sessions`, `read_pane`, `list_projects`, `list_conversations`, `read_conversation`, `list_worktrees`, `get_usage`, `list_machines`, `list_notes`, `read_note`, `search_notes`, `get_daemon_health`
- `--allow-mutate` exposes `spawn_session`, `spawn_bare_session`, `send_keys`, `kill_session`, `mute_session`, `set_project_agent`, `create_worktree`, `remove_worktree` — opt-in, hidden from `tools/list` until the flag is on
- `CCMUX_HOST=mini.tail-xxxxx.ts.net:7474 ccmux-mcp` points it at a tailnet peer's daemon — an agent on the laptop can drive sessions on the Mac mini
- Full spec: [`docs/01_Specs/04_MCP_Server.md`](docs/01_Specs/04_MCP_Server.md)

### 🤖 Claude Code config management

- Dedicated "Claude" screen for everything in `~/.claude/`
- Model picker (Opus 4.7 / Sonnet 4.6 / Haiku 4.5 / opusplan / custom) — global or per-project
- Reasoning-effort picker (`low` / `medium` / `high` / `xhigh` / `max`) + `alwaysThinkingEnabled` toggle. Writes `effortLevel` to `~/.claude/settings.json` so every new Claude Code session inherits your default. Also scriptable via `ccmux agents config [claude|codex|antigravity]` and `ccmux agents config set <agent> <key> <value>`
- Browse + create slash-command aliases, manage MCP servers, hooks, permission allowlists
- View & edit global and per-project `CLAUDE.md` from the TUI

### 📝 Notes, terminal-native

- Per-project Notes tab — every `.md` file in the project, as a collapsible folder tree, rendered by Glamour
- Folders open collapsed; `→`/`←` (or `l`/`h`) expand/collapse them — or open everything with `ccmux --expand-notes`
- Ripgrep-backed `/` search; plain markdown on disk is the source of truth (no required cloud)
- Browse, preview, edit-in-`$EDITOR` — ccmux reads your notes; writing them is the agent's job
- Cross-device: `H` toggles which device's notes you're viewing (local or any tailnet peer); also via `ccmux notes list|read|search --host <name>` and `ccmux notes new <project> <filename> [--title ...]` locally

### 📲 Mobile workflow (Moshi / iOS / Android)

- **Easy Pair via QR code** — `ccmux moshi-setup`; scan the QR code with the Moshi app, you're paired. No token paste.
- **Categorized push notifications** via `moshi-hook` plugging into Claude Code's hooks system (approval_required, task_complete)
- **In-app session picker** — the Moshi app lists every tmux session on the paired host
- **Auto-detection** — ccmuxd suppresses its BEL trigger when moshi-hook is paired so you don't get duplicate notifications

### 🌐 Local & remote modes

- **Local** — manages tmux sessions on this machine; prevents sleep while sessions are active
- **Server** — daemon binds an HTTP API to your Tailscale interface for remote ccmux clients
- **Mixed** — dashboard shows local + remote sessions, color-coded by origin
- Same from a shell: `ccmux list`, `new`, `attach`, `preview`, `send`, `mute`, `kill`, `rename`, `project set-agent`, and `worktree new|list|remove` all take `--host <name>` for any host you added with `ccmux host add` (or from the Network tab via `a` add / `x` remove / `P` pair QR / `D` daemon restart). `ccmux kill --host mini api` kills the mini's `api` session, not yours. Also: `ccmux config get|set|list` and `ccmux read-conversation <id>`

### 🩺 Setup, doctor, update

- `ccmux setup` — interactive wizard, checks every dep, offers `brew install` for missing pieces; `--yes` runs it non-interactively for scripts, and the first launch on a fresh machine offers to run it for you
- `ccmux doctor` — non-interactive health check (bins, agents, PATH, `gh`, Moshi, OSC 52 clipboard, theme config, and SSH hosts)
- `ccmux update` — pulls the git checkout, rebuilds, reloads ccmuxd
- `ccmux uninstall` — clean removal, never touches your projects; from Claude Code's config it only removes its own MCP entry

### 🎨 Quality of life

- **6 built-in themes** (`catppuccin-mocha`, `catppuccin-latte` light mode, `tokyo-night`, `dracula`, `nord`, `gruvbox`) — live hot-switching from Settings, `Ctrl-P`, or `ccmux config set theme <name>` (including Glamour markdown colors)
- `?` opens contextual key help on every screen
- Vim-style (`h/j/k/l`) and arrow keys both work
- Auto-switches to a curated narrow-terminal layout under 120 cols (phone mode) — reference detail is dropped so the essentials fit a phone screen
- Mouse support on by default (hold **Option (⌥)** while dragging to bypass tmux mouse reporting in iTerm2 / Terminal.app)
- **Cross-device clipboard via OSC 52** — selecting text inside a remote tmux pane lands on your _local_ clipboard. Works in iTerm2, Ghostty, WezTerm, Alacritty, kitty. Terminal.app does NOT support OSC 52 writes, so on the machine running tmux ccmux also hands your selection to pbcopy / wl-copy / xclip, but only when you made it there: with the Mac and your phone both attached, a phone copy never gets piped into the Mac's clipboard. `ccmux doctor` tells you exactly which side is missing.
- **No telemetry. Ever.**

</details>

---

## 📚 Tutorials

Six hands-on walkthroughs. Each is self-contained — pick whichever maps to what you're trying to do.

### 1. Your first project, end-to-end (≈3 min)

The core loop: create → talk to your agent → take notes.

```bash
ccmux new auth-redesign            # or: ccmux new auth-redesign --agent codex
```

That command does two things, and **only** two things:

1. Creates `~/Projects/auth-redesign/` — an empty directory.
2. Opens a tmux session named `c-auth-redesign` and starts your agent inside it (Claude by default).

ccmux does **not** scaffold the project — no `CLAUDE.md`, no `docs/` tree, no `git init`, no GitHub repo. Bootstrapping is the agent's job, done inside the session: run `/init` to have the agent write `CLAUDE.md`, `openspec` to set up specs, `git init` whenever you want version control. ccmux opens the door; what the project becomes is up to you and your agent.

To check on the session without joining the conversation: `ccmux list`. To attach: `ccmux attach auth-redesign` (any session name `ccmux list` prints works too). The session keeps running after you detach.

### 2. Juggling multiple agent sessions (≈2 min)

```bash
ccmux
```

The Dashboard shows all sessions, color-coded by state:

- **active** — the agent is generating output right now.
- **idle** — finished, no prompt visible.
- **needs_input** — the agent's input box is up and the pane has been quiet for ≥ 3 seconds. **This is the one to watch.**
- **error** — the agent exited (crashed or quit) and the pane dropped back to a shell. No bell, no push.

When a session transitions to `needs_input`, ccmuxd injects a terminal BEL. Any iOS terminal client that maps BEL→notification raises a push.

Useful keys on the Sessions screen:

- `Enter` — attach
- `/` — filter by name, project, host, or agent (Enter attaches to the match, `esc` clears)
- `x` — kill the highlighted session
- `R` — rename
- `?` — full keymap

### 3. Working from your phone (≈3 min, one-time setup)

See the [Mobile setup](#-mobile-setup) section above.

### 4. Configure ccmux (≈2 min)

See the [Config](#%EF%B8%8F-config) section above. `~/.config/ccmux/config.toml` has the full set of knobs.

### 5. Multi-machine: laptop + always-on Mac Mini (≈5 min)

See the [Multi-machine](#-multi-machine-auto-discovered) section above. Heavy users live in this flow: sessions on the Mini, clients on laptop/phone, no host config — auto-discovery handles it.

### 6. Maintenance (≈1 min)

```bash
ccmux doctor          # one-shot health check
ccmux update          # git pull + rebuild + reinstall + restart daemon
ccmux uninstall       # clean removal
```

`ccmux update` auto-detects your git checkout (defaults to `~/Projects/ccmux`). Flags: `--dry-run`, `--skip-pull`, `--no-restart`.

---

## Uninstall

```bash
ccmux uninstall            # interactive: shows what it'll do, asks y/N
ccmux uninstall --yes      # skip the prompt
ccmux uninstall --dry-run  # preview only
```

What gets removed:

- Running `ccmuxd` (SIGTERM)
- `~/.local/bin/ccmux`, `~/.local/bin/ccmuxd` and `~/.local/bin/ccmux-mcp`
- `~/.local/state/ccmux/` (socket, logs)
- `~/.local/share/ccmux/` (snapshots, daemon db)
- `~/.config/ccmux/` (unless `--keep-config`)
- The ccmux-styled tmux status bar on every `c-*` session (unless `--keep-chrome`)
- The `ccmux` MCP server entry in `~/.claude.json`, if you registered one (backed up to `~/.claude/backups/` first) — otherwise Claude Code keeps trying to start the deleted `ccmux-mcp`

What is **never** touched:

- Your project directories
- Notes under `<project>/docs/`
- `~/.claude/` (Claude Code state + moshi-hook entries), apart from that one MCP entry

To also remove `moshi-hook`: `brew services stop moshi-hook && brew uninstall moshi-hook && brew untap rjyo/moshi`.

---

## 🏛️ Architecture

```
        LAPTOP (client + local)                MINI (local + server)
   ┌─────────────────────────────┐         ┌──────────────────────────────┐
   │  ccmux TUI                  │ ──http──►  ccmuxd HTTP                 │
   │   ├─ local sessions ◄─unix──┤ tailnet │   ├─ sessions (mini-foo)     │
   │   │   • laptop-bar          │ ────────►   │   • mini-foo (active)    │
   │   │   • laptop-baz          │         │   │   • mini-cas (waiting 🔔)│
   │   └─ remote: mini           │         │   └─ caffeinate -s while active
   │      • mini-foo             │         │                              │
   │                             │         │ ccmuxd Unix socket           │
   │                             │         │  (for local TUI on mini)     │
   └─────────────────────────────┘         └──────────────────────────────┘
                                                       ▲
                                                       │ Mosh
                                                       │ (when phone connects)
                                              ┌────────┴──────────┐
                                              │  iPhone (Moshi /  │
                                              │  Blink / Termius) │
                                              └───────────────────┘
```

Full design: [`docs/02_Architecture/00_System_Design.md`](docs/02_Architecture/00_System_Design.md).
HTTP API (for integrators / mobile clients): [`docs/02_Architecture/05_HTTP_API.md`](docs/02_Architecture/05_HTTP_API.md).
TUI design system: [`docs/02_Architecture/04_TUI_Design_System.md`](docs/02_Architecture/04_TUI_Design_System.md).

---

## 🗺️ Roadmap

Phasing in [`ROADMAP.md`](ROADMAP.md). Headline:

- **v0.1** — TUI, sessions, notes, setup wizard, daemon, local + server + mixed modes, terminal-bell notifications, Homebrew tap
- **v0.2** — Snapshots, themes, command palette, tailnet web viewer for notes, cost tracking from Claude transcripts
- **v0.3** — Multi-select session ops, activity heatmap, daily-journal rollups, mDNS host discovery
- **Long term** — richer mobile clients on top of the [ccmuxd HTTP API](docs/02_Architecture/05_HTTP_API.md) — the surface the [Moshi](https://getmoshi.app/) app and other clients build on

Infrastructure follow-ups tracked in [`docs/01_Specs/03_Testing_And_CI.md`](docs/01_Specs/03_Testing_And_CI.md):

- 🔁 **CI integration** — GitHub Actions matrix (test + cross-compile + integration) so PRs can't merge with regressions
- 💪 **Stress testing** — `cmd/ccmux-stress/` harness for 20+ session loads, notification storms, 24h long-haul, with pprof + FD-leak detection
- 🐛 **Terminal crawling** — `cmd/ccmux-crawl/` monkey-tester + native fuzzers + `rapid` property tests to find the bugs no human would think to try

---

## Design principles

1. **Terminal-first, not terminal-only.** Must work in a Mosh pane on an iPhone.
2. **One source of truth: tmux.** ccmux is a view; tmux is the database.
3. **Plain markdown on disk** beats vendor lock-in. No required cloud, no required sync.
4. **Notifications by terminal bell.** Reuses what every iOS terminal client already supports.
5. **Setup is a flow, not a README.** First-run wizard installs what it can, instructs for what it can't.
6. **No telemetry. Ever.**

---

## Status

**Alpha.** Core flows (attach, new, kill, notes, daemon, Moshi) work end-to-end. Expect rough edges; file issues. Wait for v0.1 if you want it for real work.

---

## Built with

Standing on the shoulders of [Charm](https://charm.sh/):

- [Bubble Tea](https://github.com/charmbracelet/bubbletea) — the TUI framework
- [Lipgloss](https://github.com/charmbracelet/lipgloss) — styling
- [Bubbles](https://github.com/charmbracelet/bubbles) — list, viewport, textinput, spinner, help
- [Huh](https://github.com/charmbracelet/huh) — forms for the setup wizard
- [Glamour](https://github.com/charmbracelet/glamour) — markdown rendering

Plus [Cobra](https://cobra.dev/) for the CLI surface and [SQLite](https://gitlab.com/cznic/sqlite) for daemon state.

---

## Contributing

Issues and PRs welcome. See `CONTRIBUTING.md` (TBD). The short version:

- Code style: `gofmt`, `go vet`, `staticcheck`
- Tests: `make test` (unit) and `make test-e2e` (integration — requires `tmux`)
- Bug reports: include `ccmux doctor` output
- Feature requests: read `docs/01_Specs/01_Feature_Catalog.md` first

---

## License

[FSL-1.1-MIT](LICENSE) — Functional Source License with MIT future grant.

In plain English: you can use, modify, and redistribute ccmux freely for any purpose **except** offering it (or a substantially-similar feature set) as a competing commercial product or managed service. Two years after each release, that version automatically relicenses to plain MIT.

If you want to commercialize a derivative work sooner, get in touch.

---

## Acknowledgements

The workflow this tool wraps was developed in public by the AI-first software engineering community over 2024–2026. Particular thanks to:

- Charm for the best TUI stack in any language
- The Tailscale and Mosh teams for the connectivity layers
- Anthropic for shipping Claude Code
- The Blink Shell and Moshi maintainers for making mobile terminals actually good

## Languages and contributions

The TUI supports English, Simplified Chinese, Spanish, Japanese, Korean, French, German, Brazilian Portuguese, and Russian. Change the language immediately in Settings, or save a preference from the shell:

```sh
ccmux language       # list codes and native language names
ccmux language ru    # save Russian; reopen the TUI to apply
ccmux contribute    # contribution and issue links
```

With no configured language, ccmux follows `LC_ALL`, then `LANG`, falling back to English. Website language choices are available in the top toolbar at [ccmux.ai](https://ccmux.ai).

Found a bug or wording that could be clearer? [Report it or submit a pull request](CONTRIBUTING.md). Translation improvements from native speakers are welcome.
