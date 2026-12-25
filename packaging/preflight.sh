#!/bin/sh
# Read-only preflight shared by the npm launcher and the generated Linux Cask.
# Never execute a discovered command, even to ask for its version.
set -eu

case "$1" in
    npm)
        [ "${npm_config_global:-}" = true ] || exit 0
        target=${npm_config_global_prefix:-${npm_config_prefix:-}}/bin/lazyclash
        search=$PATH ;;
    Homebrew)
        target=$2/bin/lazyclash
        search=${HOMEBREW_PATH:-$PATH} ;;
    *) exit 2 ;;
esac
[ "${LAZYCLASH_ALLOW_MULTIPLE:-}" != 1 ] || exit 0

message() {
    case "${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}" in
        [zZ][hH]|[zZ][hH][_.@-]*) printf '%s\n' "$2" ;;
        *) printf '%s\n' "$1" ;;
    esac
}

search="${target%/*}:$search:/usr/local/bin:/home/linuxbrew/.linuxbrew/bin"
[ -z "${HOME:-}" ] || search="$search:$HOME/.local/bin"
[ -z "${HOMEBREW_PREFIX:-}" ] || search="$search:$HOMEBREW_PREFIX/bin"
[ -z "${npm_config_prefix:-}" ] || search="$search:$npm_config_prefix/bin"
# Keep spaces and wildcard characters literal when scanning PATH.
set -f
IFS=:
for dir in $search; do
    case "$dir" in /*) ;; *) continue ;; esac
    entry=${dir%/}/lazyclash
    [ -f "$entry" ] && [ -x "$entry" ] || continue
    resolved=$entry
    if [ -L "$entry" ]; then
        resolved=$(command -p readlink -f -- "$entry" 2>/dev/null || printf '%s' "$entry")
    fi
    case "$resolved" in
        */node_modules/lazyclash/*|*/node_modules/@nelvko/lazyclash-linux-*/*) via=npm ;;
        */Caskroom/lazyclash/*|*/Cellar/lazyclash/*) via=Homebrew ;;
        "${HOME:-}/.local/bin/lazyclash"|/usr/local/bin/lazyclash) via=$(message 'standard path' '标准路径') ;;
        *) via=$(message 'other location' '其他位置') ;;
    esac
    [ "$via" = "$1" ] && [ "$entry" -ef "$target" ] && continue
    display=$(printf '%s' "$entry" | LC_ALL=C command -p tr -d '[:cntrl:]')
    message "Found lazyclash ($via): $display" "检测到已有 lazyclash（${via}）：$display" >&2
    message 'Use the existing installation or uninstall it first to switch channels.' \
        '请直接使用现有版本。如需更换安装方式，请先用原渠道卸载。' >&2
    # Do not strand an existing installation by blocking its updates.
    if [ -f "$target" ] && [ -x "$target" ] && ! [ "$entry" -ef "$target" ]; then
        exit 0
    fi
    exit 1
done
exit 0
