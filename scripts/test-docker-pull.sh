#!/usr/bin/env bash
# Tests scripts/docker-pull.sh against a fake docker.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp="$(mktemp -d)"
trap 'rm -rf "${tmp}"' EXIT
log="${tmp}/log"
# The fake fails its first FAKE_FAILURES calls and records every call.
cat > "${tmp}/docker" <<'FAKE'
#!/usr/bin/env bash
echo "$*" >> "${FAKE_LOG}"
[[ "$(wc -l < "${FAKE_LOG}")" -gt "${FAKE_FAILURES}" ]]
FAKE
chmod +x "${tmp}/docker"
export PATH="${tmp}:${PATH}" DOCKER_PULL_DELAY=0 FAKE_LOG="${log}"

fail() {
  echo "test-docker-pull: $*" >&2
  exit 1
}
pull() { # pull FAILURES ARGS...
  export FAKE_FAILURES="$1"
  shift
  : > "${log}"
  bash scripts/docker-pull.sh "$@" 2> "${tmp}/stderr"
}
expect_calls() {
  local got
  got="$(wc -l < "${log}" | tr -d ' ')"
  [[ "${got}" == "$1" ]] || fail "$2: ${got} calls, want $1"
}

pull 0 alpine:3 || fail "a working registry: failed"
expect_calls 1 "a working registry"
[[ "$(< "${log}")" == "pull --quiet alpine:3" ]] || fail "arguments: $(< "${log}")"

pull 4 --platform linux/arm64 alpine:3 || fail "the fifth attempt: failed"
expect_calls 5 "the fifth attempt"
[[ "$(head -n 1 "${log}")" == "pull --quiet --platform linux/arm64 alpine:3" ]] ||
  fail "arguments with a platform: $(head -n 1 "${log}")"

if pull 5 alpine:3; then
  fail "a dead registry: succeeded"
fi
expect_calls 5 "a dead registry"
grep -q 'gave up after 5 attempts: alpine:3' "${tmp}/stderr" || fail "a dead registry: no message"

echo "test-docker-pull: ok"
