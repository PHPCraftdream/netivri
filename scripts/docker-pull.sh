#!/usr/bin/env bash
# Pulls an image before `docker run` needs it, retrying: a registry answers 5xx
# now and then, and that must not fail the whole run.
# Usage: bash scripts/docker-pull.sh [--platform PLATFORM] IMAGE
# DOCKER_PULL_DELAY: the wait grows by this many seconds per failure (15).
set -euo pipefail
attempts=5
delay="${DOCKER_PULL_DELAY:-15}"
for ((attempt = 1; ; attempt++)); do
  if docker pull --quiet "$@"; then
    exit 0
  fi
  if ((attempt == attempts)); then
    echo "docker-pull: gave up after ${attempts} attempts: $*" >&2
    exit 1
  fi
  echo "docker-pull: attempt ${attempt} failed, retrying in $((attempt * delay))s" >&2
  sleep "$((attempt * delay))"
done
