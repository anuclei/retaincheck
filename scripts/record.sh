#!/usr/bin/env bash
# record.sh: run a command, record the LLM API requests it makes, and report
# what the provider keeps from them.
#
#   scripts/record.sh -- python my_app.py
#
# It starts a local recording proxy (mitmproxy) in front of each provider,
# points the command at it through the environment variables the official
# SDKs read, runs the command, scans what was recorded with retaincheck, and
# deletes the recording.
#
# The recording holds your API key and your prompts. It is written to a
# private temporary directory and removed when the script exits, unless you
# ask to keep it with --keep.
set -euo pipefail

usage() {
  cat >&2 <<'USAGE'
Usage: scripts/record.sh [--keep FILE] [--port N] [SCAN FLAGS] -- COMMAND [ARGS...]

  --keep FILE   keep the recording (a HAR file) instead of deleting it.
                It contains your API key and your prompts.
  --port N      first of two local ports to listen on (default 8089)
  SCAN FLAGS    passed to "retaincheck scan"; default is --standard.
                Example: --declare api.anthropic.com=legacy-zdr
                         --fact api.anthropic.com:workspace-retention=zdr

The command is run with ANTHROPIC_BASE_URL and OPENAI_BASE_URL set, which the
official Anthropic and OpenAI SDKs read. A client that ignores them is not
recorded; set its base URL yourself to the addresses this script prints.

Needs: bash, mitmproxy (mitmdump), and retaincheck (or Go, to run it from
this repository).
USAGE
  exit 2
}

keep=""
port=8089
scan_args=()
while [ $# -gt 0 ]; do
  case "$1" in
    --) shift; break ;;
    --keep) [ $# -ge 2 ] || usage; keep="$2"; shift 2 ;;
    --port) [ $# -ge 2 ] || usage; port="$2"; shift 2 ;;
    -h|--help) usage ;;
    *) scan_args+=("$1"); shift ;;
  esac
done
[ $# -gt 0 ] || usage
[ ${#scan_args[@]} -gt 0 ] || scan_args=(--standard)
case "$port" in ''|*[!0-9]*) echo "record.sh: --port must be a number" >&2; exit 2 ;; esac

here="$(cd "$(dirname "$0")/.." && pwd)"

# Find mitmdump: on PATH, or through uv if that is installed.
if command -v mitmdump >/dev/null 2>&1; then
  mitm=(mitmdump)
elif command -v uv >/dev/null 2>&1; then
  mitm=(uv tool run --from mitmproxy mitmdump)
else
  echo "record.sh: mitmproxy is not installed. See https://mitmproxy.org (for example: brew install mitmproxy, or pipx install mitmproxy)." >&2
  exit 2
fi

# Find retaincheck: $RETAINCHECK, on PATH, or built from this repository.
if [ -n "${RETAINCHECK:-}" ]; then
  rc=("$RETAINCHECK")
elif command -v retaincheck >/dev/null 2>&1; then
  rc=(retaincheck)
elif command -v go >/dev/null 2>&1 && [ -f "$here/go.mod" ]; then
  rc=() # built below, once the working directory exists
else
  echo "record.sh: retaincheck is not installed. Run: go install github.com/anuclei/retaincheck@latest" >&2
  exit 2
fi

work="$(mktemp -d)"
chmod 700 "$work"
har="$work/capture.har"
if [ ${#rc[@]} -eq 0 ]; then
  go build -C "$here" -o "$work/retaincheck" .
  rc=("$work/retaincheck")
fi
proxy_pid=""
cleanup() {
  if [ -n "$proxy_pid" ] && kill -0 "$proxy_pid" 2>/dev/null; then
    kill -INT "$proxy_pid" 2>/dev/null || true
    wait "$proxy_pid" 2>/dev/null || true
  fi
  rm -rf "$work"
}
trap cleanup EXIT

port_a="$port"
port_o=$((port + 1))
"${mitm[@]}" --listen-host 127.0.0.1 \
  --mode "reverse:https://api.anthropic.com@$port_a" \
  --mode "reverse:https://api.openai.com@$port_o" \
  --set hardump="$har" -q >"$work/proxy.log" 2>&1 &
proxy_pid=$!

# Wait until both ports answer, or the proxy has died.
ready=""
for _ in $(seq 1 60); do
  if ! kill -0 "$proxy_pid" 2>/dev/null; then break; fi
  if (exec 3<>"/dev/tcp/127.0.0.1/$port_a") 2>/dev/null && (exec 3<>"/dev/tcp/127.0.0.1/$port_o") 2>/dev/null; then
    ready=yes; break
  fi
  sleep 0.5
done
if [ -z "$ready" ]; then
  echo "record.sh: the recording proxy did not start on ports $port_a and $port_o. Its output:" >&2
  sed 's/^/  /' "$work/proxy.log" >&2 || true
  exit 2
fi

echo "record.sh: recording. Anthropic -> http://127.0.0.1:$port_a   OpenAI -> http://127.0.0.1:$port_o/v1" >&2
set +e
ANTHROPIC_BASE_URL="http://127.0.0.1:$port_a" OPENAI_BASE_URL="http://127.0.0.1:$port_o/v1" "$@"
cmd_status=$?
set -e
echo "record.sh: the command exited with status $cmd_status" >&2

# mitmdump writes the HAR file when it exits.
kill -INT "$proxy_pid" 2>/dev/null || true
wait "$proxy_pid" 2>/dev/null || true
proxy_pid=""

# No request in the recording means the command never went through the proxy.
if [ ! -s "$har" ] || ! grep -q '"request"' "$har"; then
  echo "record.sh: nothing was recorded. The command may not read ANTHROPIC_BASE_URL or OPENAI_BASE_URL; set its base URL to the addresses above." >&2
  exit 3
fi

# Scan from inside the working directory, so the report names the recording
# "capture.har" and not a long temporary path.
case "${rc[0]}" in
  */*) rc[0]="$(cd "$(dirname "${rc[0]}")" && pwd)/$(basename "${rc[0]}")" ;;
esac
set +e
(cd "$work" && "${rc[@]}" scan capture.har "${scan_args[@]}")
scan_status=$?
set -e

if [ -n "$keep" ]; then
  mv "$har" "$keep"
  chmod 600 "$keep"
  echo "record.sh: kept the recording at $keep. It contains your API key and your prompts." >&2
fi
exit "$scan_status"
