# Issue tracker: GitHub

Issues and PRDs for this repo live as GitHub issues on **`bera-jamal-cole/sentry`** — the `origin` remote (GitHub's repo rename from `vortex` → `sentry` means the remote URL still literally reads `bera-jamal-cole/vortex.git`, but `--repo bera-jamal-cole/sentry` resolves via GitHub's redirect). This repo also has a `fork` remote (`bera-peter-miller/sentry`), so **always pass `--repo bera-jamal-cole/sentry` explicitly** on every `gh` command below rather than relying on `gh`'s auto-inference from the working directory, which is ambiguous here.

Note: issues `#2` (PRD) and `#4` predate this convention and still live on the fork, `bera-peter-miller/sentry` — they were not migrated. Everything filed from here forward goes to `bera-jamal-cole/sentry`.

## Conventions

- **Create an issue**: `gh issue create --repo bera-jamal-cole/sentry --title "..." --body "..."`. Use a heredoc or `--body-file` for multi-line bodies.
- **Read an issue**: `gh issue view <number> --repo bera-jamal-cole/sentry --comments`, filtering comments by `jq` and also fetching labels.
- **List issues**: `gh issue list --repo bera-jamal-cole/sentry --state open --json number,title,body,labels,comments --jq '[.[] | {number, title, body, labels: [.labels[].name], comments: [.comments[].body]}]'` with appropriate `--label` and `--state` filters.
- **Comment on an issue**: `gh issue comment <number> --repo bera-jamal-cole/sentry --body "..."`
- **Apply / remove labels**: `gh issue edit <number> --repo bera-jamal-cole/sentry --add-label "..."` / `--remove-label "..."`
- **Close**: `gh issue close <number> --repo bera-jamal-cole/sentry --comment "..."`

## Pull requests as a triage surface

**PRs as a request surface: no.** _(Set to `yes` if this repo treats external PRs as feature requests; `/triage` reads this flag.)_

When set to `yes`, PRs run through the same labels and states as issues, using the `gh pr` equivalents:

- **Read a PR**: `gh pr view <number> --repo bera-jamal-cole/sentry --comments` and `gh pr diff <number> --repo bera-jamal-cole/sentry` for the diff.
- **List external PRs for triage**: `gh pr list --repo bera-jamal-cole/sentry --state open --json number,title,body,labels,author,authorAssociation,comments` then keep only `authorAssociation` of `CONTRIBUTOR`, `FIRST_TIME_CONTRIBUTOR`, or `NONE` (drop `OWNER`/`MEMBER`/`COLLABORATOR`).
- **Comment / label / close**: `gh pr comment`, `gh pr edit --add-label`/`--remove-label`, `gh pr close` — all with `--repo bera-jamal-cole/sentry`.

GitHub shares one number space across issues and PRs, so a bare `#42` may be either — resolve with `gh pr view 42 --repo bera-jamal-cole/sentry` and fall back to `gh issue view 42 --repo bera-jamal-cole/sentry`.

## When a skill says "publish to the issue tracker"

Create a GitHub issue on `bera-jamal-cole/sentry`.

## When a skill says "fetch the relevant ticket"

Run `gh issue view <number> --repo bera-jamal-cole/sentry --comments`.

## Wayfinding operations

Used by `/wayfinder`. The **map** is a single issue with **child** issues as tickets.

- **Map**: a single issue labelled `wayfinder:map`, holding the Notes / Decisions-so-far / Fog body. `gh issue create --repo bera-jamal-cole/sentry --label wayfinder:map`.
- **Child ticket**: an issue linked to the map as a GitHub sub-issue (`gh api` on the sub-issues endpoint). Where sub-issues aren't enabled, add the child to a task list in the map body and put `Part of #<map>` at the top of the child body. Labels: `wayfinder:<type>` (`research`/`prototype`/`grilling`/`task`). Once claimed, the ticket is assigned to the driving dev.
- **Blocking**: GitHub's **native issue dependencies** — the canonical, UI-visible representation. Add an edge with `gh api --method POST repos/bera-jamal-cole/sentry/issues/<child>/dependencies/blocked_by -F issue_id=<blocker-db-id>`, where `<blocker-db-id>` is the blocker's numeric **database id** (`gh api repos/bera-jamal-cole/sentry/issues/<n> --jq .id`, _not_ the `#number` or `node_id`). GitHub reports `issue_dependencies_summary.blocked_by` (open blockers only — the live gate). Where dependencies aren't available, fall back to a `Blocked by: #<n>, #<n>` line at the top of the child body. A ticket is unblocked when every blocker is closed.
- **Frontier query**: list the map's open children (`gh issue list --repo bera-jamal-cole/sentry --state open`, scoped to the map's sub-issues / task list), drop any with an open blocker (`issue_dependencies_summary.blocked_by > 0`, or an open issue in the `Blocked by` line) or an assignee; first in map order wins.
- **Claim**: `gh issue edit <n> --repo bera-jamal-cole/sentry --add-assignee @me` — the session's first write.
- **Resolve**: `gh issue comment <n> --repo bera-jamal-cole/sentry --body "<answer>"`, then `gh issue close <n> --repo bera-jamal-cole/sentry`, then append a context pointer (gist + link) to the map's Decisions-so-far.

## Setup note

GitHub Issues is already enabled on `bera-jamal-cole/sentry`, but only GitHub's default label set exists there. The triage vocabulary (see `docs/agents/triage-labels.md`) — `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human` — was created on first use of this convention; `wontfix` ships as a GitHub default and didn't need creating.
