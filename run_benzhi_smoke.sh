#!/usr/bin/env bash
set -euo pipefail

project_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
temporary_dir="$(mktemp -d)"
server_pid=""
port="${BENZHI_SMOKE_PORT:-18089}"
base_url="http://127.0.0.1:$port"

cleanup() {
  if [[ -n "$server_pid" ]] && kill -0 "$server_pid" 2>/dev/null; then
    kill "$server_pid"
    wait "$server_pid" 2>/dev/null || true
  fi
  if [[ -d "$temporary_dir" ]]; then
    rm -r -- "$temporary_dir"
  fi
}
trap cleanup EXIT INT TERM

cd "$project_dir"
go build -trimpath -o "$temporary_dir/leo-arbiter" ./cmd/server

start_server() {
  "$temporary_dir/leo-arbiter" \
    -db "$temporary_dir/smoke.db" \
    -listen "127.0.0.1:$port" \
    -scan-interval 100ms \
    >"$temporary_dir/server.log" 2>&1 &
  server_pid=$!
}

wait_ready() {
  local response=""
  for _ in {1..80}; do
    if response="$(curl --silent --show-error --fail "$base_url/health/ready" 2>/dev/null)"; then
      [[ "$response" == *'"status":"ready"'* ]] && return 0
    fi
    sleep 0.05
  done
  echo "service did not become ready" >&2
  sed -n '1,120p' "$temporary_dir/server.log" >&2
  return 1
}

start_server
wait_ready

now_seconds="$(date +%s)"
collect_ns=$((now_seconds * 1000000000 - 1000000000))
deadline_ns=$((now_seconds * 1000000000 + 60000000000))
uplink_ns=$((now_seconds * 1000000000 + 180000000000))
create_response="$(curl --silent --show-error --fail \
  -X POST \
  -H 'Content-Type: application/json' \
  -d "{\"event_id\":\"SMOKE-LEO-001\",\"primary_satellite_id\":\"SAT-A\",\"secondary_satellite_id\":\"SAT-B\",\"collect_from_ns\":$collect_ns,\"decision_deadline_ns\":$deadline_ns,\"uplink_end_ns\":$uplink_ns,\"forecast_max_age_ns\":120000000000,\"authorization_threshold_ppb\":100000,\"max_reevaluations\":2}" \
  "$base_url/api/v1/events")"
[[ "$create_response" == *'"event_id":"SMOKE-LEO-001"'* ]]
[[ "$create_response" == *'"state":"COLLECTING"'* ]]

kill "$server_pid"
wait "$server_pid"
server_pid=""

start_server
wait_ready
recovered_response="$(curl --silent --show-error --fail \
  "$base_url/api/v1/events/SMOKE-LEO-001")"
[[ "$recovered_response" == *'"event_id":"SMOKE-LEO-001"'* ]]
[[ "$recovered_response" == *'"version":1'* ]]

console_response="$(curl --silent --show-error --fail "$base_url/")"
[[ "$console_response" == *'低轨星窗避碰裁决台'* ]]

echo "benzhi smoke passed: HTTP, SQLite restart recovery, and embedded console"

