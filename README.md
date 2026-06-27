# sandbox

Local tooling for running coding agents inside a macOS `sandbox-exec` jail while
still allowing controlled git access to a pinned set of GitHub repos.

The trust boundary is the macOS sandbox: a credential (a GitHub token) lives
**outside** the jail, and the sandboxed agent reaches GitHub through a local proxy
that injects the token — so the agent can push and pull without ever holding it.

Two independent pieces:

- **`functions`** — a shell file defining `venv-init`, sourced from your shell
  profile (not executed). Run once per Python project to scaffold a sandboxed dev
  environment.
- **`git-proxy/`** — a small Go reverse proxy that injects GitHub credentials for
  git's smart-HTTP protocol.

## Requirements

- macOS (uses `sandbox-exec`)
- [direnv](https://direnv.net)
- Go 1.25+ (to build the proxy)
- Python 3 (for `venv-init`)

## Setup

1. Build the proxy:

   ```sh
   cd git-proxy && go build
   ```

2. Source the functions from your shell profile (`~/.zshrc` or `~/.bashrc`):

   ```sh
   source /path/to/sandbox/functions
   ```

3. In a project you want to sandbox, scaffold the environment:

   ```sh
   cd ~/my-project
   venv-init
   ```

   This creates `.venv/`, an `.envrc` (direnv) that prepends `.sb` to `PATH`, an
   `.env`, and a `.sb/` directory containing the generated `sandbox.sb` profile and
   the `sandbox-exec-local` launcher. Anything you run via `.sb/sandbox-exec-local`
   (or that resolves through the `.sb`-prefixed `PATH`) runs jailed.

## Optional: credentialed git access

To let the sandboxed agent push/pull specific GitHub repos:

1. Copy the example config into the project and pin your repos:

   ```sh
   cp /path/to/sandbox/git-proxy/config.example.toml .sb/git-proxy.toml
   ```

2. Put your GitHub token in the project's `.env` under the name set by `token_env`
   (default `GIT_PROXY_TOKEN`). The token stays in `.env`, never in the config.

3. Make sure the `git-proxy` binary is on your `PATH` (e.g. copy it into
   `~/.local/bin` after building). The launcher resolves it from `PATH`; set
   `GIT_PROXY_BIN` to an explicit path to override for a non-installed build.

`sandbox-exec-local` starts the proxy outside the jail on demand, scrubs the token
env var from the sandboxed process, and transparently rewrites GitHub remotes to
route through the proxy. Only the pinned repos and the git transport endpoints
(`/info/refs`, `/git-upload-pack`, `/git-receive-pack`) are forwarded; everything
else is rejected.

## How it works

See [CLAUDE.md](CLAUDE.md) for the architecture and the security invariants to
preserve when editing.

## Notes

- The generated `sandbox.sb` allows read access to a fixed list of agent config
  directories under `$HOME` (Claude Code, Codex, opencode, and others). Edit the
  allowlist in `functions` to match the agents you actually use.
- Generated per-project files (`.sb/`, `.env`, `.venv/`, proxy pid/log) are
  gitignored and never committed.
