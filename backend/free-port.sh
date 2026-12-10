#!/usr/bin/env bash
# Force-kills whatever listens on a TCP port, e.g. a gateway left running from an
# earlier start, so the gateway can take the port. serve.sh and start.sh run it
# before starting the gateway.
#
#   bash free-port.sh 8000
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

pids=$(listeners)
[[ -z "$pids" ]] && exit 0

for pid in $pids; do
    echo "free-port.sh: port $port is in use by $(ps -o pid=,args= -p "$pid"), killing it"
    # What it started goes too, or it keeps the services' ports: a gateway runs
    # each service in its own process group, led by the child it started
    for child in $(pgrep -P "$pid"); do pkill -9 -g "$child"; done
    pkill -9 -P "$pid"
    kill -9 "$pid"
done
sleep 1

if [[ -n "$(listeners)" ]]; then
    echo "free-port.sh: port $port is still in use" >&2
    exit 1
fi
