# Dev setup: Claude Code permissions

This repo (and its sibling `Project-lab-frontend`) ships a `.claude/settings.json`
(committed — this is project configuration, not a personal preference file) that
pre-approves the everyday commands an assistant working in this repo actually needs, so
routine work doesn't require confirming every `go test` or `git status` by hand.

**The permission rules are enforced by Claude Code itself, not by anything in a prompt.**
Text asking an assistant to "not push" or "not read .env" is a request it can choose to
follow; a `deny` rule in this file is enforced by the tool before the action ever runs.
That distinction is the entire reason this file exists.

## What's allowed

`defaultMode: "acceptEdits"` — file edits inside the working tree don't require
confirmation, but anything NOT explicitly listed in `allow` still prompts. The `allow`
list covers the routine build/test/git-inspection commands for both repos' stacks (`go
build`/`test`/`vet`/`run`, `gofmt`, `npm`/`ng`/`npx playwright`, and read-only or
local-only git commands).

## What's denied — and why

- **`git push` is blocked outright.** This used to be a rule stated in prompt text only
  — something an assistant was asked to honor, not something it was prevented from
  doing. Now it's enforced by the tool. Lift it by hand (edit this file) once a push is
  actually intended; don't add a broader `allow` rule to work around it.
- **Reading `.env` (root or nested) is blocked.** That file holds the JWT secret and the
  Postgres connection string for this repo — real secrets, not demo data.
- **Reading `evidence-storage/**` is blocked.** That directory holds uploaded
  certificate documents (see `certificate_documents.go`) — real (if synthetic-demo)
  uploaded files, kept out of casual reads the same way `.env` is.

## `.claude/settings.local.json`

Anything a user approves with "don't ask again" during a session lands in
`.claude/settings.local.json`, not `settings.json` — that file is per-machine, per-user
scratch state and stays in `.gitignore`. `settings.json` itself is committed: the
permission *policy* is part of the project, same as `.gitignore` or `go.mod`.
