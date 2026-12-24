# Plan: other AI accounts as terminals in Cage

Status: Phase 0 is done for Codex: the manual recipe, offline checks, and a real-account check (2026-12-23, direct exit). Gemini is postponed. Phase 1, the `cage-agent` helper, is done (2026-12-24), including real-account checks. Phase 2, the menu items, is written and passes its automated tests (2026-12-24); it also works in a real build with a real account (`other-agents.md`, test 12). Progress and what's still needed: `other-agents.md`, "Test results". Last revised 2026-12-24 against `direct` @ `0df5bbe9`. Work happens on branch `direct-vendors`.

## 1. Goal

The workbench's **New terminal** menu for a project currently offers two items:

```
[>_] 普通终端      (normal terminal)
[🤖] Claude 终端    (Claude terminal)
```

This plan adds **one item per signed-in account of another vendor's agent CLI**. The menu only lists an account whose credentials currently check out:

```
[>_] 普通终端
[🤖] Claude 终端
[🤖] Codex · work
[🤖] Codex · personal
[🤖] Gemini · main
```

Clicking an item opens a terminal in that project, running that vendor's official CLI as that account. Terminals from different vendors can run side by side on the same project.

### What "native" means here

This follows upstream's own rule for Claude (`docs/guide/accounts.md`): *run the vendor's official CLI and let it own its login. Never extract subscription tokens or proxy model requests through Cage.*

- **Logging in:** the vendor CLI's own flow runs inside the VM (`codex login` opening the Cage browser, Gemini's Google OAuth, and so on), through the selected exit node.
- **Credentials:** they stay in the CLI's own files in the VM, in one folder per account. Cage sees only public status: provider, account name, and whether the account is signed in.
- **Token login is in scope (built in Phase 1).** A CLI's *own* key or token login, such as `codex login --with-api-key` or Gemini's `GEMINI_API_KEY`, is still native, because the CLI stores the credential in the account's home. `cage-agent login <provider> <name> --token` pipes the key from the terminal into the CLI on stdin and never stores it itself. Each provider entry gets an optional `token_login` field (Codex: `["login", "--with-api-key"]`). This is also the login the offline tests use (§12).
- **Out of scope:**
  - API-key gateways and CLIProxy-style token bridges, where Cage would hold the key or proxy requests;
  - pointing Claude Code at another backend (`ccs` already does that);
  - quota display, auto-scheduling, cross-account handoff, phone sessions and token statistics for other vendors.

## 2. Survey: what exists and where the hook points are

| Area | Finding | Implication |
|---|---|---|
| **Network** | Mihomo rules are `IN-USER,…` then `MATCH,REJECT` (`managedproxy/store.go:495`). There is no domain allowlist. | OpenAI and Google endpoints already work through the selected or direct node. **No change.** |
| **Installing tools** | `guest-tools.sh` manages `gh`, `code-server`, `mise`, `claude`. Node, npm and `mise` are present in the VM. | Install vendor CLIs with `npm install --global`. No change to `guest-tools.sh`. |
| **Terminal menu (UI)** | `ui/src/terminal-menu.jsx` (138 lines) renders the two `menuitem` buttons and calls `onSelect(kind, accountId, autoHandoff)`. | Add one line that renders a new component listing the agent items. |
| **Terminal creation (UI)** | `ui/src/main.jsx:708` `createTerminal(path, kind, accountId, autoHandoff)` POSTs `/api/terminals`. `:802` wires `onSelect` to it. | Pass a 5th argument, `agentId`, and spread `agent_account_id` into the request. That changes about 2 lines. |
| **Terminal creation (backend)** | `terminal_service.go:30` `terminalRequest`. `:396` accepts the kinds `shell`, `claude`, `claude-login`. `:427` builds `script := terminalScript(...)`. `:738` `terminalScript` gives `shell` a plain `bash -l`. | **Keep the kind as `shell`.** Add a field `AgentAccountID` and, after `:427`, swap the script for the agent launcher. Shell terminals already handle project access, the terminal limit, VM readiness and the lock state. |
| **Routes** | `server.go:434` registers `/api/claude-accounts`, and `:556–565` registers `/api/terminals`. | Add one line: `GET /api/agent-accounts`. |
| **Guest helper pattern** | `desktop_codex.go:27` installs a helper script in the VM with a sha256 check and runs it over the shared control session. | Use the same pattern for the new `cage-agent` helper. |
| **Claude account system** | `claude_accounts*.go`, `host_cli_accounts.go`, `code_terminal_login.go`, and the guest script `internal/cage/claude-account.py` (2.8k lines). | **Untouched.** It's Claude-specific all the way down, so the new feature is parallel to it, not a generalisation of it. |
| **Login link capture** | `terminal_login_link.go:claudeAuthorizationURL` only allows Claude/Anthropic OAuth URLs. | Other CLIs use device-code or paste-code flows. The user opens the printed URL in the Cage browser. **No change.** |
| **Host-side Codex code** | `codex_conversation.go`, `codex_channel.go` drive a Codex installed on the **host** as a plugin bridge. | Unrelated. Avoid name collisions (`agent*` prefix, not `codex*`). |

## 3. Design

### 3.1 The VM is the source of truth

Each agent account is a folder in the VM: `~/.cage-agents/<provider>/<name>/`. That folder is the CLI's config home, and it also holds a tiny `cage-agent.json` with `{label, created}`. There is **no host-side registry file**. This has three benefits:

- The same accounts work from the menu, from a plain terminal in the VM, and from `cage run` on the host.
- Nothing has to stay in sync between host and VM. Removing the folder removes the account.
- Credentials and account state live together on the VM disk, so they're backed up and restored together.

### 3.2 `cage-agent` helper (new file, installed in the VM)

`internal/workbench/agent-accounts.py` is embedded with `//go:embed` in `agent_accounts.go`. The host installs it at `~/.local/bin/cage-agent`, with a sha256-checked bootstrap like the one in `desktop_codex.go`, whenever the VM's copy differs.

It holds a **provider table**, `PROVIDERS`, so adding a vendor means adding one entry: its binary, the variable that sets its config home, its login and status commands, its npm package, and any config it needs. Codex is the only entry so far. What a Gemini entry needs is in §9, row 5: `GEMINI_CLI_HOME`, two extra variables, and a file check instead of a status command.

Commands:

| Command | Behaviour |
|---|---|
| `cage-agent list --json` | For each account folder, runs the provider's status command with the home env set, with a short timeout. Prints `[{id, provider, provider_name, name, label, ready}]`. `id` is `<provider>/<name>`. It never prints credentials or CLI output. |
| `cage-agent login <provider> <name> [--label L] [--device \| --token]` | Creates the folder (mode 700), installs the CLI if it's missing, and runs the login command interactively. It's run from a normal terminal; nothing in the workbench UI starts it. |
| `cage-agent run <provider>/<name> [args…]` | Checks the account exists, then `exec`s the CLI with only the home env added. It's used by the menu item and by people typing in a plain terminal. |
| `cage-agent remove <provider>/<name>` | Asks for confirmation, then deletes the folder. |

Names use `[a-z0-9][a-z0-9_-]{0,31}`, and provider keys come only from the table, so ids are safe to use as paths and in shell commands.

### 3.3 Backend (new file `internal/workbench/agent_accounts.go`)

- **`GET /api/agent-accounts`** sends the helper over the shared control session, installs it if the VM's copy differs, and runs `cage-agent list --json`, all in one call. It returns **only `ready` accounts**, and `[]` when the VM isn't running. There's no cache: a listing takes about 0.05 s (§9, row 6).
- **`agentTerminalScript(input, workspace, shell)`:**
  - Returns the ordinary shell script unchanged when there's no `agent_account_id`.
  - Otherwise rejects the request unless `input.Kind == "shell"` and the id was `ready` in the last listing.
  - Runs `cage-agent run <id>` in a login shell in the project folder, then the ordinary shell script. So when the agent exits, the user lands in the same shell a normal terminal gives, except that the account's home variable (`CODEX_HOME`) stays set. A plain `codex resume <id>`, which Codex suggests on exit, then works on that account.
- **Tab name:** the tab is called "Codex · work" instead of "终端 N", and shows the robot icon the menu uses.

### 3.4 UI (new file `ui/src/agent-terminal-items.jsx`)

- `<AgentTerminalItems disabled onSelect />` fetches `/agent-accounts` when it mounts, which is when the menu opens.
- It renders one `role="menuitem"` button per ready account: `<AgentIcon/> {provider_name} · {label}`.
- Clicking one creates a `shell` terminal with `agent_account_id` set.
- It renders nothing while loading, on error, or when the list is empty, so the menu looks exactly as it does today.
- The `ArrowUp`/`ArrowDown` keyboard handling in `terminal-menu.jsx` already queries all `button:not(:disabled)`, so the new items are keyboard-reachable for free.
- It adds no translatable strings: the labels are the vendor names and the user's own labels. So none of the 15 `locales/*.json` files change.

### 3.5 Signing in an account

There's no login UI. Open **普通终端** in any project and run:

```sh
cage-agent login codex work     # runs `codex login`; the sign-in page opens in the Cage browser
```

`codex login` calls `xdg-open`, which Cage routes to its browser (`internal/cage/guest-open.sh`, `/new`). That's a **normal tab in the shared browser profile**, not the private login context Claude's account manager gets through `/login-open`. So the vendor's web session persists, and signing in a second account of the same vendor may reuse the first. The MVP tells the user to sign out in the browser between accounts. Phase 3 could route agent logins through the private login context too, matching Claude.

Then reopen the **New terminal** menu, and **Codex · work** appears. A later phase could add a "Sign in to another AI account…" item to the menu (see §5, Phase 3), but the MVP doesn't need it.

## 4. Upstream footprint

| File | Change | Lines |
|---|---|---|
| `internal/workbench/terminal_service.go` | Fields `AgentAccountID` and `agentTitle` in `terminalRequest` | +2 |
| `internal/workbench/terminal_service.go` | `startReplacing`: use `agentTitle` as the tab name when set | +2 |
| `internal/workbench/terminal_service.go` | `createTerminalLocked`: pass `script` through `s.agentTerminalScript` right after `terminalScript(...)` | +3 |
| `internal/workbench/terminal_service.go`, `terminal_session.go` | The session keeps `agentAccountID`, and `summary` reports it as `agent_account_id` | +3 |
| `ui/src/workspace-tabs.jsx` | `TabIcon` gets `agent` for tabs with an `agent_account_id` | 1 changed |
| `internal/workbench/server.go` | `agentAccounts` field in `Server`; `GET /api/agent-accounts` route | +2 |
| `ui/src/terminal-menu.jsx` | Import, plus one `<AgentTerminalItems … />` after the Claude button | +2 |
| `ui/src/main.jsx` | `createTerminal` and `onSelect` take `agentId`; the request includes `agent_account_id` | +1, 2 changed |

**New files:** `agent_accounts.go`, `agent_accounts_test.go`, `agent-accounts.py`, `agent-accounts.test.py`, `ui/src/agent-terminal-items.jsx`, `ui/scripts/agent-terminal-items-smoke.mjs`.

That's **15 added and 3 changed lines in 6 upstream files.** The UI edits break the current fork rule ("never edit `ui/src/**`"), so this lives outside the four-commit `direct` branch (§6).

## 5. Phases

1. **Phase 0: docs only, no code.** Document the manual recipe (`docs/fork/other-agents.md`): `npm i -g @openai/codex`, then `CODEX_HOME=~/.cage-agents/codex/work codex login`. This validates the login flows through the exit node and the Cage browser before anything is built. **Done for Codex (2026-12-23)**, including a real-account session over the direct exit. The Gemini checks are postponed (`other-agents.md`, "Test results").
2. **Phase 1: the helper alone.** Ship `cage-agent` with Codex only. It's usable from any plain terminal (`cage-agent run codex/work`) and from the host (`cage run --tty cage-agent run codex/work`). It changes **no upstream lines**. The helper is copied into `~/.local/bin` by hand (`other-agents.md`), and Phase 2 installs it from the first `/api/agent-accounts` call. **Done (2026-12-24)**, including a real sign-in and a session started from the Mac.
3. **Phase 2: menu items.** Add the backend route, the terminal hook and the UI component. This is the feature the user asked for. **Written and tested automatically (2026-12-24)**; the real-build check is `other-agents.md`, test 12.
4. **Phase 3 (optional):**
   - a "Sign in to another AI account…" menu item that opens a normal terminal pre-filled with `cage-agent login`;
   - opening agent logins in the browser's private login context, as Claude's are, so multiple accounts of one vendor don't share a web session. Less urgent since the real-account test (2026-12-23): `codex login` didn't leave chatgpt.com signed in. Mechanism (traced 2026-11-28):
     - `cage-agent login` runs the CLI with `CAGE_CLAUDE_LOGIN=<id>` set. `cage-open` then sends the URL to `/login-open` instead of `/new` (`internal/cage/guest-open.sh:3,62`).
     - `/login-open` opens a private context unless the user turned off private Claude logins (`/etc/claude-cage/login-browser-mode`).
     - Afterwards, `cage-open --finish-login` disposes of the context.
     - **But `loginBrowser.open` only accepts official Claude hosts and Google/WorkOS OAuth URLs** (`internal/cage/browser-login.mjs:3,88-89`). So Gemini's Google login should work with no upstream change (to verify), while Codex needs OpenAI's auth host added to that allowlist. That's a 1-line upstream edit, but in a security-relevant check, so list it in AGENTS.md's upstream-files table;
   - a Gemini row;
   - per-account exit node by reusing `routeAccountCommand` / `account-network.sh`, if it generalises (§9).

## 6. Where the code lives

**Decided: branch `direct-vendors`.** It's `direct` plus a few contained commits, each on one topic, and it's rebased onto `direct` (never merged). The branch rules and commit list live in the untracked `AGENTS.md`. `direct` itself stays at four commits. Conflict risk is low: the hooks sit next to stable lines (`terminalRequest`, the `script :=` line, route registration, and the menu's button list).

Alternatives considered:

- **Upstream PR.** The design is provider-generic and adds nothing Claude-specific, so it could still be offered upstream later. Upstream would want their own UI polish and translations.
- **A fifth commit on `direct`.** Rejected: it would break `direct`'s no-UI rule.

If this branch gets releases, copy the release workflow for `direct-vendors` and tag releases `vX.Y.Z-vendors`. Leave `direct`'s `fork-release.yml` unchanged.

## 7. Several vendors on one project

**Supported by design.** Each menu item opens its own terminal in the same project folder. The shared folder and project grant are the same ones a normal terminal uses. In the VM, a Claude terminal, a Codex terminal and a Gemini terminal see the same files at the same path. Their instruction files don't collide: `CLAUDE.md`, `AGENTS.md` and `GEMINI.md` are separate. Their credentials and configs don't collide either: `~/.claude*` and `~/.cage-agents/<provider>/<name>` are separate.

**Not handled, on purpose:**

- **Edit conflicts.** Two agents editing the same file overwrite each other silently. Claude terminals have the same problem today. Document the remedy, which is one git worktree per agent or splitting the work, rather than building locks.
- **Terminal limit.** Agent terminals count towards `TERMINAL_LIMIT`, like any shell. The menu already disables items at the limit.
- **Session list.** Agent terminals behave like normal terminals: they're not in the Cage session list, can't be resumed by Cage after closing, aren't on the phone, and don't count in token statistics. The vendor CLI's own resume feature still works.

## 8. Settings shared between accounts

### 8.1 What Cage does today for Claude accounts

Verified in `internal/cage/claude-account.py` and `docs/guide/accounts.md` ("共享技能、插件、钩子和记忆").

**Layout:** all accounts run as one Linux user in the VM. The default account uses `~/.claude`. Each added account has its own `CLAUDE_CONFIG_DIR`, `~/.local/share/cage/claude-accounts/<id>/config`. At launch Cage removes API-key and other-provider variables from the environment (`ANTHROPIC_API_KEY`, `ANTHROPIC_BASE_URL`, `CLAUDE_CODE_USE_BEDROCK`/`VERTEX`, …), so an account can't be silently switched to another backend.

**Kept per account:**

- credentials, identity and organisation;
- settings pushed from Claude.ai, and skills or plugins synced from Claude.ai;
- session history, input history, todos and shell snapshots;
- OAuth logins for MCP servers;
- private plugin marketplaces (ones that need credentials).

**Shared on purpose.** The default `~/.claude` is the source:

| Item | Mechanism | Direction |
|---|---|---|
| Skills, `CLAUDE.md` / `AGENTS.md`, commands, rules, agent definitions, agent memory | Linked into each account folder | One copy. If the CLI replaces a link with a real file, Cage merges the edit back into the shared copy |
| Plugins and marketplaces | One shared cache; installed lists synced | **Both ways**: install or uninstall anywhere and it reaches every account |
| User-level MCP servers (`~/.claude.json`), **including static `env` values and `headers`** | Copied into accounts that don't have a server with that name | Shared to accounts only; removal withdraws the copies |
| `settings.json` keys in `SHARED_SETTINGS` (`claude-account.py:489`): `model`, `permissions`, `hooks`, `theme`, `effortLevel`, `language`, `outputStyle`, `autoMemoryEnabled`, … | Added only where the account has no value of its own; backup taken first | Shared to accounts only. The account's own value wins; hooks *add* to the account's hooks |
| Project auto-memory | Merged (`MEMORY.md` line by line; differing notes both kept) | Both ways |

Two consequences matter for this plan:

1. **Separate folders aren't a security boundary.** Every account, and every other process in the VM, is the same Unix user. A Claude process, or a Codex process from this plan, can read any account's credential file.
2. **Sharing links accounts.** Shared instructions, skills and plugins go out with every account's requests, so a vendor can tell that the accounts belong to one person. Upstream's docs say this themselves.

### 8.2 The three choices

| | **A. Change Claude's sharing** | **B. Share within a vendor only** (Codex accounts share Codex config; Gemini accounts share Gemini config) | **C. Share across all agents** (one set of instructions, skills and MCP servers for Claude, Codex and Gemini) |
|---|---|---|---|
| **What it means** | Make Claude accounts isolated, or make the sharing opt-in | Mirror Cage's Claude behaviour for each new vendor: link global instructions and skills, sync MCP servers and selected config keys between accounts of the same vendor | A Cage-owned shared layer that every vendor's accounts read from |
| **Pros** | No plugin spill between accounts. Less account linkage. A cleaner base for one Linux user per account | Consistent with how Claude accounts already feel. Write `~/.codex/AGENTS.md` once and every Codex account uses it. MCP servers are set up once per vendor | One place for personal instructions and tools. Easy to switch vendors on the same task |
| **Cons** | It's upstream behaviour: needs an upstream change or a large fork patch. It removes a convenience users rely on. It's unrelated to multi-vendor support | Sync logic has to be written **per vendor**: most of `claude-account.py`'s 2.8k lines are exactly this. Same account-linkage risk as Claude. Secrets in shared MCP config (`env`, `headers`, `config.toml`) spread to every account. Shared folders must be readable by several Unix users, which conflicts with a Linux user per account | Formats differ: `CLAUDE.md` / `AGENTS.md` / `GEMINI.md`, JSON vs TOML MCP config, different skill and hook formats, so it needs a translation layer. Vendor-specific settings (a Claude hook, a Codex sandbox flag) break or misbehave in other CLIs. Secrets in shared MCP config reach *other vendors'* processes. Largest code and test surface |
| **Effort** | Large, outside this plan | Medium to large per vendor | Large, plus ongoing upkeep as each CLI changes its format |

### 8.3 Recommendation

1. **Claude: leave Cage's sharing as it is (rejecting A).** It's deliberate upstream design, well documented, and has conflict handling and backups. Changing it is out of scope here. If isolation between Claude accounts matters later, propose an upstream opt-out ("don't share with this account") rather than patching it in the fork.
2. **Other vendors in the MVP: share nothing (neither B nor C).** Each agent account's home folder is fully separate: credentials, config, instructions, skills and MCP servers. Reasons:
   - It's the safe default for secrets: no MCP `env` or `headers` copied between accounts or vendors.
   - It doesn't link accounts within a vendor.
   - It costs zero code.
   - It keeps the per-account Linux user from `PLAN-greenfield-direct.md` §6 possible.
3. **Most of what people want shared is already shared through the project.** Project files are common to every terminal on that project: `CLAUDE.md`, `AGENTS.md`, `GEMINI.md`, `.mcp.json`, project skills. Personal, project-independent instructions are the main thing lost, and §8.4 covers them.
4. **Later, B-lite as an opt-in, per vendor.** Add `cage-agent share <provider> instructions`, which **links one file**, the vendor's global instruction file, from a per-vendor shared folder into each account that opts in.
   - It never copies or merges, and never shares MCP or config files, so there's no secret spread and no sync engine.
   - Each account card or listing says when it's sharing, because it links accounts.
5. **C: don't build a shared layer.** If someone wants one set of personal instructions for every vendor, document a manual symlink, e.g. `~/.codex/AGENTS.md → ~/.claude/CLAUDE.md`. That way they choose it knowingly, and Cage doesn't have to keep up with every vendor's file formats.

### 8.4 Effect on the rest of this plan

- `cage-agent login` creates the account folder with mode 700 and copies nothing into it.
- The helper never reads or writes `~/.claude*`. Claude's sharing stays exactly as upstream ships it.
- Documented limitation until per-account Linux users exist: all agent accounts and Claude accounts are the same Unix user, so **any agent can read any other account's credentials**. Agents you don't trust with your other vendors' logins shouldn't run in the same VM.

## 9. Open questions to verify in the VM before coding

Verify each against the current CLI release. Don't rely on memory.

**Checked 2026-11-28** inside a Cage VM (Debian 13 arm64) with `codex-cli 0.172.0` and `gemini 0.71.1`, without signing in. The results are in the **Finding** column. The real-account session (2026-12-23) is added to rows 3 and 7; `other-agents.md` has the full checklist.

| # | Question | Why it matters | Finding |
|---|---|---|---|
| 1 | Codex: is `CODEX_HOME` honoured for `auth.json` and `config.toml`? Does `codex login --device-auth` exist? What do `codex login status` exit codes mean? | These are the Codex row's `home_env`, `login` and `status` values. | ✅ `CODEX_HOME` is honoured. `codex login --device-auth` exists. `codex login status` prints "Not logged in" and exits 1 when signed out. Some ChatGPT workspaces may refuse device login (the binary has a `NOT_CONFIGURED_FOR_WORKSPACE` error); this doesn't matter, because **plain `codex login` is the default**: its page opens in the Cage browser by itself (confirmed in Cage), the same browser flow Claude's account manager uses. Device login is only the fallback. Codex also refuses to create its helper binaries when `CODEX_HOME` is under `/tmp`, which doesn't affect `~/.cage-agents`. |
| 2 | Codex: does it default to the OS keyring (`cli_auth_credentials_store`)? If so, have `cage-agent login` write `cli_auth_credentials_store = "file"` into each account's `config.toml`. | Otherwise accounts could share one keyring slot. | Partly checked. `cli_auth_credentials_store = "file"` is supported; the default wasn't confirmed. **Decision:** always write it into each account's `config.toml`. |
| 3 | Codex: if the same account runs in two terminals, does a token refresh race on `auth.json`? | If it does, `cage-agent run` takes a per-account lock and the menu greys out an account that's already running. | **Yes, it races** (offline, `LCO-tools/mock-openai`, 3 of 3 runs): two processes on one expired login both refresh with the same token. With single-use rotation the login survives: the winner's tokens are kept. If OpenAI revokes the token family on reuse, which is unknown, the account would be signed out about an hour later. **Decision for now:** allow the same account in several terminals, and don't add a lock (it couldn't cover only the refresh moment). Revisit if the real-account check shows sign-outs. **Real account (2026-12-23):** no sign-out with two terminals on one account after 70+ minutes, prompted together; whether both actually refreshed then wasn't confirmed. The decision stands. |
| 4 | Codex: does its Linux sandbox (Landlock/seccomp) work in the Debian 13 VM? | If not, decide whether `run` passes a sandbox flag. The VM is already the isolation layer. | ✅ Yes (2026-11-29): `--sandbox workspace-write` ran a real command in the Cage VM, driven offline by `LCO-tools/mock-openai`. |
| 5 | Gemini CLI: is there a per-profile home env (e.g. `GEMINI_CLI_HOME`)? If not, the fallback is `HOME=<account dir>` for the process only. Is there a cheap status check? Does `NO_BROWSER=true` give a paste-code login? | Decides whether the Gemini row is possible, and what it looks like. | ✅ `GEMINI_CLI_HOME` replaces the home directory, so files go to `$GEMINI_CLI_HOME/.gemini/` (`oauth_creds.json`). `NO_BROWSER=true` gives a paste-code login. `GEMINI_FORCE_FILE_STORAGE=true` avoids the native keychain. ❌ There's no status command. **Decision:** `ready` means `oauth_creds.json` exists. The helper tests only that the file exists and never reads it. |
| 5b | Is `codex login status` a reliable "ready" check? | It decides which accounts the menu lists. | **No** (offline test): after a refused refresh, Codex tells the user to sign in again, but `login status` still says "Logged in using ChatGPT", because it only reads `auth.json`. A dead login can therefore appear in the menu. The terminal still opens, and Codex itself asks for a new sign-in, and it's noted in the docs. A stricter check would need to read the token's expiry from `auth.json`, which bends the "never read credentials" rule. **Decided (2026-12-24):** accept this; the menu uses `login status` only, and Cage never reads `auth.json`. |
| 6 | Cost of `cage-agent list`: it runs N status commands per menu open. Do they make network calls, and how slow are they? | If they're slow, check status only at login and on a timer, and have the menu read the cached result. | ✅ Cheap (2026-12-24, `codex-cli 0.180.0`): `codex login status` took about 0.03 s and works with the network blocked; `cage-agent list --json` took about 0.05 s for two accounts. The menu can check each time it opens. Gemini's check is a file test. |
| 7 | Exit policy: are Cage's exit-country checks (`internal/exitpolicy`) based on Anthropic's list? OpenAI's and Google's supported regions differ. | Document that a passing Cage check doesn't guarantee another vendor accepts the region. Don't change the policy code. | Open. Documented as a caveat in `other-agents.md`. OpenAI accepted the direct exit in the real-account test (2026-12-23); proxy nodes are untested. |
| 8 | Does `routeAccountCommand` (per-account node) work for a non-Claude process with only new code? | Only needed for Phase 3. | Open (Phase 3). |

## 10. Risks and guard rails

- **ToS and region.** Each vendor has its own regional and multi-account rules. Don't build automatic rotation across vendor accounts. Add a line to the docs.
- **Fingerprinting.** Agent accounts share no config with each other or with Claude. Each home folder is fully separate.
- **Secrets.** Neither the host nor the helper reads credential files. `list` reports only the status command's exit code, and nothing logs CLI output.
- **Injection.** Ids come from the helper's validated listing. The backend re-validates the format, and checks the id was in the last ready list, before putting it into the shell script with `shellescape.Quote`.
- **Fail-closed.** Agent terminals are shell terminals, so they inherit the VM-ready and busy checks and the egress gate. When the network is closed, the CLI simply can't connect, the same as everything else in the VM.
- **Rebase cost.** About 18 lines in 6 files. If upstream later adds its own multi-agent terminals, drop this feature rather than merge the two.

## 11. Verification plan (for when code is written)

- **Go tests (`agent_accounts_test.go`):**
  - the route returns only ready accounts, and `[]` when the VM is stopped;
  - `agentTerminalScript` rejects bad or unknown ids and kinds other than `shell`;
  - the script quotes the id;
  - upstream's `terminal_service_test.go` passes unmodified.
- **Python tests (`agent-accounts.test.py`):** use fake `codex` binaries, like `claude-account.test.py` does. Check that the home env is set, `list` never prints credentials, and names are validated.
- **UI test:** the menu is unchanged with zero accounts, and shows N items with N ready accounts.
- **Offline end-to-end with the real Codex CLI:** `cage-agent login codex <name> --token` and `cage-agent run` against `LCO-tools/mock-openai` (§12): an account made with a fake key appears in `list --json`, a turn runs, and a dead synthetic login (§9 row 5b) behaves as decided.
- **Manual test in an arm64 build:**
  - `cage-agent login codex work` and `cage-agent login codex personal`;
  - both appear in the menu;
  - open Claude, Codex·work and Codex·personal terminals on one project at the same time;
  - check the exit IP inside each matches the selected node;
  - sign out one account and check it disappears from the menu at the next refresh.

## 12. Testing without real accounts

Probed 2026-11-29 inside the Cage VM with `codex-cli 0.172.0`. All network traffic was blocked: `HTTPS_PROXY` pointed at a closed port, plus the overrides below. The probe server was a throwaway stub in the session scratchpad; nothing is committed.

### What works offline

| Step | Offline? | How |
|---|---|---|
| **Token login** (`codex login --with-api-key`) | ✅ | Pipe any key in. `codex login status` reports "API key configured" |
| **A "signed-in with ChatGPT" account**, for status, menu listing and isolation tests | ✅ | Write a synthetic `auth.json` (`tokens.id_token` is a JWT whose claims carry the email and `chatgpt_account_id`; the signature isn't checked). `codex login status` reports "Logged in using ChatGPT" |
| **Running a turn on a token-login account** | ✅ | `-c openai_base_url="http://127.0.0.1:<port>/v1"`. Codex first tries a WebSocket on `/v1/responses`, falls back to HTTPS `POST /v1/responses` (SSE), and printed the stub's reply |
| Running a turn on a ChatGPT-login account | ❌ not worth it | `chatgpt_base_url` redirects the traffic, but Codex then calls private ChatGPT endpoints (`/backend-api/wham/accounts/check`, `/backend-api/ps/plugins/…`, `/backend-api/codex/analytics-events/…`) and stops at "selected workspace missing from routing discovery". Faking OpenAI's private backend would be brittle |
| The browser OAuth step itself | ❌ | The CLI's sign-in host is fixed. Only `codex app-server` has an override (`CODEX_APP_SERVER_LOGIN_ISSUER`). Cage's private login context would reject a fake host anyway (`browser-login.mjs:88-89`) |
| `codex login --with-access-token` | ❌ | It expects an OpenAI-signed agent-identity JWT, checked against a JWKS endpoint |

Useful overrides for keeping tests offline: `CODEX_AUTHAPI_BASE_URL`, `CODEX_REFRESH_TOKEN_URL_OVERRIDE` (token refresh, which item 5 below needs), `openai_base_url`, `chatgpt_base_url`.

**Codex no longer speaks Chat Completions** (`wire_api = "chat"` is no longer supported). A mock for Codex must implement the **Responses API**: `POST /v1/responses` with `stream: true`, sending typed SSE events from `response.created` to `response.completed`. The stub showed the minimum sequence Codex accepts for a text reply:
1. `response.created`
2. `output_item.added`
3. `content_part.added`
4. `output_text.delta` / `.done`
5. `output_item.done`
6. `response.completed`, with `usage`

Gemini CLI can be redirected the same way in API-key mode (`GEMINI_API_KEY` plus `GOOGLE_GEMINI_BASE_URL`, read by its `@google/genai` client). That needs Gemini's `generateContent` / `streamGenerateContent` format, which is a separate mock.

### Coverage of the Phase 0 checklist (`other-agents.md`, tests 1–8)

| # | Item | Offline with a mock? |
|---|---|---|
| 1–2 | Browser and device sign-in complete through Cage | **No.** One manual run with a real account: done 2026-12-23 |
| 3 | Two accounts, separate `auth.json`, correct status | **Yes**: token logins or synthetic `auth.json`. The browser-session half (second login reusing the first) needs a real account: done 2026-12-23 |
| 4 | Codex's sandbox runs a command in the VM | **Yes**, done: the mock answers with a `function_call` for Codex's shell tool, then a final message |
| 5 | Two terminals on one account; token refresh | **Yes** for the refresh race, done: a fake `/oauth/token` via `CODEX_REFRESH_TOKEN_URL_OVERRIDE`, with single-use refresh tokens. How OpenAI's real server treats the race needs a real account: no sign-out seen on 2026-12-23 |
| 6 | Gemini login and its file location | Partly: API-key mode only |
| 7–8 | Exit IP, and vendors accepting the region | **No.** These are about the real network and vendors |

### Recommendation

1. **Build on `LCO-tools/mock-openai`; no ready-made tool fits.** Codex's own tests use a Rust mock that isn't packaged for reuse. Ollama (`codex --oss`) gives real model output, which we don't need, and it means a multi-GB download. Its research report found the OpenAI-aware mocks mostly archived.
2. **Add `POST /v1/responses` (streaming)** to the mock, with two kinds of reply (done):
   - text;
   - a `function_call` for Codex's shell tool, followed by a final message once the tool output comes back. This is what item 4 needs.

   Answer the WebSocket upgrade with a non-101 status so Codex falls back at once. Keep the existing Chat Completions endpoints for other clients.
3. **Add a fake `/oauth/token`** for refresh tests (item 5). Done, with single-use refresh tokens by default; `MOCK_REFRESH_REUSE=revoke-family` imitates servers that sign out the whole login on reuse.
4. **The answers to the prototype's open questions, for this use** (now recorded as design decisions in `LCO-tools/AGENTS.md`):
   - **Purpose:** integration tests of agent CLIs in Cage and in CI, so scripted replies matter more than magic words.
   - **Endpoints:** Responses first.
   - **Record and replay:** no.
   - **Who connects:** clients inside the VM only (`127.0.0.1`), because the agents run there.
   - **Strictness:** lenient.
5. **Done (2026-11-29), in the separate `LCO-tools` repo (`mock-openai/`).** It has Responses API streaming with function calls, the `exec_command` shell call, `/oauth/token` refresh, a `codex-auth` fixture command and `/_mock/stats`. Its `tests/test_codex.py` drives the real Codex CLI offline in the Cage VM and passes:
   - token login and status;
   - synthetic ChatGPT login status;
   - a text turn;
   - a shell command in Codex's `workspace-write` sandbox, which answers item 4;
   - two accounts sending different keys (item 3, API-key half);
   - an expired login refreshed (item 5, refresh half);
   - two processes refreshing one expired login at once: both use the same token, and the login survives (§9 row 3);
   - a refused refresh: Codex asks for a new sign-in, but `login status` still passes (§9 row 5b).

   The tool's docs are `LCO-tools/AGENTS.md` and `mock-openai/README.md`.
6. **Keep one real-account manual check.** Browser sign-in (items 1–2), the browser-session half of item 3, and items 7–8 can't be faked. Everything else runs offline, on every machine and in CI, without accounts. Done once on 2026-12-23; repeat it after big Codex updates.
