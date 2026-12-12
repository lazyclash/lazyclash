#!/bin/sh
# Download one Linux release. The verified archive owns the actual installation.
set -eu

fail() {
    printf 'lazyclash: %s\n' "$*" >&2
    exit 1
}

download() {
    curl -qfsSL --proto '=https' --proto-redir '=https' --connect-timeout 15 \
        --max-time 180 --retry 2 --output "$2" "$1" </dev/null ||
        fail "Could not download $1"
}

main() {
    [ "$#" -le 1 ] || fail 'Usage: sh install.sh [vMAJOR.MINOR.PATCH]'
    uid=$(command -p id -u)
    if [ "$uid" = 0 ]; then
        # Never stage or execute a privileged download in the caller's HOME.
        export PATH=/usr/bin:/bin HOME=/root
    fi
    [ "$(uname -s)" = Linux ] || fail 'Only Linux is supported.'
    if [ "$uid" = 0 ]; then
        [ -d "$HOME" ] && [ ! -L "$HOME" ] && [ "$(stat -c %u "$HOME")" = 0 ] ||
            fail 'System installation needs a protected /root directory.'
        mode=$(stat -c %a "$HOME")
        [ $((0$mode & 022)) -eq 0 ] || fail '/root must not be writable by group or others.'
    fi
    case "$(uname -m)" in
        x86_64|amd64) arch=amd64 ;;
        aarch64|arm64) arch=arm64 ;;
        *) fail 'Expected an amd64 or arm64 Linux system.' ;;
    esac
    case "${HOME:-}" in
        /*) ;;
        *) fail 'HOME must be an absolute path.' ;;
    esac
    for tool in curl mktemp grep sha256sum awk tar install; do
        command -v "$tool" >/dev/null || fail "Missing command: $tool"
    done

    # The package installer runs the binary to check it. /tmp may be noexec.
    umask 077
    work=$(mktemp -d "$HOME/.lazyclash-install.XXXXXXXX")
    trap 'rm -rf -- "$work"' EXIT
    trap 'exit 1' HUP INT TERM
    releases=https://github.com/nelvko/lazyclash/releases
    if [ "$#" -eq 0 ]; then
        download "$releases/latest/download/version.txt" "$work/version.txt"
        version=$(cat "$work/version.txt")
    else
        version=$1
    fi
    case "$version" in
        *[!v0-9.]*) fail 'Invalid release version.' ;;
    esac
    printf '%s\n' "$version" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$' ||
        fail 'Expected a stable release such as v0.1.0.'

    # Pin both downloads to the same tag even if Latest changes mid-install.
    url="$releases/download/$version"
    archive="lazyclash_${version}_linux_${arch}.tar.gz"
    printf 'Downloading lazyclash %s for Linux/%s\n' "$version" "$arch"
    download "$url/lazyclash_${version}_SHA256SUMS" "$work/checksums"
    download "$url/$archive" "$work/archive"
    digest=$(sha256sum < "$work/archive")
    awk -v file="$archive" -v hash="${digest%% *}" '
        $2 == file { count++; valid = (NF == 2 && $1 == hash) }
        END { exit !(count == 1 && valid) }
    ' "$work/checksums" || fail "SHA256 verification failed for $archive"

    # Only materialize the two expected files under our own private paths.
    tar -xOzf "$work/archive" lazyclash > "$work/lazyclash"
    tar -xOzf "$work/archive" install.sh > "$work/install.sh"
    if [ ! -s "$work/install.sh" ] || [ ! -s "$work/lazyclash" ]; then
        fail 'Incomplete archive.'
    fi
    chmod 755 "$work/lazyclash"
    installed_version=$("$work/lazyclash" --version </dev/null)
    [ "$installed_version" = "$version" ] || fail 'The binary does not match the requested version.'
    sh "$work/install.sh" </dev/null
}

# Do not begin installation until the shell has received the whole function.
main "$@"
