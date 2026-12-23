# Plan: rebuild from scratch for direct connections only?

Status: evaluation only, no code written yet. Drafted 2026-11-28. This document ignores the fork's rules on purpose (four commits, no UI edits, track upstream).

## 1. The question

If we drop the proxy requirement and only support **direct connections**, is it worth rebuilding the app from scratch? The idea would be to base it on an off-the-shelf agent sandbox such as Docker **sbx**, or on a microVM runtime, while keeping as much of Claude Cage's GUI experience as possible. The goals stay the same:

1. Agents from **several vendors coexist**, each with its own native subscription login (Claude, Codex, Gemini, …).
2. Agents are **sandboxed from the host**.

### Short answer

**No, not as a ground-up rebuild.** Three reasons:

- **Most of Cage isn't about proxying.** Proxy, exit checks and fingerprinting are only about **15%** of the code. The other 85% is the workbench experience we want to keep: terminals, the in-VM browser, the editor, Claude Desktop, accounts, sessions, plugins, mobile and remote hosts. A rebuild means rewriting that 85% to save the 15%.
- **sbx is the wrong foundation for the GUI and the "native login" goal** (§4). It has no display or browser and no documented local API. It handles subscription logins by keeping tokens on the host and **injecting them through a proxy**, which is the opposite of letting the official CLI own its login. It also needs a Docker account and sends telemetry by default.
- **Cage already runs a real VM** (Lima: `vz` on macOS, WSL2/HCS on Windows, QEMU on Linux). Its host isolation is the same *class* as a microVM. What's missing is **isolation between agents inside that VM**, and that can be added cheaply.

The recommended path is §6, option A+: keep Cage, run in direct mode (this fork already does), add other vendors' agent terminals (`PLAN-other-ai-accounts.md`), and isolate each agent with its own Linux user. A microVM per agent can come later as an optional extra, not as the foundation.

## 2. What Cage is made of

Counts are non-test source lines at `9f599530` (Go, Python, shell, JS/JSX, Swift, Kotlin), measured with `find … | wc -l`, so they're rough.

| Component | Lines | Direct-only build needs it? |
|---|---:|---|
| `internal/workbench` (HTTP backend: terminals, browser, desktop, accounts, sessions, plugins, mobile…) | 55.4k | Mostly yes |
| `ui/src` (React workbench) | 34.5k | Mostly yes |
| `internal/cage` (guest scripts: setup, browser services, Claude Desktop, account sharing, egress) | 22.7k | Mostly yes |
| `internal/hostbridge` (host plugins / MCP bridge) | 6.2k | Yes |
| `internal/managedproxy`, `proxyimport`, `exitpolicy`, `netguard`, `hostproxy`, `guestprofile` | 9.1k | **No** |
| Proxy-related parts of `internal/cage` (gate, egress, DNS, exit probes) | 3.1k | **No** |
| Proxy-related parts of `internal/workbench` (proxy, network, exit, safety) | 5.3k | **No** |
| Proxy-related parts of `ui/src` (proxy settings, network, initialization) | 7.4k | **No** (the setup wizard shrinks) |
| Claude-specific accounts, Desktop and handoff (`workbench` + `ui` + `claude-account.py`) | ≈19k | Yes for Claude. Other vendors need their own (smaller) equivalents |
| VM layer (`internal/vm`, `limaembed`, `containerenv`, `mounts`, `host`…) | ≈8k | Yes, or replaced by a new runtime |
| Desktop shells (Swift, Windows/Linux), mobile apps, relay | ≈9k | Optional |

**Direct-only removes about 25k of about 160k lines.** That's a real simplification of setup and the network UI, but it doesn't change the size of the product.

## 3. What "keep the Cage GUI experience" actually requires

These are the features that make Cage feel like Cage, and what each one needs from the sandbox runtime:

| Feature | Runtime requirement |
|---|---|
| Terminals per project (normal, Claude, other agents) | Exec into the sandbox with a PTY, plus the project folder mounted |
| **In-VM browser** (logins, previews, streamed to the workbench) | A display stack in the guest (X/Wayland plus Chromium) and a streaming channel |
| **Claude Desktop (Linux) in the VM**, several instances | The same display stack, plus per-instance profiles |
| Web editor (code-server) | A long-running service inside the sandbox, reachable from the host |
| Accounts, quota and session list for Claude | Persistent guest home, plus a guest helper (`claude-account.py`) |
| Plugins (MCP bridge to host capabilities, with approval) | A controlled host↔guest channel |
| Mobile / remote hosts / Tailscale | Long-lived guest, stable networking |

The common need is **one long-lived Linux machine with a GUI stack**. That's what Cage's Lima VM is. Agent sandboxes like sbx are built for the opposite: **many headless, disposable, deny-by-default boxes**.

## 4. Candidate foundations

| | **Lima VM** (current) | **Docker sbx** | **Apple `container`** | **libkrun / krunkit** | **Firecracker / Cloud Hypervisor** |
|---|---|---|---|---|---|
| Isolation from host | Full VM (`vz` / HCS / KVM) | microVM per sandbox | microVM per container | microVM | microVM |
| macOS | 14+, Apple silicon and Intel | 14+, Apple silicon only | **26+**, Apple silicon only | Apple silicon (HVF) | ✗ (Linux only) |
| Windows | WSL2 / HCS | 11 (WHP) | ✗ | ✗ | ✗ |
| Linux | QEMU / KVM | Ubuntu 24.04+ only | ✗ | KVM | KVM |
| GUI / display in guest | ✓ (Cage runs Chromium and Claude Desktop) | ✗ not documented | ✗ (headless) | Possible via virtio-gpu, DIY | ✗ |
| Agent login model | Official CLI owns its login in the guest | Host keeps tokens and a **proxy injects** them; API keys in the host keychain | DIY | DIY | DIY |
| Many agents on one project | Same mount, separate users possible | ✓ (`--clone` mode recommended) | DIY | DIY | DIY |
| Network policy | Cage's own (Mihomo gate) | Deny-by-default plus allowlists; HTTP via host proxy | DIY | DIY | DIY |
| API a GUI can drive | Cage owns it | CLI/TUI only; JSON output and local API not documented | CLI + Swift framework | C library | REST API |
| Licence / account | MIT (Lima: Apache-2.0) | Free for local use; **Docker account required**; telemetry on by default; open-source status not stated | Apache-2.0 | Apache-2.0 | Apache-2.0 |
| Boot | Seconds to tens of seconds; kept running | "Seconds" | Under 1 s (reported) | Under 1 s | Under 1 s |

### Notes on sbx specifically

From [Docker's sandbox docs](https://docs.docker.com/ai/sandboxes/).

- **Good fit:**
  - many agents out of the box (Claude Code, Codex, Copilot, OpenCode, Cursor, Kiro, …);
  - a private Docker engine per sandbox;
  - clone mode for parallel agents on one repo;
  - deny-by-default egress, which works fine with direct connections.
- **Bad fit for this project:**
  - **Credential injection.** "The session token stays on your host and is never stored inside the sandbox." For API keys, a host proxy rewrites request headers. A host-side component that holds and injects subscription tokens is exactly what Cage avoids. It also changes what the vendor sees, because requests are rewritten by a proxy.
  - **No GUI layer.** There's no browser, no desktop, and no documented local API. A Cage-like GUI would have to screen-scrape the CLI or depend on something undocumented.
  - **Vendor lock-in.** It needs a Docker account, the CLI is Docker's, its open-source status is unstated, and it follows Docker's release cadence. A GUI built on top would have to follow sbx's changes, much as this fork follows upstream today.
  - **Platform cut.** No Intel Macs, and on Linux only Ubuntu 24.04+.

**Verdict on sbx:** fine as an *optional "isolated agent" runner* that can be called from a terminal. Wrong as the base of a GUI product.

### Notes on Apple `container`, libkrun and Firecracker

- They're attractive for *fast disposable per-agent sandboxes*. But each is single-platform (Apple `container`: macOS 26+, Firecracker: Linux), so a cross-platform app would need three runtimes.
- None of them provides the GUI stack. We'd build a guest image with a display server, the browser streaming, code-server and the helpers, which **is what `internal/cage` already is** (22.7k lines).

## 5. Options

| Option | What it is | Effort (rough) | Keeps the Cage GUI? | Multi-vendor | Isolation |
|---|---|---|---|---|---|
| **A. Stay on the upstream-tracking fork (direct node)** | Today's `direct` branch, plus `PLAN-other-ai-accounts.md` | Days to 2 weeks | ✓ all of it | ✓ via agent terminals | Host↔VM ✓. Agents share one Linux user ✗ |
| **A+. A plus a Linux user per agent account** | Each agent account runs as its own guest user, with the project shared through a group; Claude keeps its current user | +1–2 weeks | ✓ | ✓ | Host↔VM ✓, agent↔agent credentials ✓ (same kernel) |
| **B. Hard fork and strip proxy code** | Delete about 25k lines of proxy, exit and fingerprint code; simplify the setup wizard; stop tracking upstream | 3–6 weeks, then **you own all maintenance** | ✓ but frozen in time | ✓ | Same as A+ |
| **C. Hybrid: Cage plus per-agent microVMs** | Keep the Cage VM for the GUI (browser, Desktop, editor). Run each agent terminal in an sbx/krun microVM that mounts the same project | 1–3 months | ✓ | ✓ | Strongest: kernel per agent |
| **D. Greenfield on sbx or a microVM runtime** | New GUI (Tauri/Electron/Swift) driving sbx or a custom microVM | **6–12+ months** for parity; less if you drop browser, Desktop, mobile and plugins | Partly: terminals and editor first, browser and Desktop much later | ✓ (sbx covers it on day 1) | Strongest, but sbx's token injection breaks the native-login goal |

Effort figures are order-of-magnitude guesses for one experienced developer working with coding agents, based on the line counts in §2. They aren't estimates of the actual work.

## 6. Recommendation

1. **Don't rebuild.** "Direct-only" on its own isn't worth it: the current fork already gives direct mode for 4 commits. A rebuild trades the 15% we don't need for months of rewriting the 85% we do.
2. **Do A+.** Build the multi-vendor agent terminals from `PLAN-other-ai-accounts.md`, then add **one Linux user per agent account** in the guest:
   - `cage-agent` creates user `agent-<provider>-<name>` with its own home, so credentials sit in that user's 700 home.
   - The project mount is shared through a group (`cage-projects`, with setgid directories and umask 002).
   - Agent terminals start with `sudo -iu agent-… cage-agent run …`.
   - Result: Codex can't read Claude's or Gemini's tokens, and the reverse, while all of them can edit the project.
3. **Should the fork keep tracking upstream (A+) or become independent (B)?**
   - **Keep tracking upstream** as long as it releases often and the hooks stay small. You get its fixes and features for free.
   - **Switch to B** only if upstream changes direction (e.g. drops Linux guests or closes the source), or if the stripped UI really matters for your users.
4. **Treat microVMs as an add-on (C), not a foundation.**
   - Once A+ ships, try an "isolated agent terminal" that runs `sbx run <agent>` on the **host** for the same project folder. Use `--clone` when several agents work in parallel.
   - Only promote it if people actually want kernel-level per-agent isolation and accept sbx's token injection and Docker account. A krun/Apple-container backend can replace sbx later behind the same menu item.

## 7. If you still choose greenfield (D): the smallest viable shape

The goal would be to keep the *feel* of Cage, not its full feature set.

- **Runtime:** one microVM per **project × agent account**. Use Apple `container` on macOS 26+, KVM via libkrun or Cloud Hypervisor on Linux, and WSL2/HCS on Windows (or drop Windows). Don't use sbx, because of the login model.
- **Guest image:** Debian slim with the vendor CLIs, installed on first use with `mise`. It includes **no** display stack in v1.
- **Login:** the official CLI's device-code or paste-code flow inside the VM, shown in the workbench terminal. The user opens the URL in their **host** browser. The device-code flow means no callback has to reach the VM, so no in-VM browser is needed.
- **GUI (v1):**
  - project list → **New terminal** menu (normal shell + one item per signed-in agent account) → xterm.js terminals;
  - an account panel showing signed-in yes/no per vendor;
  - an "open in host editor" button instead of code-server.
- **Dropped in v1:**
  - in-VM browser, Claude Desktop, mobile, plugins/MCP host bridge, remote hosts, quota and handoff.
  - These are Cage's most distinctive features, so v1 would feel closer to a polished sbx TUI than to Cage.
- **Rough size:** 10–20k lines for v1, then a long tail to approach Cage.

## 8. Open questions

| # | Question | Affects |
|---|---|---|
| 1 | Is Docker sbx open source, and does it have a supported local API or JSON output for `ls`/`inspect`/`run`? | Whether C or D could drive it cleanly |
| 2 | Does sbx's OAuth handling for Claude and Codex count as "token proxying" in the vendors' terms? Can sbx be configured to let the CLI keep its own login inside the sandbox instead? | Whether sbx is acceptable at all |
| 3 | A+: do Claude Code, Codex and Gemini behave correctly when the project is group-writable and owned by another user (git `safe.directory`, file modes of new files)? | Feasibility of a user per agent |
| 4 | A+: does Cage's project mount (virtiofs/9p via Lima) keep group permissions and setgid inside the guest? | Feasibility of a user per agent |
| 5 | How much would users miss the in-VM browser and Claude Desktop if they were dropped? | Whether D's v1 is acceptable |
| 6 | Is upstream likely to stay open source and release often? | A/A+ vs B |

## Sources

- [Docker Sandboxes docs](https://docs.docker.com/ai/sandboxes/): architecture, security, credentials, agents, install, FAQ, `sbx` CLI reference.
- [awesome-docker-sbx](https://github.com/ajeetraina/awesome-docker-sbx/) (community list).
- [apple/container](https://github.com/apple/container) and [apple/containerization](https://github.com/apple/containerization).
- [The Register on Apple `container` 1.0](https://theregister.com/devops/2026/06/11/apple-gives-mac-devs-a-wsl-ish-thing-to-call-their-own/5254153).
- Line counts: measured in this repo at `9f599530`.
