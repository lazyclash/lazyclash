#!/bin/sh
# Install a trusted, unpacked Linux release. Scope follows the effective UID.
set -eu

fail() {
    printf 'lazyclash: %s\n' "$*" >&2
    exit 1
}

# Validate each parent before creating anything beneath it. Never take over
# a writable prefix, follow a link, or change permissions on existing paths.
protected() {
    path=$1
    [ ! -L "$path" ] && [ "$(stat -c %u -- "$path")" = 0 ] ||
        fail "Expected a root-owned, non-symlink path: $path"
    mode=$(stat -c %a -- "$path")
    [ $((0$mode & 022)) -eq 0 ] || fail "Group or others can write to $path"
}

uid=$(command -p id -u)
if [ "$uid" = 0 ]; then
    export PATH=/usr/bin:/bin HOME=/root
fi
[ "$(uname -s)" = Linux ] || fail 'Only Linux is supported.'
source_dir=$(CDPATH='' cd -P -- "$(dirname -- "$0")" && pwd)
src=$source_dir/lazyclash
[ -f "$src" ] && [ ! -L "$src" ] || fail 'Missing or invalid lazyclash binary.'

if [ "$uid" = 0 ]; then
    umask 022
    dest_dir=/usr/local/bin
    protected /
    protected /usr
    for dir in /usr/local "$dest_dir"; do
        if [ ! -e "$dir" ] && [ ! -L "$dir" ]; then
            mkdir -m 0755 -- "$dir"
        fi
        [ -d "$dir" ] || fail "Expected a directory: $dir"
        protected "$dir"
    done
    if [ -e "$dest_dir/lazyclash" ] || [ -L "$dest_dir/lazyclash" ]; then
        protected "$dest_dir/lazyclash"
        [ -f "$dest_dir/lazyclash" ] || fail 'Expected a regular file at the system destination.'
    fi
else
    case "${HOME:-}" in
        /*) dest_dir=$HOME/.local/bin ;;
        *) fail 'HOME must be an absolute path.' ;;
    esac
    mkdir -p -- "$dest_dir"
fi

stage=$(mktemp "$dest_dir/.lazyclash.XXXXXXXX")
trap 'rm -f -- "$stage"' EXIT
trap 'exit 1' HUP INT TERM
install -m 0755 -- "$src" "$stage"
if [ "$uid" = 0 ]; then
    chown 0:0 "$stage"
fi
# Check the exact copy that will be published, before replacing any working client.
"$stage" --help </dev/null >/dev/null
mv -fT -- "$stage" "$dest_dir/lazyclash"
printf 'Installed %s\n' "$dest_dir/lazyclash"
if [ "$uid" = 0 ]; then
    echo 'System-wide install. Run /usr/local/bin/lazyclash as the user who will manage the instance.'
    exit 0
fi
# The installer cannot change its parent shell. Keep PATH edits opt-in and
# preserve command precedence if another copy is already installed.
found=$(command -v lazyclash || :)
case "$found" in
    "$dest_dir/lazyclash") echo 'Run lazyclash to get started.' ;;
    '')
        echo 'Run ~/.local/bin/lazyclash to get started.'
        echo 'To add ~/.local/bin to PATH, use the command for your shell:'
        echo '  Bash/Zsh: export PATH="$PATH:$HOME/.local/bin"'
        echo '  Fish:     fish_add_path --path --append "$HOME/.local/bin"'
        ;;
    *) echo 'Another lazyclash is first on PATH. Run ~/.local/bin/lazyclash to use this installation.' ;;
esac
if [ ! -t 0 ]; then
    echo 'No interactive shell detected. The terminal proxy switch can set up the hook on first use.'
    exit 0
fi
# Keep the interactive shell as the binary's parent for verified shell detection.
exec "$dest_dir/lazyclash" __shell install
