#!/bin/sh
# The Laravel → Laravel Go demo, end to end, from a fresh clone of the PHP app:
#   1. the PHP app replays its own recording (58 requests, a SQLite dump after each);
#   2. `app front-door --laravel-go` made from that recording answers 58/58 at 100% fallback;
#   3. the ported Laravel Go app in go/app answers 58/58 at 0% fallback;
#   4. `obligations --check` has nothing left blocking the lift;
#   5. `app lift` lifts it, and the lifted binary replays 58/58 with the PHP app hidden.
# LARAVEL_GO_VERSION=<version> (or latest) moves the ported app in go/app to that go.laravel.com
# release first, as the scheduled workflow does; the fresh front door of step 2 keeps the pin
# `app front-door` writes.
# BENCH=1 also runs bench/bench.sh. REALWORLD_LARAVEL_WORK=<folder> reuses a work folder (and
# its vendor/) between runs. Needs git, php 8.2+, composer, sqlite3 and go.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
commit=49fb3b2c902475373dc4251a664af1962efe9c90
work=${REALWORLD_LARAVEL_WORK:-$(mktemp -d)}
mkdir -p "$work"
G=$work/go-anything
(cd "$root" && go build -o "$G" ./cmd/go-anything)
app=$work/app
[ -d "$app/.git" ] || git clone -q https://github.com/yukicountry/realworld-laravel-layered-architecture "$app"
cd "$app"
git fetch -q origin "$commit" 2>/dev/null || true
git reset -q --hard "$commit"
git clean -qfdx -e vendor
composer install -q --no-interaction --no-progress --prefer-dist
# The app targets PostgreSQL; on SQLite its four boolean reads need a cast (see README).
git apply "$here/sqlite.patch"
key='base64:a2tra2tra2tra2tra2tra2tra2tra2tra2tra2tra2s='
grep -v -E '^DB_(HOST|PORT|DATABASE|USERNAME|PASSWORD)=' .env.example | sed -e "s|^APP_KEY=.*|APP_KEY=$key|" -e 's|^APP_DEBUG=.*|APP_DEBUG=false|' \
  -e 's|^DB_CONNECTION=.*|DB_CONNECTION=sqlite|' -e 's|^SESSION_DRIVER=.*|SESSION_DRIVER=array|' -e 's|^CACHE_STORE=.*|CACHE_STORE=array|' \
  -e 's|^QUEUE_CONNECTION=.*|QUEUE_CONNECTION=sync|' -e 's|^LOG_STACK=.*|LOG_STACK=stderr|' -e 's|^BCRYPT_ROUNDS=.*|BCRYPT_ROUNDS=10|' > .env
: > database/database.sqlite
php artisan migrate -q --force
sqlite3 database/database.sqlite < "$here/seed.sql"
cp database/database.sqlite database/seeded.sqlite
mkdir -p go
cp -R "$here/go/." go/
printf 'APP_KEY=%s\nAPP_ENV=local\nDATABASE_URL=sqlite:%s/database/database.sqlite\n' "$key" "$app" > go/app/.env
if [ -n "${LARAVEL_GO_VERSION:-}" ]; then
  (cd go/app && go get "go.laravel.com@$LARAVEL_GO_VERSION" && go mod tidy)
  printf 'go/app on %s\n' "$(cd go/app && go list -m go.laravel.com)"
fi

say() { printf '%s\n' "$*"; }
say "laravel-go demo at $commit ($app):"
"$G" app replay . > "$work/php.txt" || { cat "$work/php.txt"; exit 1; }
say "  1. PHP app: $(head -1 "$work/php.txt")"

mv go/app go/app.port
"$G" app front-door . --laravel-go > "$work/door.txt" 2>&1 || { cat "$work/door.txt"; exit 1; }
say "  2. fresh Laravel Go front door: $(grep 'cases passed' "$work/door.txt"), $(grep 'Fallback rate' "$work/door.txt")"
rm -rf go/app
mv go/app.port go/app

(cd go/app && go build -ldflags "-X app/original.repo=$app" -o bin/artisan .)
"$G" app replay . --build go/app/bin/artisan > "$work/port.txt" || { cat "$work/port.txt"; exit 1; }
say "  3. ported front door: $(head -1 "$work/port.txt"), $(grep 'Fallback rate' "$work/port.txt")"

"$G" obligations . --check > "$work/obligations.txt" || { cat "$work/obligations.txt"; exit 1; }
say "  4. obligations: $(head -1 "$work/obligations.txt")"

"$G" app lift . > "$work/lift.txt" || { cat "$work/lift.txt"; exit 1; }
grep -q '^Lifted:' "$work/lift.txt" || { cat "$work/lift.txt"; exit 1; }
say "  5. lift: $(grep '^\[pass\] replay' "$work/lift.txt" | sed 's/^\[pass\] replay: //')"
if grep -q 'ToOriginal' go/app/routes/*.go || [ -d go/app/original ]; then
  say "the lifted app still falls back to the original"
  exit 1
fi

if [ "${BENCH:-}" = 1 ]; then
  sh "$here/bench/bench.sh" "$app"
fi
