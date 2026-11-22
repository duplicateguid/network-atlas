#!/usr/bin/env bash
set -uo pipefail

output_root=${1:-"$PWD/network-data"}
timestamp=$(date +%Y%m%d-%H%M%S)
destination="${output_root%/}/$timestamp"

if ! mkdir -p "$destination"; then
  printf 'Unable to create output directory: %s\n' "$destination" >&2
  exit 1
fi
destination=$(cd "$destination" && pwd)

printf 'Network discovery output: %s\n' "$destination"
printf 'Only private, directly connected IPv4 subnets receive host-discovery probes.\n'

run_capture() {
  local name=$1
  shift
  local output="$destination/$name.txt"

  if ! command -v "$1" >/dev/null 2>&1; then
    printf 'Unavailable command: %s\n' "$1" > "$output"
    printf 'Skipped %-28s (%s is unavailable)\n' "$name" "$1"
    return
  fi

  {
    printf 'Command:'
    printf ' %q' "$@"
    printf '\nStarted: %s\n\n' "$(date --iso-8601=seconds)"
  } > "$output"

  "$@" >> "$output" 2>&1
  local status=$?
  printf '\nExit status: %d\nFinished: %s\n' "$status" "$(date --iso-8601=seconds)" >> "$output"
  printf 'Saved  %-28s (exit %d)\n' "$name.txt" "$status"
}

is_private_ipv4_network() {
  case "$1" in
    10.*|192.168.*|172.1[6-9].*|172.2[0-9].*|172.3[0-1].*) return 0 ;;
    *) return 1 ;;
  esac
}

{
  printf 'Collected: %s\n' "$(date --iso-8601=seconds)"
  printf 'Hostname: %s\n' "$(hostname)"
  printf 'Kernel: %s\n' "$(uname -srmo)"
  printf 'User: %s\n' "$(id -un)"
  printf 'Working directory: %s\n' "$PWD"
} > "$destination/metadata.txt"

run_capture ip-addresses ip -details address show
run_capture ip-links ip -details -s link show
run_capture ipv4-routes ip -4 route show
run_capture ipv6-routes ip -6 route show
run_capture ipv4-connected-routes ip -4 route show proto kernel scope link
run_capture ip-neighbors-before ip neigh show
run_capture nmcli-status nmcli -f DEVICE,TYPE,STATE,CONNECTION device status
run_capture nmcli-device-details nmcli device show
run_capture networkctl-status networkctl status --no-pager
run_capture local-sockets ss -tulpen
run_capture usb-devices lsusb
run_capture usb-tree lsusb -t
run_capture pci-devices lspci -nn
run_capture bluetooth-controller timeout 5s bluetoothctl show
run_capture bluetooth-paired timeout 5s bluetoothctl devices Paired
run_capture bluetooth-connected timeout 5s bluetoothctl devices Connected

mapfile -t subnets < <(awk '/^[0-9]/ {print $1}' "$destination/ipv4-connected-routes.txt" | sort -u)

if ((${#subnets[@]} == 0)); then
  printf 'No directly connected IPv4 subnets found.\n' > "$destination/nmap-discovery.txt"
else
  for subnet in "${subnets[@]}"; do
    safe_name=${subnet//\//_}
    if is_private_ipv4_network "$subnet"; then
      run_capture "nmap-$safe_name" nmap -sn -R --max-retries 1 --host-timeout 10s "$subnet"
    else
      printf 'Skipped non-private directly connected subnet: %s\n' "$subnet" > "$destination/nmap-$safe_name.txt"
      printf 'Skipped non-private subnet: %s\n' "$subnet"
    fi
  done
fi

run_capture ip-neighbors-after ip neigh show
run_capture mdns-services timeout 15s avahi-browse -art

if command -v avahi-resolve-address >/dev/null 2>&1; then
  address_output="$destination/mdns-address-names.txt"
  : > "$address_output"
  mapfile -t neighbor_addresses < <(awk '$1 ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ {print $1}' "$destination/ip-neighbors-after.txt" | sort -u)
  for address in "${neighbor_addresses[@]}"; do
    {
      printf 'Address: %s\n' "$address"
      timeout 2s avahi-resolve-address "$address" 2>&1
      printf 'Exit status: %d\n\n' "$?"
    } >> "$address_output"
  done
  printf 'Saved  %-28s (%d addresses)\n' "mdns-address-names.txt" "${#neighbor_addresses[@]}"
else
  printf 'Unavailable command: avahi-resolve-address\n' > "$destination/mdns-address-names.txt"
fi

shopt -s nullglob
output_files=("$destination"/*)
{
  printf 'Collection finished: %s\n' "$(date --iso-8601=seconds)"
  printf 'Files: %s\n' "${#output_files[@]}"
} > "$destination/collection-complete.txt"

printf 'Done. Raw data saved in %s\n' "$destination"
