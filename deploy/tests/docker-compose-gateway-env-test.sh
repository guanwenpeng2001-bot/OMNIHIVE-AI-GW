#!/bin/sh
set -eu

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
cd "$repo_root"

for compose_file in \
  deploy/docker-compose.yml \
  deploy/docker-compose.local.yml \
  deploy/docker-compose.standalone.yml \
  deploy/docker-compose.dev.yml
do
  # The example shows high-capacity tuning. Compose must keep the backend
  # defaults for unconfigured deployments.
  awk '
    NR == FNR {
      if ($0 !~ /^(GATEWAY|MODEL_CATALOG_REFRESH)_[A-Z0-9_]+=/) next
      separator = index($0, "=")
      key = substr($0, 1, separator - 1)
      value = substr($0, separator + 1)
      if (key == "GATEWAY_MAX_CONNS_PER_HOST") value = 1024
      if (key == "GATEWAY_MAX_IDLE_CONNS") value = 2560
      if (key == "GATEWAY_MAX_IDLE_CONNS_PER_HOST") value = 120
      expected[key] = "      - " key "=${" key ":-" value "}"
      next
    }
    /^[[:space:]]*-[[:space:]]*/ {
      key = $0
      sub(/^[[:space:]]*-[[:space:]]*/, "", key)
      sub(/[[:space:]]*=.*/, "", key)
      sub(/[[:space:]]+$/, "", key)
      if (key in expected) {
        seen[key]++
        if ($0 == expected[key]) correct[key]++
      }
    }
    END {
      for (key in expected) {
        if (seen[key] != 1 || correct[key] != 1) {
          printf "%s must pass %s with the expected fallback exactly once\n", FILENAME, key > "/dev/stderr"
          failed = 1
        }
      }
      exit failed
    }
  ' deploy/.env.example "$compose_file"
done

printf 'docker compose Gateway and model catalog refresh environment test passed\n'
