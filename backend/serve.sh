#!/usr/bin/env bash
# Starts all the backend servers on the VPS: the API gateway, which starts the
# user, item and AI services itself. pm2 runs this script, so every
# `pm2 start` / `pm2 restart` first checks that each Go service has its binary
# and builds any that's missing, then starts the gateway.
#
#   pm2 start serve.sh --name gateway --interpreter bash --kill-timeout 10000
#
# Expects, next to this script (the deploy sets it up):
#   services/<name>/<name>   the binaries the gateway runs
#   src/<name>/              their Go source, to build a missing one from
# Locally, use start.sh instead.
set -euo pipefail
cd "$(dirname "$0")"
root=$(pwd)

# pm2's environment may not have Go on its PATH
export PATH="$PATH:/usr/local/go/bin:$HOME/go/bin"

build() {
    local name=$1
    echo "serve.sh: no services/$name/$name, building it from src/$name"
    if ! command -v go >/dev/null; then
        echo "serve.sh: Go isn't installed, so $name can't be built" >&2
        exit 1
    fi
    if [[ ! -f "src/$name/go.mod" ]]; then
        echo "serve.sh: no source in src/$name to build $name from" >&2
        exit 1
    fi
    mkdir -p "services/$name"
    (cd "src/$name" && go build -o "$root/services/$name/$name" .)
}

for name in api-gateway user-service item-service; do
    [[ -f "services/$name/$name" ]] || build "$name"
    chmod +x "services/$name/$name"
done

# The AI service's counterpart: the .venv that its install.sh sets up
[[ -x services/ai-service/.venv/bin/python ]] || bash services/ai-service/install.sh

# Anything still on the gateway's port (say, a gateway left from an earlier
# start) would stop this one from serving, so stop it first
bash free-port.sh "${PORT:-8000}"

# exec, so pm2's stop signal reaches the gateway and it can stop the services it started
cd services/api-gateway
exec ./api-gateway
