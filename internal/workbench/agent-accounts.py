#!/usr/bin/env -S python3 -I
"""cage-agent: run other vendors' agent CLIs in the Cage VM, one folder per account.

Each account is a folder, ~/.cage-agents/<provider>/<name>/, used as the CLI's own
config home. The vendor CLI owns its login: this helper never reads, copies or
prints credentials, and passes a pasted key straight to the CLI without storing it.
See docs/fork/PLAN-other-ai-accounts.md.
"""
import argparse
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
import getpass
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tomllib

# Adding a vendor means adding an entry here.
PROVIDERS = {
    "codex": {
        "name": "Codex",
        "bin": "codex",
        "home_env": "CODEX_HOME",
        "login": ["login"],
        "device_login": ["login", "--device-auth"],
        "token_login": ["login", "--with-api-key"],
        # Reads only the local file: a login the server has revoked still passes.
        "status": ["login", "status"],
        "install": "@openai/codex",
        # Never let accounts share one OS keyring slot.
        "config": ("config.toml", "cli_auth_credentials_store", "file"),
    },
}
NAME = re.compile(r"[a-z0-9][a-z0-9_-]{0,31}")
STATUS_TIMEOUT = 5


class AgentError(Exception):
    pass


def root():
    return Path.home() / ".cage-agents"


def account_path(provider, name):
    if provider not in PROVIDERS:
        raise AgentError(f"unknown provider {provider!r}; available: {', '.join(PROVIDERS)}")
    if not NAME.fullmatch(name):
        raise AgentError("account names use a-z, 0-9, - and _, start with a letter or digit, "
                         "and have at most 32 characters")
    return root() / provider / name


def parse_id(account_id):
    provider, slash, name = account_id.partition("/")
    if not slash:
        raise AgentError("accounts are written <provider>/<name>, for example codex/work")
    return provider, name


def is_account(path):
    return path.is_dir() and not path.is_symlink()


def existing(account_id):
    provider, name = parse_id(account_id)
    path = account_path(provider, name)
    if not is_account(path):
        raise AgentError(f"no account {account_id}; create it with: cage-agent login {provider} {name}")
    return provider, path


def search_path():
    # `cage run` may not go through a login shell, which is what adds ~/.local/bin.
    return os.pathsep.join([os.environ.get("PATH", os.defpath), str(Path.home() / ".local/bin")])


def find_cli(provider):
    return shutil.which(PROVIDERS[provider]["bin"], path=search_path())


def cli_env(provider, path):
    return {**os.environ, "PATH": search_path(), PROVIDERS[provider]["home_env"]: str(path)}


def ready(provider, path):
    cli = find_cli(provider)
    if not cli:
        return False
    try:
        # Only the exit code is used; the CLI's output is never shown or logged.
        return subprocess.run([cli, *PROVIDERS[provider]["status"]], env=cli_env(provider, path),
                              cwd=path, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                              stderr=subprocess.DEVNULL, timeout=STATUS_TIMEOUT).returncode == 0
    except (OSError, subprocess.TimeoutExpired):
        return False


def read_label(path):
    try:
        label = json.loads((path / "cage-agent.json").read_text())["label"]
    except (OSError, ValueError, KeyError, TypeError):
        return path.name
    return label if isinstance(label, str) and label else path.name


def accounts():
    found = []
    for provider in PROVIDERS:
        parent = root() / provider
        if parent.is_dir():
            found += [(provider, path) for path in sorted(parent.iterdir())
                      if NAME.fullmatch(path.name) and is_account(path)]
    with ThreadPoolExecutor(max_workers=8) as pool:
        states = list(pool.map(lambda item: ready(*item), found))
    return [{"id": f"{provider}/{path.name}", "provider": provider,
             "provider_name": PROVIDERS[provider]["name"], "name": path.name,
             "label": read_label(path), "ready": state,
             "home_env": PROVIDERS[provider]["home_env"]}
            for (provider, path), state in zip(found, states)]


def write_config(provider, path):
    filename, key, value = PROVIDERS[provider]["config"]
    config = path / filename
    text = config.read_text() if config.exists() else ""
    try:
        current = tomllib.loads(text).get(key)
    except tomllib.TOMLDecodeError as error:
        raise AgentError(f"{config} isn't valid TOML: {error}") from None
    if current == value:
        return
    if current is not None:
        raise AgentError(f'{config} sets {key} to {current!r}; change it to "{value}" first')
    # A top-level key has to come before the first [table].
    config.write_text(f'{key} = "{value}"\n{text}')


def write_metadata(path, label):
    metadata = path / "cage-agent.json"
    if metadata.exists() and label is None:
        return
    created = datetime.now(timezone.utc).isoformat(timespec="seconds")
    try:
        created = json.loads(metadata.read_text())["created"]
    except (OSError, ValueError, KeyError, TypeError):
        pass
    metadata.write_text(json.dumps({"label": label or path.name, "created": created},
                                   ensure_ascii=False) + "\n")


def install_cli(provider):
    package = PROVIDERS[provider]["install"]
    print(f"Installing {package}…", file=sys.stderr)
    try:
        code = subprocess.run(["npm", "install", "--global", package], stdin=subprocess.DEVNULL).returncode
    except FileNotFoundError:
        raise AgentError("npm isn't available") from None
    cli = find_cli(provider)
    if code or not cli:
        raise AgentError(f"could not install {package}")
    return cli


def command_list(args):
    found = accounts()
    if args.json:
        print(json.dumps(found, ensure_ascii=False))
        return 0
    if not found:
        print("No accounts yet. Add one with: cage-agent login codex <name>")
    for account in found:
        print(f"{account['id']}\t{'signed in' if account['ready'] else 'not signed in'}\t{account['label']}")
    return 0


def command_login(args):
    provider = args.provider
    path = account_path(provider, args.name)
    if path.is_symlink():
        raise AgentError(f"{path} is a symlink")
    cli = find_cli(provider) or install_cli(provider)
    for folder in (root(), path.parent, path):
        folder.mkdir(mode=0o700, exist_ok=True)
        folder.chmod(0o700)
    write_config(provider, path)
    write_metadata(path, args.label)

    spec, key = PROVIDERS[provider], None
    command = spec["token_login"] if args.token else spec["device_login"] if args.device else spec["login"]
    if args.token and sys.stdin.isatty():
        key = getpass.getpass(f"{spec['name']} API key: ").encode()
    code = subprocess.run([cli, *command], env=cli_env(provider, path), input=key).returncode
    account_id = f"{provider}/{args.name}"
    if code or not ready(provider, path):
        print(f"cage-agent: {account_id} isn't signed in; run the same command to try again", file=sys.stderr)
        return code or 1
    print(f"{account_id} is signed in. Start it with: cage-agent run {account_id}")
    return 0


def command_run(account_id, cli_args):
    provider, path = existing(account_id)
    cli = find_cli(provider)
    if not cli:
        raise AgentError(f"{PROVIDERS[provider]['name']} isn't installed; "
                         f"run: cage-agent login {provider} {path.name}")
    os.execve(cli, [cli, *cli_args], cli_env(provider, path))


def command_remove(args):
    _, path = existing(args.account)
    print(f"This deletes {path}, including its login, settings and session history.")
    try:
        answer = input(f"Type {args.account} to confirm: ")
    except EOFError:
        answer = ""
    if answer.strip() != args.account:
        print("Nothing was removed.")
        return 1
    shutil.rmtree(path)
    print(f"Removed {args.account}.")
    return 0


def parser():
    top = argparse.ArgumentParser(prog="cage-agent", description="Other vendors' agent CLIs, one folder per account.")
    commands = top.add_subparsers(dest="command", required=True)
    sub = commands.add_parser("list", help="list accounts and whether each is signed in")
    sub.add_argument("--json", action="store_true")
    sub.set_defaults(action=command_list)
    sub = commands.add_parser("login", help="create an account folder and sign in with the vendor's CLI")
    sub.add_argument("provider", choices=PROVIDERS)
    sub.add_argument("name")
    sub.add_argument("--label", help="display name (default: the account name)")
    method = sub.add_mutually_exclusive_group()
    method.add_argument("--device", action="store_true", help="sign in with a device code instead of the browser")
    method.add_argument("--token", action="store_true", help="sign in with an API key, typed or piped on stdin")
    sub.set_defaults(action=command_login)
    sub = commands.add_parser("run", help="run the CLI as an account; everything after the account goes to the CLI")
    sub.add_argument("account", help="<provider>/<name>")
    sub.add_argument("args", nargs="*")
    sub = commands.add_parser("remove", help="delete an account folder, after confirmation")
    sub.add_argument("account", help="<provider>/<name>")
    sub.set_defaults(action=command_remove)
    return top


def main(argv):
    try:
        # Handled before argparse, which would try to interpret the CLI's own flags.
        if len(argv) > 1 and argv[0] == "run" and not argv[1].startswith("-"):
            return command_run(argv[1], argv[2:])
        args = parser().parse_args(argv)
        return args.action(args)
    except (AgentError, OSError) as error:
        print(f"cage-agent: {error}", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        return 130


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
