#!/bin/sh
# Requests per second of the PHP app and of the lifted Laravel Go app on this machine, then each
# framework's handler timed in process. Usage: bench.sh <clone> (the clone check.sh made, with
# go/app built and lifted). Needs php, ab (ApacheBench) and go.
set -eu
repo=$(cd "$1" && pwd)
here=$(cd "$(dirname "$0")" && pwd)
n=${BENCH_REQUESTS:-4000}
c=${BENCH_CONCURRENCY:-8}
paths="/api/articles /api/articles/how-to-train-your-dragon /api/tags"
cp "$repo/database/seeded.sqlite" "$repo/database/database.sqlite"

rps() { ab -q -n "$n" -c "$c" -H 'Accept: application/json' "$1" | awk '/Requests per second/ {print $4}'; }
free() { ! curl -s -o /dev/null "http://127.0.0.1:$1/"; }
# PHP's built-in server forks its workers: stop every process that listens for it.
stop_php() { pkill -f "S 127.0.0.1:$1 " || true; sleep 1; free "$1"; }
wait_port() { for _ in $(seq 100); do curl -s -o /dev/null "http://127.0.0.1:$1/api/tags" && return 0; sleep 0.1; done; return 1; }

echo "machine: $(sysctl -n machdep.cpu.brand_string 2>/dev/null || uname -m), $(sysctl -n hw.ncpu 2>/dev/null) cores; $(php -r 'echo "PHP ", PHP_VERSION;'); $(go version | cut -d' ' -f3); load $(uptime | sed 's/.*load averages*: //')"
echo "ab -n $n -c $c, no keep-alive (PHP's built-in server closes every connection)"
for workers in 1 8; do
  free 18801 || { echo "port 18801 is taken"; exit 1; }
  (cd "$repo/public" && PHP_CLI_SERVER_WORKERS=$workers exec php -d opcache.enable_cli=1 -S 127.0.0.1:18801 "$repo/vendor/laravel/framework/src/Illuminate/Foundation/resources/server.php" >/dev/null 2>&1) &
  pid=$!
  wait_port 18801
  for p in $paths; do echo "php -S, $workers worker(s), opcache  $p  $(rps "http://127.0.0.1:18801$p") req/s"; done
  stop_php 18801
  wait $pid 2>/dev/null || true
done
free 18802 || { echo "port 18802 is taken"; exit 1; }
APP_ENV=production PORT=18802 "$repo/go/app/bin/artisan" >/dev/null 2>&1 &
pid=$!
wait_port 18802
for p in $paths; do echo "Laravel Go (lifted)          $p  $(rps "http://127.0.0.1:18802$p") req/s"; done
kill $pid; wait $pid 2>/dev/null || true
echo "in process (no network):"
php -d opcache.enable_cli=1 -d memory_limit=1G "$here/inprocess.php" "$repo" 2000 $paths 2>/dev/null | sed 's/^/  Laravel (PHP)  /'
(cd "$repo/go/app" && APP_ENV=production go test ./bench -run x -bench . -benchtime 3s 2>/dev/null | awk '/^Benchmark/ {print "  Laravel Go  " $1 " " $3 " ns/op"}')
