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

# Stop pm2's apps first, or pm2 restarts what's killed below and it takes its
# port again. When pm2 itself runs this (serve.sh is its gateway app), every
# app but that one: stopping it would stop this very start
if command -v pm2 >/dev/null; then
    if [[ -n "${pm_id:-}" ]]; then
        others=$(pm2 jlist 2>/dev/null | node -e '
            let out = ""
            process.stdin.on("data", d => out += d).on("end", () => {
                const list = out.split("\n").find(line => line.startsWith("[{") || line.trim() === "[]")
                for (const app of JSON.parse(list || "[]"))
                    if (String(app.pm_id) !== process.env.pm_id) console.log(app.pm_id)
            })')
        if [[ -n "$others" ]]; then
            echo "free-ports.sh: stopping pm2's other apps (ids $(echo $others))"
            pm2 stop $others -s
        fi
    else
        echo "free-ports.sh: stopping all pm2 apps"
        pm2 stop all -s
    fi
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
