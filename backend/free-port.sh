#!/usr/bin/env bash
# Stops whatever listens on a TCP port, e.g. a gateway left running from an
# earlier start, so the gateway can take the port. serve.sh and start.sh run it
# before starting the gateway.
#
#   bash free-port.sh 8000
#
# Asks first (SIGTERM, which lets a gateway stop the services it started), and
# kills what's still running 10 seconds later.
set -uo pipefail
port=$1

# PIDs listening on the port: lsof on macOS (and Linux if installed), else ss
listeners() {
    if command -v lsof >/dev/null; then
        lsof -t -iTCP:"$port" -sTCP:LISTEN 2>/dev/null
    else
        ss -Hltnp "sport = :$port" 2>/dev/null | grep -o 'pid=[0-9]*' | cut -d= -f2
    fi | sort -u
}

alive() {
    local pid
    for pid in $pids; do kill -0 "$pid" 2>/dev/null && return 0; done
    return 1
}

pids=$(listeners)
[[ -z "$pids" ]] && exit 0

for pid in $pids; do
    echo "free-port.sh: port $port is in use by $(ps -o pid=,args= -p "$pid"), stopping it"
done
kill $pids 2>/dev/null
for _ in {1..10}; do
    alive || break
    sleep 1
done
if alive; then
    echo "free-port.sh: still running after 10s, killing it"
    kill -9 $pids 2>/dev/null
    sleep 1
fi

if [[ -n "$(listeners)" ]]; then
    echo "free-port.sh: port $port is still in use" >&2
    exit 1
fi
