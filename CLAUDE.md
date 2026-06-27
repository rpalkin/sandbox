# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

This repo is local tooling for running coding agents inside a macOS `sandbox-exec`
jail while still allowing controlled git access to a pinned set of GitHub repos.
Two independent pieces:

- `functions` — a shell file defining `venv-init`, sourced from the user's shell
  profile (not run as a script). Invoked once per Python project to scaffold a
  sandboxed dev environment.
- `git-proxy/` — a small Go reverse proxy that injects GitHub credentials so a
  sandboxed agent can push/pull without ever holding a token.

## Build

```sh
cd git-proxy && go build        # produces ./git-proxy (vendored deps, go 1.25+)
```

There are no tests. Dependencies are vendored under `git-proxy/vendor/`, so builds
work offline; run `go build -mod=vendor` if `GOFLAGS` doesn't already default to it.

## Architecture: how the sandbox and proxy fit together

The trust boundary is the macOS sandbox. The token must live **outside** the jail.

1. **`venv-init`** (in `functions`) scaffolds a project: a `.venv`, a `.sb/`
   directory, an `.envrc` (direnv) that prepends `.sb` to `PATH`, and an `.env`.
   It generates three artifacts into `.sb/`:
   - `sandbox.sb` — the `sandbox-exec` profile (allow-by-default, then deny). It
     blocks reads of `.env` (contents + metadata), and blocks reads of the file
     **contents** (`file-read-data`, not `stat`) of `.sb/` and of `/Users`
     **except** the repo and an explicit allowlist of agent config dirs
     (`~/.claude`, `~/.codex`, `~/.jcode`, opencode/pi dirs, gitconfig). Metadata
     (`stat`) stays readable so path/`PATH`/module resolvers don't EPERM. It also
     denies regular-file writes outside the repo (with carve-outs for agent state
     including `~/.pi`, and `TMPDIR`).
   - `sandbox-exec-local` — the launcher. It optionally starts `git-proxy`
     **outside** the sandbox, **scrubs the token env var** from the child, rewrites
     git remotes via `GIT_CONFIG_*` `insteadOf` so `git@github.com:` and
     `https://github.com/` transparently route to the proxy, then `exec`s the real
     command under `sandbox-exec -f sandbox.sb`.
   - `jcode` — convenience wrapper that runs `jcode` through `sandbox-exec-local`.

2. **`git-proxy`** (started by `sandbox-exec-local` when `.sb/git-proxy.toml`
   exists) is a credential-injecting reverse proxy for git's smart-HTTP protocol:
   - The agent talks plaintext localhost HTTP to the proxy; the proxy talks TLS to
     GitHub with `Authorization: Basic` built from the PAT (`x-access-token:<token>`).
   - The token comes from an env var named by `token_env` (loaded from `.env`),
     never from the config file.
   - Only **pinned** repos (`[[pin]]` path → https upstream) and only the three git
     transport endpoints (`/info/refs`, `/git-upload-pack`, `/git-receive-pack`)
     are forwarded; everything else is rejected. This prevents the proxy from being
     steered into arbitrary upstream requests. `main.go` holds config/routing;
     `route.go` passes the matched upstream to the `ReverseProxy.Director` via
     request context.

### Key invariants when editing

- The sandboxed process must never inherit the proxy token. `sandbox-exec-local`
  unsets `token_env` (read out of the TOML); keep that scrubbing intact.
- The proxy's endpoint allowlist (`gitEndpoints` in `main.go`) and the `..` /
  prefix checks in the handler are the security boundary — don't widen them
  casually.
- Config-derived values (`listen`, `token_env`) are parsed out of the TOML by
  `sed` in `sandbox-exec-local` so the launcher stays in sync with the proxy.
  Changing those config keys means updating both the Go struct tags and the `sed`
  expressions.
- Paths in `functions` use `$HOME` rather than a hardcoded home directory. In the
  `sandbox.sb` heredoc (`<<EOF`, unquoted) `$HOME` expands at generation time to a
  concrete path, because `sandbox-exec` needs literal absolute paths. In the
  `sandbox-exec-local` heredoc (`<<'EOF'`, quoted) `$HOME` is written literally and
  expands at runtime. Preserve that quoting distinction when editing.
- Profiles are generated, not committed; a project's actual `.sb/`, `.env`, and
  `git-proxy.toml` are per-project and live outside this repo. Build the proxy with
  `cd git-proxy && go build`; the binary is gitignored.
