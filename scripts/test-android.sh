#!/usr/bin/env bash
# Run the Android binary on the connected device or emulator the way an app
# does (a foreground child with its own state directory), send a request
# through it by host name, and stop it.
#
# Usage: scripts/test-android.sh {BINARY}
set -euo pipefail

if [ $# -ne 1 ]; then
  echo "usage: test-android.sh {BINARY}" >&2
  exit 2
fi
bin="$1"
dir=/data/local/tmp/netivri-test
port=7891

on_device() { adb shell "cd ${dir} && $*"; }

adb shell "rm -rf ${dir} && mkdir -p ${dir}/home"
adb push "${bin}" "${dir}/netivri" > /dev/null
on_device chmod 755 netivri
on_device ./netivri version --json

# Not through on_device: "cd && command &" would leave a subshell that holds the
# output of adb open, and adb would never return.
adb shell "cd ${dir}; NETIVRI_LOG_STDERR=1 nohup ./netivri up --foreground --port ${port} \
  --home home --json > up.json 2> up.log < /dev/null &"
trap 'on_device cat up.json up.log || true' ERR

for _ in $(seq 1 30); do
  if on_device ./netivri status --home home --json; then break; fi
  sleep 1
done
on_device ./netivri status --home home --json | grep -q '"angel": *"running"'

# The host name goes to the proxy, so this also covers DNS on the device.
adb forward "tcp:${port}" "tcp:${port}"
curl --fail --silent --show-error --output /dev/null --retry 3 --retry-all-errors --max-time 30 \
  --proxy "socks5h://127.0.0.1:${port}" https://example.org/

# Changes made by another process reach the running one.
on_device ./netivri account add app --exit direct --home home --json
on_device ./netivri account list --home home --json | grep -q '"app"'

on_device ./netivri down --home home --json
if on_device ./netivri status --home home --json; then
  echo "the service still answers after down" >&2
  exit 1
fi
