#!/bin/sh
# Pulls the newest API image and restarts the stack if it changed.
# Run from cron on the server: * * * * * ~/revpay/update.sh >> ~/revpay/update.log 2>&1
set -eu
cd "$(dirname "$0")"
exec 9>.update.lock
flock -n 9 || exit 0
before=$(docker compose images -q api 2>/dev/null || true)
docker compose pull -q api
docker compose up -d --remove-orphans
after=$(docker compose images -q api)
if [ "$before" != "$after" ]; then
  echo "$(date -Is) deployed $(docker compose images api --format '{{.Repository}}:{{.Tag}} {{.ID}}' 2>/dev/null | tail -1)"
  docker image prune -f >/dev/null
fi
