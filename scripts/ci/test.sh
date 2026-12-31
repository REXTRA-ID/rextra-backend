#!/bin/sh
# Menjalankan satu bagian dari seluruh tes: scripts/ci/test.sh BAGIAN JUMLAH
#
# Bagian 0 berisi semua paket selain internal/clubtest; sisanya membagi tes
# clubtest, yang paling lama. Daftarnya dibaca dari kode, jadi tes baru ikut
# sendiri. Tiap bagian memakai database kosong miliknya (TEST_DATABASE_URL);
# tanpa database tes hanya dilewati, jadi di sini itu dianggap gagal.
set -eu

part=$1 total=$2
: "${TEST_DATABASE_URL:?isi dengan database kosong khusus tes}"
log=$(mktemp)
trap 'rm -f "$log"' EXIT

if [ "$part" = 0 ]; then
  # -p 1: paket-paket ini berbagi satu database.
  # shellcheck disable=SC2046 # satu paket per kata memang disengaja
  set -- -p 1 $(go list ./... | grep -v -e /internal/clubtest -e /node_modules/)
else
  names=$(go test -list . ./internal/clubtest | grep '^Test' | awk -v n=$((total - 1)) -v i=$((part - 1)) 'NR % n == i' | paste -sd '|' -)
  [ -n "$names" ] || { echo "bagian $part tidak berisi tes" >&2; exit 1; }
  set -- -run "^($names)\$" ./internal/clubtest
fi

code=0
go test -count=1 -v "$@" >"$log" 2>&1 || code=$?
if [ $code != 0 ]; then
  cat "$log"
else
  grep -E '^(ok|FAIL|--- SKIP)' "$log" || true
fi
echo "lulus: $(grep -c '^--- PASS' "$log"), gagal: $(grep -c '^--- FAIL' "$log"), dilewati: $(grep -c '^--- SKIP' "$log")"
if grep -q 'TEST_DATABASE_URL not set' "$log"; then
  echo "ada tes yang dilewati karena database tidak terbaca" >&2
  exit 1
fi
exit $code
