#!/usr/bin/env bash
# record.sh: run a command, record the LLM API requests it makes, and report
# what the provider keeps from them.
#
#   scripts/record.sh -- python my_app.py
#
# It starts a local recording proxy (mitmproxy) in front of each provider
# retaincheck has rules for, points the command at it through the environment
# variables the official SDKs read, runs the command, scans what was recorded
# with retaincheck, and deletes the recording.
#
# Every proxy's address is also given to the command as RETAINCHECK_URL_<NAME>,
# for a client whose SDK reads no base-URL variable.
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
  --port N      first of five local ports to listen on (default 8089)
  SCAN FLAGS    passed to "retaincheck scan"; default is --standard.
                Example: --declare api.anthropic.com=legacy-zdr
                         --fact api.anthropic.com:workspace-retention=zdr

One proxy is started for each provider. The command is run with these set:

  provider     set for its SDK        always set
  Anthropic    ANTHROPIC_BASE_URL     RETAINCHECK_URL_ANTHROPIC
  OpenAI       OPENAI_BASE_URL        RETAINCHECK_URL_OPENAI
  Grok         (none reads one)       RETAINCHECK_URL_GROK
  TypeSafe     TYPESAFE_BASE_URL      RETAINCHECK_URL_TYPESAFE
  Cloudflare   CLOUDFLARE_BASE_URL    RETAINCHECK_URL_CLOUDFLARE

A client that reads none of these is not recorded: pass it the
RETAINCHECK_URL_ value as its base URL. The Grok SDKs take a base URL only in
code, and the Python one speaks gRPC, which this cannot record.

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

# One line per provider: name, the host to record, the path its SDK expects on
# the end of a base URL, and the variable that SDK reads (or "-" for none).
# Plain parallel lists, because the bash macOS ships has no associative arrays.
names=(ANTHROPIC OPENAI GROK TYPESAFE CLOUDFLARE)
upstreams=(api.anthropic.com api.openai.com api.grok.com api.typesafe.ai api.cloudflare.com)
suffixes=("" /v1 /v1 "" /client/v4)
sdk_vars=(ANTHROPIC_BASE_URL OPENAI_BASE_URL - TYPESAFE_BASE_URL CLOUDFLARE_BASE_URL)

modes=()
cmd_env=()
last_port=$((port + ${#names[@]} - 1))
for i in "${!names[@]}"; do
  p=$((port + i))
  url="http://127.0.0.1:$p${suffixes[$i]}"
  modes+=(--mode "reverse:https://${upstreams[$i]}@$p")
  cmd_env+=("RETAINCHECK_URL_${names[$i]}=$url")
  if [ "${sdk_vars[$i]}" != "-" ]; then cmd_env+=("${sdk_vars[$i]}=$url"); fi
done

"${mitm[@]}" --listen-host 127.0.0.1 "${modes[@]}" \
  --set hardump="$har" -q >"$work/proxy.log" 2>&1 &
proxy_pid=$!

# Wait until every port answers, or the proxy has died.
ready=""
for _ in $(seq 1 60); do
  if ! kill -0 "$proxy_pid" 2>/dev/null; then break; fi
  ready=yes
  for i in "${!names[@]}"; do
    if ! (exec 3<>"/dev/tcp/127.0.0.1/$((port + i))") 2>/dev/null; then ready=""; break; fi
  done
  if [ -n "$ready" ]; then break; fi
  sleep 0.5
done
if [ -z "$ready" ]; then
  echo "record.sh: the recording proxy did not start on ports $port to $last_port. Its output:" >&2
  sed 's/^/  /' "$work/proxy.log" >&2 || true
  exit 2
fi

echo "record.sh: recording. Each provider's local address, and the variables set to it:" >&2
for i in "${!names[@]}"; do
  also=""
  if [ "${sdk_vars[$i]}" != "-" ]; then also=", ${sdk_vars[$i]}"; fi
  printf 'record.sh:   %-18s http://127.0.0.1:%s%-11s RETAINCHECK_URL_%s%s\n' \
    "${upstreams[$i]}" "$((port + i))" "${suffixes[$i]}" "${names[$i]}" "$also" >&2
done
set +e
env "${cmd_env[@]}" "$@"
cmd_status=$?
set -e
echo "record.sh: the command exited with status $cmd_status" >&2

# mitmdump writes the HAR file when it exits.
kill -INT "$proxy_pid" 2>/dev/null || true
wait "$proxy_pid" 2>/dev/null || true
proxy_pid=""

# No request in the recording means the command never went through the proxy.
if [ ! -s "$har" ] || ! grep -q '"request"' "$har"; then
  echo "record.sh: nothing was recorded. The command may not read any of the variables above; set its base URL to one of the addresses." >&2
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
