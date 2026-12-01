#!/bin/sh
set -eu
umask 077

if [ "$#" -ne 1 ] || [ ! -f "$1" ]; then
    echo "Usage: $0 /path/to/mu-server" >&2
    exit 2
fi

deploy_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
config_root=${XDG_CONFIG_HOME:-"$HOME/.config"}
config_dir=$config_root/mu-server
unit_dir=$config_root/systemd/user
bin_dir=$HOME/.local/bin
mkdir -p "$config_dir" "$unit_dir" "$bin_dir"
chmod 0700 "$config_dir"

# Publish the token only after generation succeeds. Parallel installs keep
# the same token and upgrades reuse it.
token=$config_dir/token
stage_bin=$(mktemp -d "$bin_dir/.mu-install.XXXXXX")
stage_token=''
stage_unit=''
cleanup() {
    rm -rf -- "$stage_bin"
    if [ -n "$stage_token" ]; then rm -f -- "$stage_token"; fi
    if [ -n "$stage_unit" ]; then rm -f -- "$stage_unit"; fi
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
if [ ! -e "$token" ]; then
    stage_token=$(mktemp "$config_dir/.token.XXXXXX")
    openssl rand -hex 32 >"$stage_token"
    ln -- "$stage_token" "$token" || test -s "$token"
fi
if [ ! -s "$token" ]; then
    echo "Empty token at $token. Supply the notebook's token before starting Mu." >&2
    exit 1
fi
chmod 0600 "$token"

# Rename on the destination filesystem so an upgrade can replace a running binary.
install -m 0755 -- "$1" "$stage_bin/mu-server"
stage_unit=$(mktemp "$unit_dir/.mu-server.XXXXXX")
install -m 0644 -- "$deploy_dir/mu-server.service" "$stage_unit"
mv -fT -- "$stage_bin/mu-server" "$bin_dir/mu-server"
mv -fT -- "$stage_unit" "$unit_dir/mu-server.service"
printf 'Installed %s and %s\n' "$bin_dir/mu-server" "$unit_dir/mu-server.service"
