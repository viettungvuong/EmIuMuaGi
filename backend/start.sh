# Starts the API gateway (port 8000), which starts the user, item and AI services
# itself on 8001, 8002 and 8004, or the next free port when one is taken.
# Ctrl+C stops all of them.

# install.sh sets up/refreshes ai-service/.venv (slow only the first time)
(cd ai-service && bash install.sh) || exit 1

# Kill anything still on the servers' ports (say, servers left from an earlier
# start), so the gateway and each service get their own port back
bash free-ports.sh || exit 1

# Built rather than `go run`, so Ctrl+C reaches the gateway itself and it can stop
# the services it started
cd api-gateway && go build -o api-gateway . && exec ./api-gateway
