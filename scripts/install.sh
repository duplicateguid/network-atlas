#!/bin/sh
# Installs a built network-atlas to ~/bin and has the user service run it.
# Usage: install.sh <built program>. `task dev` calls it after the tests.
set -eu

program=$1
target="$HOME/bin/network-atlas"
config_home="${XDG_CONFIG_HOME:-$HOME/.config}"
config="$config_home/network-atlas/config.yaml"
unit="$config_home/systemd/user/network-atlas.service"

# `daemon install` stores the data directory again, as network-data below --root.
# Name the one in use, so that a run from a worktree does not start an empty atlas.
data_directory() {
  [ -f "$config" ] || return 0
  sed -n "s/^data_root:[[:space:]]*//p" "$config" | sed "s/[[:space:]]*$//; s/^[\"']//; s/[\"']$//"
}

# The main checkout, also when this is one of its worktrees.
main_checkout() {
  dirname "$(git -C "$(dirname "$0")" rev-parse --path-format=absolute --git-common-dir)"
}

runs_target() { [ -f "$unit" ] && grep -qF "ExecStart=\"$target\" daemon foreground" "$unit"; }

root=
if ! runs_target; then
  data=$(data_directory)
  case $data in
    /*/network-data) root=${data%/network-data} ;;
    /*)
      echo "The service would move its data from $data to a directory named network-data." >&2
      echo "Nothing was installed. Set data_root in $config to a path that ends in /network-data." >&2
      exit 1 ;;
    *) root=$(main_checkout) ;;
  esac
fi

# A rename is atomic, and works while the program it replaces is running.
mkdir -p "$HOME/bin"
fresh="$target.new.$$"
trap 'rm -f "$fresh"' EXIT
cp "$program" "$fresh"
chmod 755 "$fresh"
mv -f "$fresh" "$target"
echo "Installed $("$target" --version) to $target"

if [ -n "$root" ]; then
  echo "Pointing the service at $target, with its data in $root/network-data"
  "$target" daemon install --root "$root"
fi
# `daemon install` starts the service, which does nothing to one that is running.
"$target" daemon restart
"$target" daemon status

case ":$PATH:" in
  *":$HOME/bin:"*) ;;
  *) echo "Add $HOME/bin to your PATH to run network-atlas by name." ;;
esac
