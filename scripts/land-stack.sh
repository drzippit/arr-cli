#!/bin/bash
# land-stack.sh <pr>...: squash-merge a stack of PRs, bottom first, each PR
# based on the branch of the one before it (docs/agents/branching.md).
#
# After a PR lands, GitHub deletes its branch and moves the next PR's base to
# main, but the next branch still holds the landed PR's commits, which main
# now has as one squash commit. So for each PR after the first, this script:
#   1. sets its base to main, unless GitHub already did;
#   2. checks that main's content is exactly a commit on the branch (the tip
#      of the PR below), so taking the branch's side loses nothing of main;
#   3. merges main with -s ours, which keeps the branch's content and leaves
#      the PR showing only its own changes, and pushes;
#   4. waits for CI and squash-merges it.
# It stops at the first thing that does not fit, leaving that PR open.
set -euo pipefail

if [ $# -eq 0 ]; then
	echo "usage: scripts/land-stack.sh <pr>... (bottom of the stack first)" >&2
	exit 2
fi
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
	echo "land-stack: commit or stash your changes first; this switches branches" >&2
	exit 1
fi

for pr in "$@"; do
	branch=$(gh pr view "$pr" --json headRefName -q .headRefName)
	echo "== #$pr ($branch)"
	if [ "$pr" != "$1" ]; then
		if [ "$(gh pr view "$pr" --json baseRefName -q .baseRefName)" != main ]; then
			gh pr edit "$pr" --base main >/dev/null
		fi
		git fetch -q origin main "$branch"
		git switch -q "$branch"
		git merge -q --ff-only "origin/$branch"
		main_tree=$(git rev-parse 'origin/main^{tree}')
		if ! git log --format=%T origin/main..HEAD | grep -qx "$main_tree"; then
			echo "land-stack: main has changes that are on no commit of $branch; merge main into it by hand" >&2
			exit 1
		fi
		git merge -q -s ours origin/main -m "Merge main into $branch after the PR below it landed"
		git push -q origin "$branch"
		sleep 10 # for GitHub to start CI on the new head
	fi
	gh pr checks "$pr" --watch --fail-fast --interval 15 >/dev/null
	gh pr merge "$pr" --squash
done

git switch -q main
git pull -q --ff-only
git log --oneline -"$#"
