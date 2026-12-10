# 9. Mirror the notes repository from the strata binary

Date: 2026-12-10

## Status

Accepted

## Context

Issues, comments and pull requests live only on GitHub, and a git clone does not contain them. A copy outside GitHub needs the git history and the discussion. A script that only one deployment can run helps no other user of strata, and a scheduled GitHub workflow that pushes into a private network gives GitHub a route in.

## Decision

The logic lives in `strata mirror --repo OWNER/NAME --dir DIR`. Credentials come from `STRATA_APP_CLIENT_ID` and `STRATA_APP_PRIVATE_KEY_FILE`; the command mints its own installation token, restricted to that repository, with contents, issues, pull requests and metadata all read. A dedicated read-only App is used so that a leaked mirror credential cannot write.

`DIR/git` is a `git clone --mirror` on the first run and `git remote update --prune` afterwards. `DIR/issues/<n>.json` holds each issue or pull request with its comments and, for pull requests, reviews and review comments. Pagination is bounded and a repeated next link is rejected. The issue export is written to a new directory and swapped in only when complete, so a run that fails half-way leaves the previous files and `last-success` untouched. `last-success` holds a UTC time and is written only after a fully successful run. The command exits non-zero on any failure.

The command keeps no history; the snapshots of the deployment provide it. A release job builds the binary with ko into an image with git, pushes `ghcr.io/lucawalz/strata:<tag>` and attests it, so a deployment can pin the image by digest.

## Consequences

- Any user of strata can run the mirror with the image and a read-only App.
- A failed run is visible by exit code and by a stale `last-success`.
- The mirror stores issue text in plain files, so the volume it writes to needs its own encryption and retention.
- One more App to register and one more key to keep.
