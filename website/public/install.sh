#!/bin/sh
# Download one Linux release. The verified archive owns the actual installation.
set -eu

fail() {
    printf 'lazyclash: %s\n' "$*" >&2
    exit 1
}

valid_mirror() {
    # Only HTTPS prefixes, without credentials, query strings or fragments.
    case "$1" in *[!a-zA-Z0-9./:_~-]*) return 1 ;; esac
    printf '%s\n' "$1" | LC_ALL=C grep -Eq '^https://[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?(:[0-9]{1,5})?(/.*)?$'
}

choose_source() {
    # stdin carries the script in curl | sh. Never take a choice from it.
    while :; do
        printf '%s\n' 'Download failed. Choose a source for this installation:' \
            '  1. Retry GitHub directly' '  2. gh-proxy.org' '  3. ghproxy.net' \
            '  4. Custom HTTPS mirror' '  5. Cancel' \
            'Only choose a trusted mirror. It may supply both the archive and its checksum.' >&2
        printf 'Choice [1]: ' >&2
        IFS= read -r choice || fail 'Installation cancelled.'
        case "$choice" in
            1|'') mirror='' ;;
            2) mirror=https://gh-proxy.org/ ;;
            3) mirror=https://ghproxy.net/ ;;
            4)
                printf 'HTTPS mirror prefix: ' >&2
                IFS= read -r prefix || fail 'Installation cancelled.'
                if ! valid_mirror "$prefix"; then
                    printf 'Invalid HTTPS mirror prefix.\n' >&2
                    continue
                fi
                mirror=${prefix%/}/ ;;
            5|q|Q) fail 'Installation cancelled.' ;;
            *) continue ;;
        esac
        return 0
    done
}

download() {
    # Prefer an independent checksum even when a mirror was explicitly chosen.
    source=$mirror
    if [ "${3:-}" = checksum ]; then source=''; fi
    while :; do
        if status=$(curl -qfsSL --globoff --proto '=https' --proto-redir '=https' \
            --connect-timeout 8 --max-time 180 --write-out '%{http_code}' \
            --output "$2" "$source$1" </dev/null); then
            return 0
        else
            error=$?
        fi
        # Local I/O, certificate failures and missing releases are terminal.
        case "$error:$status" in
            5:*|6:*|7:*|16:*|18:*|28:*|35:*|52:*|55:*|56:*|92:*|22:403|22:429|22:5??) ;;
            *) fail "Could not download $1" ;;
        esac
        if [ "$source" = "$mirror" ]; then
            [ -t 2 ] && [ "$interactive" = yes ] && ( : </dev/tty ) 2>/dev/null ||
                fail "Could not download $1. Retry with --mirror https://HOST/ or install offline."
            choose_source </dev/tty
        else
            printf 'GitHub unavailable. Using the selected mirror for checksums.\n' >&2
        fi
        source=$mirror
    done
}

main() {
    uid=$(command -p id -u)
    if [ "$uid" = 0 ]; then
        # Never stage or execute a privileged download in the caller's HOME.
        export PATH=/usr/bin:/bin HOME=/root
    fi
    mirror=''
    interactive=yes
    while [ "$#" -gt 0 ]; do
        case "$1" in
            --mirror)
                valid_mirror "${2:-}" || fail 'Expected --mirror https://HOST/'
                mirror=${2%/}/
                shift 2 ;;
            --non-interactive) interactive=no; shift ;;
            *) break ;;
        esac
    done
    [ "$#" -le 1 ] || fail 'Usage: sh install.sh [--mirror https://HOST/] [--non-interactive] [vMAJOR.MINOR.PATCH]'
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
    download "$url/lazyclash_${version}_SHA256SUMS" "$work/checksums" checksum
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
