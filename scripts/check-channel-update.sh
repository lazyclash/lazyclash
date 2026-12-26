#!/usr/bin/env bash
set -euo pipefail
tag=$1
channel=$2

# Shared runners can exhaust GitHub's anonymous API quota.
for delay in 0 60 120 240; do
  if ((delay)); then
    echo "GitHub API rate-limited, retrying upgrade check in ${delay}s" >&2
    sleep "$delay"
  fi
  result=$(lazyclash upgrade --check)
  printf '%s\n' "$result"
  if ! status=$(jq -esr --arg tag "$tag" --arg channel "$channel" '
    select(length == 1) | .[0] |
    select(.source == $channel and .installedVersion == $tag and .canInstall == false)
    | select(.status == "rate-limited" or (.status == "current" and .latestVersion == $tag))
    | .status' <<<"$result"); then
    echo "Unexpected upgrade check result for $channel $tag" >&2
    exit 1
  fi
  if [[ $status == current ]]; then exit 0; fi
done
echo "GitHub API still rate-limited after 3 retries" >&2
exit 1
