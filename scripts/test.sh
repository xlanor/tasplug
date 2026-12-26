#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
name="tasplug-test-$$"
docker run -d --rm --name "$name" --tmpfs /var/lib/postgresql/data -e POSTGRES_PASSWORD=test \
	-p 127.0.0.1::5432 postgres:17-alpine >/dev/null
trap 'docker stop -t 1 "$name" >/dev/null' EXIT
port=$(docker port "$name" 5432 | head -n 1 | sed 's/.*://')
until docker exec "$name" pg_isready -h 127.0.0.1 -U postgres -q; do sleep 0.5; done
TEST_POSTGRES_URL="postgres://postgres:test@127.0.0.1:$port/postgres?sslmode=disable" go test "$@" ./...
