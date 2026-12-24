# Other vendors' agent CLIs in Cage

How to use **Codex** (and, untested, **Gemini CLI**) inside the Cage VM, with one folder per account. For Codex, use the `cage-agent` helper. The [by-hand steps](#codex-by-hand) are the fallback, and show what the helper does. The design and phases are in `PLAN-other-ai-accounts.md`.

> [!WARNING]
> - **Region and terms.** OpenAI and Google have their own lists of supported regions and their own rules on multiple accounts. A node that passes Cage's exit checks isn't guaranteed to be accepted by them. In Direct mode your real IP is visible to every vendor.
> - **No isolation between accounts yet.** Every account, Claude's included, runs as the same Linux user in the VM, so any agent can read any other account's credentials. Only run agents you trust with all of your logins in the same environment.

**Status (2026-12-24).** Codex works, through the helper and by hand, over the direct exit. Gemini is postponed: its steps below haven't been tried with a real account. The menu items (Phase 2) work in a real build with a real account. See [Test results](#test-results).

All commands run in a **普通终端** (normal terminal) in the Cage workbench, unless noted.

## Codex with cage-agent

### From the menu

In a build of this branch, a project's **New terminal** menu lists every signed-in account, for example **Codex · work**. Clicking it opens Codex in that project; when Codex exits, the terminal becomes a normal shell that stays on that account, so `codex resume` works there. In any other terminal, use `cage-agent run codex/work resume`. Sign in first with `cage-agent login`, below.

### Install the helper

A build of this branch installs `cage-agent` in the VM, and keeps it up to date, each time the menu opens. With any other build, copy it in from a checkout of this repo, inside the VM:

```sh
install -D -m 755 internal/workbench/agent-accounts.py ~/.local/bin/cage-agent
```

### Use it

```sh
cage-agent login codex work           # installs Codex if missing, then opens the sign-in page
cage-agent list                       # --json for scripts
cage-agent run codex/work             # anything after the account goes to codex
cage-agent remove codex/work          # asks first; deletes the login, settings and session history
```

`login` also takes `--device` (sign in with a code), `--token` (sign in with an API key) and `--label` (display name). The account name, `work` here, is up to you. Folders made by hand show up in `list` too.

From the Mac's own terminal, an interactive session needs `--tty`:

```sh
/Applications/Cage.app/Contents/Resources/cage run --tty cage-agent run codex/work
```

### Good to know

- **Several accounts: watch the browser session.** Claude logins open in a private context, but Codex's page opens as a normal tab in the shared Cage browser profile. In the real-account test, chatgpt.com wasn't left signed in afterwards, but that may change. Before signing in a second account, check that chatgpt.com is signed out in the Cage browser, or the second login may quietly reuse the first account.
- **One login at a time.** Every browser login listens on port 1455.
- **Device login** is meant for remote machines. Some ChatGPT workspaces require turning it on first.
- **"Signed in" only means a login is saved.** If OpenAI has revoked it, Codex says "Your access token could not be refreshed" when you use it. Run the `login` command again for that account.
- **One account can run in several terminals at once.** If that ever signs you out, note it under test 5.
- **`remove` only deletes the local folder.** It doesn't sign the session out at OpenAI.

## Codex by hand

The same result without the helper. The notes above apply here too.

### Install

```sh
npm i -g @openai/codex      # Cage's npm prefix is ~/.local, so no sudo is needed
codex --version
```

### Create an account folder

Use one folder per account; the name (`work` here) is up to you.

```sh
acct=~/.cage-agents/codex/work
mkdir -p -m 700 "$acct"
# Store credentials in this folder's auth.json, never in a shared OS keyring.
printf 'cli_auth_credentials_store = "file"\n' > "$acct/config.toml"
```

### Sign in

```sh
CODEX_HOME=~/.cage-agents/codex/work codex login
```

The sign-in page opens in the **Cage browser** by itself: Codex calls `xdg-open`, and Cage routes that to its browser. The callback goes to `localhost:1455` inside the VM, where the Cage browser also runs.

For a device code instead, add `--device-auth`. To check that it worked:

```sh
CODEX_HOME=~/.cage-agents/codex/work codex login status   # exit 0 = signed in, 1 = "Not logged in"
```

### Use it in a project

Open a 普通终端 on the project, then run:

```sh
CODEX_HOME=~/.cage-agents/codex/work codex
```

Optional shortcut: add an alias to `~/.bashrc`:

```sh
alias codex-work='CODEX_HOME=~/.cage-agents/codex/work codex'
```

### Remove an account

```sh
CODEX_HOME=~/.cage-agents/codex/work codex logout
rm -rf ~/.cage-agents/codex/work
```

## Gemini CLI by hand (postponed)

Checked without signing in, with `gemini 0.71.1`. The helper doesn't support Gemini yet.

### Install

```sh
npm i -g @google/gemini-cli
gemini --version
```

### Create an account folder

```sh
mkdir -p -m 700 ~/.cage-agents/gemini/main
```

### Sign in

`GEMINI_CLI_HOME` replaces the home directory for Gemini only, so this account's files go to `~/.cage-agents/gemini/main/.gemini/`. The other two variables force file-based credentials and a paste-the-code login.

```sh
GEMINI_CLI_HOME=~/.cage-agents/gemini/main GEMINI_FORCE_FILE_STORAGE=true NO_BROWSER=true gemini
```

1. Choose **Login with Google**.
2. Open the printed URL in the **Cage browser**.
3. Paste the code back into the terminal.

Gemini has no status command. To check that sign-in worked, see whether the credentials file exists (don't print it):

```sh
test -f ~/.cage-agents/gemini/main/.gemini/oauth_creds.json && echo signed-in
```

### Use it in a project

Open a 普通终端 on the project, then run:

```sh
GEMINI_CLI_HOME=~/.cage-agents/gemini/main GEMINI_FORCE_FILE_STORAGE=true gemini
```

Optional alias for `~/.bashrc`:

```sh
alias gemini-main='GEMINI_CLI_HOME=~/.cage-agents/gemini/main GEMINI_FORCE_FILE_STORAGE=true gemini'
```

### Remove an account

```sh
rm -rf ~/.cage-agents/gemini/main
```

## Several agents on one project

Open one terminal per agent on the same project; Claude, Codex and Gemini can all run at once. Their instruction files don't collide (`CLAUDE.md`, `AGENTS.md`, `GEMINI.md`). **Nothing stops two agents from editing the same file**, though, so overlapping edits silently overwrite each other. Give each agent its own git worktree, or split the work so they don't overlap.

## Test results

Tests 1–8 are the Phase 0 checklist, run on 2026-12-23 with real ChatGPT accounts (Cage `0.2.8-direct`, `codex-cli 0.180.0`, direct exit). Results marked *offline* come from `LCO-tools/mock-openai` (`tests/test_codex.py`), which needs no account. Repeat the real-account tests after big Codex updates, and record design consequences in the plan's §9.

| # | Check | Result |
|---|---|---|
| 1 | `codex login` completes in the Cage browser (note which exit you used: direct or a proxy node) | ✅ Completed, direct exit (2026-12-23) |
| 2 | `codex login --device-auth` also completes (fallback) | ✅ Completed, direct exit (2026-12-23) |
| 3 | Two Codex accounts (`work`, `personal`) each get their own `auth.json`; `codex login status` is right for each; the second login doesn't reuse the first account's browser session | ✅ Separate homes and keys, offline (LCO-tools `mock-openai`, `test_codex.py`). ✅ Real accounts: two `auth.json` files, both `login status` exit 0. After A's browser login, chatgpt.com was not signed in in the Cage browser, so nothing was there for B's login to reuse |
| 4 | Codex can run a shell command in a project (its Linux sandbox works in the VM), or record the error | ✅ offline: `--sandbox workspace-write` ran a command in the Cage VM (`test_codex.py`, codex-cli 0.172.0) |
| 5 | Two terminals on the **same** Codex account run side by side for a while without either being logged out | Offline ✅: an expired login refreshes once. Two processes starting together **both** refresh with the same token; the login survives in the mock, but the real server's reaction is unknown (plan §9, row 3). ✅ Real account: two terminals left for 70+ minutes, then prompted together; no sign-out, `login status` exit 0. It wasn't confirmed that both actually refreshed at that moment |
| 6 | The Gemini Google login completes with `NO_BROWSER=true`; `oauth_creds.json` lands under the account folder | Postponed (Gemini) |
| 7 | Inside an agent session, the exit IP matches Cage's selected exit (`curl -s https://ifconfig.me`) | ✅ Matched (direct exit) |
| 8 | OpenAI and Google accept the region of the exit you used | ✅ OpenAI, direct exit; proxy nodes untested. Google postponed |
| 9 | `cage-agent`: login, list, run and remove | ✅ Unit tests with a fake `codex` (`internal/workbench/agent-accounts.test.py`). ✅ Offline with the real `codex-cli 0.180.0` against `mock-openai`: token login, list, a turn, remove. ✅ Real account (2026-12-24): login, and removing that second folder left `codex/work` signed in |
| 10 | An interactive session from the Mac through `cage run --tty` | ✅ Signed in, replied, `/status` and `/quit` worked (2026-12-24) |
| 11 | Menu items, automated: only signed-in accounts are listed, nothing shows without any, keyboard and click start the right account, the helper installs itself, a shell follows the agent | ✅ `internal/workbench/agent_accounts_test.go`, `ui/scripts/agent-terminal-items-smoke.mjs` (2026-12-24) |
| 12 | Menu items in a real build with a real account | ✅ Item and tab name, signed-in start, reply, `/quit` to a shell; 普通终端 and Claude 终端 unchanged (2026-12-24, 2026-12-26). `codex resume` in the shell that follows asked for a sign-in at first; fixed and re-checked on 2026-12-26 |

**Still open:**

- **Optional:** repeat tests 1, 7 and 8 over a proxy node. Whether OpenAI accepts a region depends on the node's country.
- **Gemini:** test 6 needs a Google account. Offline tests would need a separate `mock-gemini/` (API-key mode only).
