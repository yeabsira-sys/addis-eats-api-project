#!/usr/bin/env bash
# Starts the API, waits for readiness, sends SIGTERM and asserts a clean drain
# within 20 seconds. Run last: it starts and stops its own server on a spare port.
set -euo pipefail

cd "$(dirname "$0")/.."
PORT="${PORT:-18080}"
work="$(mktemp -d)"
trap 'rm -rf "$work"; if [ -n "${pid:-}" ] && kill -0 "$pid" 2>/dev/null; then kill -9 "$pid" 2>/dev/null || true; fi' EXIT

go build -o "$work/server" ./cmd/api
JWT_SECRET="${JWT_SECRET:-shutdown-probe-secret-16chars}" \
PORT="$PORT" ENV=development UPLOAD_DIR="$work/uploads" \
"$work/server" >"$work/server.log" 2>&1 &
pid=$!

for i in $(seq 1 50); do
  if curl -fsS "http://127.0.0.1:$PORT/v1/health" >/dev/null 2>&1; then break; fi
  if ! kill -0 "$pid" 2>/dev/null; then echo "server exited early"; cat "$work/server.log"; exit 1; fi
  sleep 0.2
done
curl -fsS "http://127.0.0.1:$PORT/v1/health" >/dev/null || { echo "server never became ready"; cat "$work/server.log"; exit 1; }

start=$(date +%s)
kill -TERM "$pid"
for i in $(seq 1 200); do
  if ! kill -0 "$pid" 2>/dev/null; then break; fi
  sleep 0.1
done
if kill -0 "$pid" 2>/dev/null; then echo "FAIL: server did not exit within 20s"; cat "$work/server.log"; exit 1; fi
wait "$pid"; code=$?
elapsed=$(( $(date +%s) - start ))
if [ "$code" -ne 0 ]; then echo "FAIL: exit code $code"; cat "$work/server.log"; exit 1; fi
if ! grep -q "server stopped gracefully" "$work/server.log"; then echo "FAIL: graceful log line missing"; cat "$work/server.log"; exit 1; fi
pid=""
echo "PASS: clean shutdown in ${elapsed}s (exit 0)"
