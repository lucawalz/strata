# 8. Authenticate the worker with an API key or a subscription token

Date: 2026-12-10

## Status

Accepted

## Context

The worker runs Claude Code in a GitHub Actions job. Users of strata hold either an Anthropic API key or a Claude subscription. Supporting only the API key excludes subscription users. Supporting only a subscription token excludes API-only users and ties a shared secret to one person's account.

## Decision

The worker accepts either `ANTHROPIC_API_KEY` or `CLAUDE_CODE_OAUTH_TOKEN` in the `worker` environment, next to `MASON_APP_CLIENT_ID` and `MASON_APP_PRIVATE_KEY`. The key is chosen by which secret exists. When both are set, the API key wins. When neither is set, the job fails with `set ANTHROPIC_API_KEY or CLAUDE_CODE_OAUTH_TOKEN in the worker environment`. Only the chosen secret is passed to the action. This replaces the earlier decision that parked the subscription option and supported the API key alone.

The model, the turn limit and the timeout come from `strata.yml` as `worker.model` (default `claude-sonnet-5-5`), `worker.max_turns` (default 40) and `worker.timeout_minutes` (default 30).

Workload identity federation, which would remove the stored secret, exists and is not used yet.

## Consequences

- Either kind of user can run the worker without changing the workflow.
- Both secrets in one environment can be confusing; the precedence is fixed and documented here.
- A subscription token is tied to one account and its usage limits.
- Moving to workload identity federation later would replace the secret step without changing the commands.
