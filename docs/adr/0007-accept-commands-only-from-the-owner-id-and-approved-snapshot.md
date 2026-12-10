# 7. Accept commands only from the owner id and an approved snapshot

Date: 2026-12-10

## Status

Accepted

## Context

The bot acts on issue comments, and comment text is input from anyone who can comment. A display name or login is not proof of identity: logins can be renamed and reused. An issue can also be edited after the owner approved it, so the text the worker runs on may differ from the text the owner read. A comment posted through an App, or a comment that merely quotes a command, must not start work. Workflows triggered by labels added with the default workflow token do not start further workflows, so the approval has to be applied by an App.

## Decision

A comment counts only when its first line is `@strata <verb>`, the sender's numeric GitHub id equals `owner_id` in `strata.yml`, the sender is not a bot and the comment was not posted through an App. A command on a later line or inside a quote does nothing. The parsing and the authorisation are Go code in `strata command`; the workflow only applies the result with the masonbot App token.

`@strata approve` on an issue computes a SHA-256 over the title, a blank line and the body, with `\r\n` normalised to `\n` so the web editor's line endings do not matter. The hash is posted by masonbot as a comment whose first line is `<!-- strata:approved sha256:<hex> -->`, and then the label `status/approved` is added. The worker accepts the newest marker comment written by masonbot only, so an owner or another App imitating the marker does not count. It refuses an issue whose current title and body no longer match the hash, comments on it and removes the label. The prompt receives the verified snapshot, not a later fetch. A pull request gets a reply that merging stays manual.

`@strata hold` adds `do-not-merge/hold`, and `@strata close` closes the item. The gate fails while the hold label is present, and also when the last removal of that label was made by an actor other than the owner, so a bot cannot lift a hold. The repository variable `STRATA_KILL_SWITCH` set to `on` stops the worker; `@strata hold` and `@strata close` still apply, and the command workflow replies to any other command that the bot is stopped.

The worker runs from `issues` labeled events accepted only from the masonbot bot user. Runs are serialised by a concurrency group that does not cancel, and GitHub keeps only one pending run, so the event is a wake-up: each run drains every approved issue without an open masonbot pull request, oldest approval first, and re-dispatches itself while work remains. Claude gets no shell; it reads and writes files and commits through the action's commit tool, and a workflow step opens the pull request after checking the title and body for the job's secrets.

## Consequences

- A rename, a spoofed login, a quoted command, an App comment or an edited issue cannot start or redirect work.
- Editing an approved issue costs a fresh `@strata approve`.
- `owner_id` is required in `strata.yml`; there is no default.
- The approval needs an App token, so the masonbot App is part of the trust path and its key lives in the `worker` environment, which only main may deploy to.
- Governance paths stay protected without extra code: masonbot commits are not signed by an allowed signer, so `check diff` rejects any change to them.
