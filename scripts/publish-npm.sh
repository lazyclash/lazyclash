#!/usr/bin/env bash
# Run only after the release and both local npm installs have been verified.
set -euo pipefail
version=${1#v}
directory=$2
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
registry=https://registry.npmjs.org
metadata=$(mktemp)
trap 'rm -f "$metadata"' EXIT
packages=(@nelvko/lazyclash-linux-x64 @nelvko/lazyclash-linux-arm64 lazyclash)
files=()
urls=()
integrities=()

# A retry can encounter immutable versions from a previous attempt.
# Detect conflicts (including the original combined package) before any uploads.
for name in "${packages[@]}"; do
  filename=${name#@}
  file="$directory/${filename//\//-}-$version.tgz"
  url="$registry/${name//\//%2f}/$version"
  integrity="sha512-$(openssl dgst -sha512 -binary "$file" | openssl base64 -A)"
  status=$(curl -sS --retry 3 -o "$metadata" -w '%{http_code}' "$url")
  case "$status" in
    404) ;;
    200)
      if ! jq -e --arg integrity "$integrity" '.dist.integrity == $integrity' "$metadata" >/dev/null; then
        echo "Different bytes already published for $name@$version" >&2
        exit 1
      fi
      echo "Verified existing $name@$version"
      continue ;;
    *) echo "Cannot check $name@$version (HTTP $status)" >&2; exit 1 ;;
  esac
  files+=("$file")
  urls+=("$url")
  integrities+=("$integrity")
done

# Registry reads can lag a successful publish by several minutes.
verify_published() {
  local url=$1 integrity=$2 status attempt retries=20
  for ((attempt=0; attempt<=retries; attempt++)); do
    if ((attempt)); then
      echo "Waiting for $url ($status), retrying in 15s ($attempt/$retries)" >&2
      sleep 15
    fi
    status=$(curl -sS --max-time 15 -o "$metadata" -w '%{http_code}' "$url") || status=network
    case "$status" in
      200)
        if ! jq -e --arg integrity "$integrity" '.dist.integrity == $integrity' "$metadata" >/dev/null; then
          echo "Integrity mismatch for $url" >&2
          return 1
        fi
        echo "Verified $url"
        return 0 ;;
      404|408|429|5??|network) ;;
      *) echo "Cannot verify $url (HTTP $status)" >&2; return 1 ;;
    esac
  done
  echo "Cannot verify $url after $retries retries ($status)" >&2
  return 1
}

# Never advertise the launcher before both platform tarballs are available.
for i in "${!files[@]}"; do
  npm publish "${files[i]}" --registry="$registry" --ignore-scripts --access public --tag latest
  verify_published "${urls[i]}" "${integrities[i]}"
done
