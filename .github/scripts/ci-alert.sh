#!/usr/bin/env bash
# ci-alert.sh keeps one open issue while a run nobody is watching fails: the
# scheduled run, or main's own after a merge. A pull request shows its result
# to its author; these showed theirs to nobody, and the schedule failed for a
# week in December 2026 unseen.
#
# NEEDS is the workflow's needs context as JSON, TITLE names the issue, and
# RUN_URL is the run. A failed job opens the issue or comments on it; a run
# with none closes it. A canceled job counts as failed: that is what GitHub
# calls one that ran out of time, and nothing cancels these runs but a person.
# Only an issue a bot opened is touched, since anyone may open one with the
# same title.
set -euo pipefail

failed=$(jq -r 'to_entries[] | select(.value.result == "failure" or .value.result == "cancelled") | "- " + .key + ": " + .value.result' <<<"$NEEDS")
passed=$(jq -r '[.[] | select(.result == "success")] | length' <<<"$NEEDS")

open=$(gh issue list --repo "$REPO" --state open --limit 500 --json number,title,author |
  jq -r --arg title "$TITLE" 'map(select(.title == $title and .author.is_bot)) | (.[0].number // "")')

if [ -n "$failed" ]; then
  body=$(printf 'These jobs failed, ran out of time or were canceled:\n\n%s\n\nThe run: %s\n' "$failed" "$RUN_URL")
  if [ -n "$open" ]; then
    gh issue comment "$open" --repo "$REPO" --body "$body"
  else
    gh issue create --repo "$REPO" --title "$TITLE" --body "$body

This issue closes itself when a later run passes."
  fi
elif [ "$passed" -gt 0 ] && [ -n "$open" ]; then
  gh issue close "$open" --repo "$REPO" --comment "No job this issue watches failed: $RUN_URL"
fi
