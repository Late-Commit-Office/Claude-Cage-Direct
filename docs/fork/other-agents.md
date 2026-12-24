# Other vendors' agent CLIs in Cage: manual recipe

This is Phase 0 of `PLAN-other-ai-accounts.md`. It shows how to sign in to and use **Codex** and **Gemini CLI** inside the Cage VM by hand, with one folder per account. No Cage code is involved. For Codex, the [`cage-agent` helper](#the-cage-agent-helper) now automates these steps.

> [!WARNING]
> - **Region and terms.** OpenAI and Google have their own lists of supported regions and their own rules on multiple accounts. A node that passes Cage's exit checks isn't guaranteed to be accepted by them. In Direct mode your real IP is visible to every vendor.
> - **No isolation between accounts yet.** Every account, Claude's included, runs as the same Linux user in the VM, so any agent can read any other account's credentials. Only run agents you trust with all of your logins in the same environment.

**Status (2026-12-23).** The CLI behaviour below was checked inside a Cage VM (Debian 13 arm64) with `codex-cli 0.172.0` and `gemini 0.71.1`, mostly offline against `LCO-tools/mock-openai`. A tester then ran the Codex checks with real ChatGPT accounts in Cage `0.2.8-direct` with `codex-cli 0.180.0`, over the direct exit. Codex's Phase 0 is done; Gemini is postponed. See [Progress](#progress).

All commands run in a **普通终端** (normal terminal) in the Cage workbench, unless noted.

## Progress

**Done:**

- **Codex install** in the VM: `npm i -g @openai/codex` needs no sudo.
- **`codex login` opens its sign-in page in the Cage browser**, by itself (checked by hand in Cage). It opens as a normal tab, not in the private context Claude logins use.
- **Codex CLI facts** (`CODEX_HOME`, `login status` exit codes, `--device-auth`, file credential storage): see plan §9, rows 1–2.
- **Gemini CLI facts** (`GEMINI_CLI_HOME`, `NO_BROWSER`, file storage, no status command): see plan §9, row 5.
- **Offline tests with the real Codex CLI**, in `LCO-tools/mock-openai` (`tests/test_codex.py`, 8 tests, no account and no internet):
  - token login (`--with-api-key`) and `login status`;
  - a synthetic ChatGPT login and its status;
  - a text turn, and a shell command in Codex's `workspace-write` sandbox (checklist item 4);
  - two accounts stay separate (checklist item 3, file and key half);
  - an expired login refreshes;
  - two processes on one expired login (checklist item 5);
  - a refused refresh.
- **Two findings from those tests** (recorded in plan §9, rows 3 and 5b):
  - Two Codex processes on one account **both** refresh an expired login with the same token. The login survived in the mock. The real-account session below saw no sign-out, but didn't prove both terminals refreshed together.
  - After a refused refresh, Codex asks you to sign in again, but `codex login status` still says you're signed in. It only reads the file.
- **Real-account session** (2026-12-23, Cage `0.2.8-direct`, `codex-cli 0.180.0`, direct exit, two ChatGPT accounts), checklist items 1, 2, 3, 5, 7 and 8:
  - the browser login (account A) and the device login (account B) both completed;
  - after A's browser login, chatgpt.com was **not** signed in in the Cage browser, so B's login had no session to reuse;
  - each account got its own `auth.json`, and `codex login status` exited 0 for both;
  - the exit IP inside a Codex session matched the terminal's and Cage's exit;
  - OpenAI accepted the region and gave no error;
  - two terminals on one account, left for over 70 minutes and then prompted at about the same time, stayed signed in, and `login status` still exited 0. It wasn't confirmed that both terminals actually refreshed at that moment.

- **Phase 1, the `cage-agent` helper** (2026-12-24): unit tests with a fake `codex`, plus an offline run of the real `codex-cli 0.180.0` against `mock-openai` (token login, list, a turn, remove). Not yet tested: a real browser login through the helper, and `cage run cage-agent …` from the host.

**Still needed:**

1. **Optional, not blocking:** repeat items 1, 7 and 8 over a proxy node. Only the direct exit was tested, and whether OpenAI accepts a region depends on the node's country.
2. **Gemini:** postponed. Item 6 needs a Google account. Offline tests would need a separate `mock-gemini/` (API-key mode only).
3. **Before Phase 2:** decide whether the menu's "ready" check may read the token's expiry from `auth.json` (plan §9, row 5b).
4. **Next phase:** Phase 2, the menu items (plan §5).

## The cage-agent helper

Codex only for now. Until Phase 2 installs it automatically, copy it in from a checkout of this repo, inside the VM:

```sh
install -D -m 755 internal/workbench/agent-accounts.py ~/.local/bin/cage-agent
```

```sh
cage-agent login codex work           # --device: device code; --token: API key; --label: display name
cage-agent list                       # --json for scripts
cage-agent run codex/work             # anything after the account goes to codex
cage-agent remove codex/work          # asks first; deletes the login, settings and session history
```

Folders made by hand with the recipe below show up as they are. "Signed in" only means Codex has a saved login: if OpenAI has revoked it, Codex asks you to sign in again when you use it.

## Codex (ChatGPT plan)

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

The sign-in page opens in the **Cage browser** by itself: Codex calls `xdg-open`, and Cage routes that to its browser. The callback goes to `localhost:1455` inside the VM, where the Cage browser also runs. This is the same browser flow Cage's Claude account manager uses.

- **Several accounts: watch the browser session.** Claude logins open in a private context, but this one opens as a normal tab in the shared Cage browser profile. In the real-account test (2026-12-23), chatgpt.com wasn't left signed in afterwards, but that may change. To be safe, before signing in a second account, check that chatgpt.com is signed out in the Cage browser, or open the login URL in a private tab. Otherwise the second login may quietly reuse the first account.
- **One login at a time.** Every `codex login` listens on port 1455.
- **Fallback:** `codex login --device-auth` prints a URL and a code to enter. It's meant for remote machines. Some ChatGPT workspaces require turning device login on first.
- **Check that it worked:**

  ```sh
  CODEX_HOME=~/.cage-agents/codex/work codex login status   # exit 0 = signed in, 1 = "Not logged in"
  ```

  This only reads the login file. A login the server has since refused still shows as signed in.
- **"Your access token could not be refreshed. Please log out and sign in again."** The login is dead even though `login status` says otherwise. Run `codex login` again for that account.

### Use it in a project

Open a 普通终端 on the project, then run:

```sh
CODEX_HOME=~/.cage-agents/codex/work codex
```

One account can run in several terminals at once. If you get signed out unexpectedly when doing that, note it in checklist item 5.

Optional shortcut: add an alias to `~/.bashrc`:

```sh
alias codex-work='CODEX_HOME=~/.cage-agents/codex/work codex'
```

### Remove an account

```sh
CODEX_HOME=~/.cage-agents/codex/work codex logout
rm -rf ~/.cage-agents/codex/work
```

## Gemini CLI (Google account)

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

## Phase 0 checklist

Ran once in a real Cage environment on 2026-12-23 (Cage `0.2.8-direct`, `codex-cli 0.180.0`, direct exit). Run it again after big Codex updates, and record the results in `PLAN-other-ai-accounts.md` §9. Items marked *offline* are covered by `LCO-tools/mock-openai` (`tests/test_codex.py`), which needs no account.

| # | Check | Result |
|---|---|---|
| 1 | `codex login` completes in the Cage browser (note which exit you used: direct or a proxy node) | ✅ Completed, direct exit (2026-12-23) |
| 2 | `codex login --device-auth` also completes (fallback) | ✅ Completed, direct exit (2026-12-23) |
| 3 | Two Codex accounts (`work`, `personal`) each get their own `auth.json`; `codex login status` is right for each; the second login doesn't reuse the first account's browser session | ✅ Separate homes and keys, offline (LCO-tools `mock-openai`, `test_codex.py`). ✅ Real accounts: two `auth.json` files, both `login status` exit 0. After A's browser login, chatgpt.com was not signed in in the Cage browser, so nothing was there for B's login to reuse |
| 4 | Codex can run a shell command in a project (its Linux sandbox works in the VM), or record the error | ✅ offline: `--sandbox workspace-write` ran a command in the Cage VM (`test_codex.py`, codex-cli 0.172.0) |
| 5 | Two terminals on the **same** Codex account run side by side for a while without either being logged out | Offline ✅: an expired login refreshes once. Two processes starting together **both** refresh with the same token; the login survives in the mock, but the real server's reaction is unknown. ✅ Real account: two terminals left for 70+ minutes, then prompted together; no sign-out, `login status` exit 0. It wasn't confirmed that both actually refreshed at that moment |
| 6 | The Gemini Google login completes with `NO_BROWSER=true`; `oauth_creds.json` lands under the account folder | Postponed (Gemini) |
| 7 | Inside an agent session, the exit IP matches Cage's selected exit (`curl -s https://ifconfig.me`) | ✅ Matched (direct exit) |
| 8 | OpenAI and Google accept the region of the exit you used | ✅ OpenAI, direct exit; proxy nodes untested. Google postponed |
