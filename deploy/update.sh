#!/bin/sh
# Pulls the newest API image and restarts the stack if it changed.
# Run from cron on the server: * * * * * ~/revpay/update.sh >> ~/revpay/update.log 2>&1
set -eu
cd "$(dirname "$0")"
exec 9>.update.lock
flock -n 9 || exit 0
dc() { docker compose --progress quiet "$@"; }
before=$(dc images -q api 2>/dev/null || true)
dc pull -q api
dc up -d --remove-orphans
after=$(dc images -q api)
if [ "$before" != "$after" ]; then
  sleep 5
  echo "$(date -Is) deployed $(curl -s "http://127.0.0.1:${REVPAY_PORT:-8095}/health" || echo 'health check failed')"
  docker image prune -f >/dev/null
fi
