#!/usr/bin/env bash
# Kills whatever is on the servers' ports (the gateway's and each service's),
# e.g. servers left running from an earlier start, so a fresh start gets every
# port back. serve.sh and start.sh run it before starting the gateway.
#
#   bash free-ports.sh             the servers' ports
#   bash free-ports.sh 9000 9001   others
set -uo pipefail

# The gateway's first, so it's gone before its services and can't restart them;
# then the services' (preferredPort in api-gateway/services.go)
if [[ $# -gt 0 ]]; then
    ports=("$@")
else
    ports=("${PORT:-8000}" 8001 8002 8004)
fi

# PIDs listening on a port: lsof on macOS (and Linux if installed), else ss
listeners() {
    if command -v lsof >/dev/null; then
        lsof -t -iTCP:"$1" -sTCP:LISTEN 2>/dev/null
    else
        ss -Hltnp "sport = :$1" 2>/dev/null | grep -o 'pid=[0-9]*' | cut -d= -f2
    fi | sort -u
}

# Find them all first, then kill them all at once
pids=()
for port in "${ports[@]}"; do
    for pid in $(listeners "$port"); do
        echo "free-ports.sh: port $port is in use by $(ps -o pid=,args= -p "$pid"), killing it"
        pids+=("$pid")
    done
done
[[ ${#pids[@]} -eq 0 ]] && exit 0
kill -9 "${pids[@]}" 2>/dev/null
sleep 1

busy=()
for port in "${ports[@]}"; do
    [[ -n "$(listeners "$port")" ]] && busy+=("$port")
done
if [[ ${#busy[@]} -gt 0 ]]; then
    echo "free-ports.sh: still in use: ${busy[*]}" >&2
    exit 1
fi
