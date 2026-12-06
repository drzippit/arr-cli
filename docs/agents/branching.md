# Branches and PRs

`main` takes changes only through PRs. Every change starts on its own branch, goes up as a PR, and is squash-merged.

## Branches

Name a branch after the kind of change plus a short kebab-case description:

- `feat/<feature>`: new or changed behavior, such as `feat/version-flag`.
- `fix/<fix>`: a bug fix, such as `fix/calendar-month-wrap`.
- `chore/<chore>`: docs, CI, dependencies, or refactors that change no behavior, such as `chore/branch-workflow`.

Nothing else. Leave issue numbers out of the name; link the issue with `Closes #n` in the PR body.

```sh
git switch main && git pull --ff-only
git switch -c feat/<feature>
```

## PRs

- **Title**: an imperative sentence in the style of the existing history, such as "Add arr history for SABnzbd's finished Downloads", without a `feat:` or `fix:` prefix. It becomes the commit subject on `main`.
- **Body**: written with the `/pr` skill.
- **README**: a `feat/` PR updates the README for what it adds, so there's little left to catch before a release.
- **CI**: `.github/workflows/ci.yml` runs `go vet` and `go test ./...` on the PR. A command that calls an App still needs its `TestIntegration…` case, run with `make integration` (see `docs/integration-tests.md`).
- **Review**: check a command's behaviour against `docs/cli-conventions.md`. No approval is required. An agent opens PRs but merges one only when the user explicitly asks.

## Merging

Squash is the only merge method. The commit subject is the PR title, its body is the branch's commit messages, and GitHub deletes the branch on merge. Afterwards:

```sh
git switch main && git pull --ff-only
```

## Landing a stack

A stack is several PRs, each based on the branch of the one below it, so each shows only its own changes. Land it, once the user asks, with:

```sh
scripts/land-stack.sh 63 64 65   # bottom of the stack first
```

After a PR lands, the next branch still holds that PR's commits while `main` holds them as one squash commit. For each PR after the first, the script moves the PR's base to `main`, checks that `main`'s content matches a commit on the branch, merges `main` in with `-s ours`, waits for CI and squash-merges. It stops at the first PR that doesn't fit, leaving that PR open. The script's header has the details.

## Tagging an arr version

Tag only commits on `main`. The Release workflow fails a tag that is not on `main`, or that is not SemVer (ADR 0004), and runs the integration tests before publishing.

**Before tagging a version that brings anything besides bug fixes**, bring the README up to date with it:

1. List what the version ships: `git log --oneline $(git describe --tags --abbrev=0)..main`.
2. For every change a user can notice (a command, flag, behaviour, output or dev target), check that the README tells of it in each place it belongs: the intro, Features, Quick start, the Commands table, the command's own section, In scripts, Supported App versions and Development.
3. Fix what's missing in a `chore/readme-…` PR, and tag only after it's merged, so the release's commit has the README that describes it.

A version with only bug fixes skips this unless a fix changes what the README says. The install steps and the release badge find the latest release themselves, so no PR is needed just to name the new version.

## How main is kept locked

Two layers keep `main` locked.

**On GitHub**, a ruleset on `main` requires a PR and a passing CI `test` check, and blocks force-pushes and deleting `main`. No approval is needed, and nobody can bypass it, the owner included. If history ever has to be rewritten again, turn the ruleset off by hand for that one push and back on straight after. The ruleset is called "Lock main" in the repository's settings.

**Locally**, hooks refuse the same things before they reach GitHub:

- `.githooks/pre-commit` refuses a commit on `main`.
- `.githooks/pre-push` refuses a push to `main`, and a push of a branch whose name breaks the pattern above.
- `make hooks` turns those on for a clone (`git config core.hooksPath .githooks`). Run it once after cloning.
- `.claude/settings.json` runs `.claude/hooks/guard-git.sh` before each Bash call by Claude Code. It blocks skipping the git hooks and any `git push` that names `main`.

The guard reads a Bash command as plain text, so a PR body or commit message given inline that quotes a blocked command (such as a push to main) trips it. Write such text to a file and pass it with `--body-file` or `git commit -F`.

Never skip the git hooks. If one refuses something that should go through, fix the hook in a `chore/` PR.
