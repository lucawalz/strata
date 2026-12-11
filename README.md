# strata

[![ci](https://github.com/lucawalz/strata/actions/workflows/ci.yml/badge.svg)](https://github.com/lucawalz/strata/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/lucawalz/strata)](https://github.com/lucawalz/strata/releases)
[![license: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)

A self-hosted knowledge base on git that AI agents maintain through pull requests.

```mermaid
flowchart LR
  claude[Claude Code] -->|pull request| notes[notes repository]
  notes -->|calls| check[strata check workflow]
  check -->|findings| notes
  owner[owner] -->|signed governance commits, merge| notes
```

## Description

strata turns a private git repository of Markdown notes into a knowledge base that agents keep organised and every Claude surface can search. Every change arrives as a pull request that has to pass checks, and governance files change only through commits signed by the owner.

This repository holds the note format, the `strata` command that checks a notes repository in CI, and the reusable workflows a notes repository calls.

## Installation

Install a release with Go 1.27 or later:

```
go install github.com/lucawalz/strata/cmd/strata@latest
```

Each release also publishes a container image, built with ko on a pinned Chainguard git base image because `strata mirror` runs git. The image runs as a non-root user:

```
docker run --rm \
  -e STRATA_APP_CLIENT_ID=CLIENT_ID \
  -e STRATA_APP_PRIVATE_KEY_FILE=/run/secrets/mirror.pem \
  -v /path/to/mirror.pem:/run/secrets/mirror.pem:ro \
  -v /path/to/mirror:/mirror \
  ghcr.io/lucawalz/strata:<tag> mirror --repo OWNER/NOTES --dir /mirror
```

The image carries a build provenance attestation. Verify it with the GitHub CLI:

```
gh attestation verify oci://ghcr.io/lucawalz/strata:<tag> -R lucawalz/strata
```

## Usage

Check the notes tree of a repository (defaults to the current directory):

```
strata check tree --root DIR --format text
```

Check a pull request range for add-only changes under `raw/`, append-only edits, governance isolation and commit signatures:

```
strata check diff --base SHA --head SHA --root DIR
```

Audit a pushed range for governance changes without an owner signature:

```
strata audit --before SHA --after SHA --root DIR
```

Measure the characters-per-token ratio of sample notes and print proposed size caps; the key is read from `ANTHROPIC_API_KEY`:

```
strata calibrate --model MODEL DIR
```

The default caps come from one run on 2026-11-20 over 64 sample notes with `claude-opus-5-5`: 2.31 characters per token, giving 700, 3500 and 6900 characters.

Copy the embedded capture and curate skills into a skills directory; directories with other names are left alone:

```
strata skills sync --to .claude/skills
```

`--format github` prints GitHub workflow commands instead of text lines.

A notes repository calls the reusable workflows `check.yml`, `audit.yml` and `gate.yml` from its own workflows. The caller of `check.yml` grants `contents: read`, `issues: read` and `pull-requests: read`, and adds `labeled` and `unlabeled` to its `pull_request_target` types so that adding or removing a hold re-runs its hold job. Callers moving to 0.2.0 add both, since GitHub refuses to start the run without these permissions. The caller of `audit.yml` grants `contents: read` and, on its report job, `issues: write`. The caller job of `gate.yml` uses `secrets: inherit` and passes the aggregate `result` of its check jobs and the `head-sha` to report on. `GATE_APP_CLIENT_ID` and `GATE_APP_PRIVATE_KEY` exist only as secrets of the `gate` environment, which is limited to `main`, and never as repository secrets.

The reusable workflows `commands.yml` and `worker.yml` run masonbot, a GitHub App that the owner registers under any name and installs on the notes repository only, with Contents, Issues and Pull requests read and write. The worker job and the step of `commands.yml` that acts on a command run in an environment named `worker`, limited to `main` like `gate`, which holds `MASON_APP_CLIENT_ID`, `MASON_APP_PRIVATE_KEY` and one of `ANTHROPIC_API_KEY` or `CLAUDE_CODE_OAUTH_TOKEN`. The API key wins when both are set; with neither, the worker fails. Subscription tokens from `claude setup-token` currently fail intermittently inside claude-code-action with an authentication error at start-up ([anthropics/claude-code-action#1281](https://github.com/anthropics/claude-code-action/issues/1281)); the API key is the tested path until that is fixed. The caller jobs use `secrets: inherit`.

`strata.yml` on `main` sets `owner_id`, the numeric GitHub user id whose commands count (`gh api users/LOGIN --jq .id`), and optionally `worker.model`, `worker.max_turns` and `worker.timeout_minutes`, which default to `claude-sonnet-5-5`, 40 and 30.

The caller of `commands.yml` triggers on `issue_comment` of type `created` and grants `contents: read`. A comment counts only when the owner posts it directly, not through an App, and its first line is `@strata approve`, `@strata hold` or `@strata close`. `approve` works on issues only: masonbot records a hash of the issue title and body and adds `status/approved`. `hold` adds `do-not-merge/hold`, which blocks the merge until the owner removes the label. `close` comments and closes. Any other `@strata` first line from the owner gets one usage reply.

The caller of `worker.yml` triggers on `issues` of type `labeled` and on `workflow_dispatch`, grants `contents: read` and `actions: write`, and passes its own file name as `workflow-file`. Each run takes the oldest approval among open issues labelled `status/approved` without an open masonbot pull request, has Claude Code work on it, and dispatches the caller again so the queue drains. Issues labelled `do-not-merge/hold` are skipped. masonbot commits to `docs/issue-N` with GitHub's signature, opens a pull request that closes the issue on merge, and then removes `status/approved`. An issue whose title or body changed after approval is refused and loses `status/approved`; a failed run comments the run link on the issue and removes the label.

The manifests under `setup/apps/` describe the two GitHub Apps. `masonbot.json` requests Contents, Issues and Pull requests write plus Metadata read, and `mirror.json` requests the same scopes read-only; neither subscribes to events or enables a webhook. The manual steps are:

1. Create each App in the App settings with the listed permissions, or through the manifest flow by posting the manifest to `https://github.com/settings/apps/new`, and keep it private to the owner's account. When GitHub reports the name as taken, change the `name` field.
2. Generate a private key for each App.
3. Install each App on the notes repository only.
4. For masonbot, store the client id as `MASON_APP_CLIENT_ID` and the key as `MASON_APP_PRIVATE_KEY` in the `worker` environment.
5. For the mirror App, keep the key file on the machine that runs `strata mirror` and point `STRATA_APP_PRIVATE_KEY_FILE` at it, with the client id in `STRATA_APP_CLIENT_ID`.

Setting the repository variable `STRATA_KILL_SWITCH` to `on` keeps the worker from starting. `@strata hold` and `@strata close` still apply, and the command workflow answers any other command with `strata is stopped (STRATA_KILL_SWITCH is on)`.

Commits made by a Claude Code web session are authored by `Claude <noreply@anthropic.com>` and carry GitHub's signature instead of the owner's key, so the governance check rejects them on governance paths until the owner reviews the branch and re-signs it with `just resign`. Their pull requests open under the owner's account through the Claude GitHub App.

## Support

Report vulnerabilities privately as described in [SECURITY.md](SECURITY.md). For other questions, open an issue.

## Roadmap

1. Foundation: note format, checks, governance, local search (done)
2. First agent identity and `@strata` commands (in progress)
3. Connector for every Claude surface
4. Earned autonomy with canary-tested reviews
5. Paperless ingest
6. Hardened self-hosted runners and vault import
7. First public release with self-hosting documentation

## Contributing

Contributions are welcome. See [CONTRIBUTING.md](https://github.com/lucawalz/.github/blob/main/CONTRIBUTING.md) for the workflow and conventions and the [Code of Conduct](https://github.com/lucawalz/.github/blob/main/CODE_OF_CONDUCT.md) for participation, and the architecture decision records under [docs/adr/](docs/adr/) for the reasoning behind the major design choices. Run the local checks before opening a pull request:

```
just check
```

## Authors and acknowledgment

Maintained by Luca Walz.

## License

[MIT](LICENSE)

## Project status

In development.
