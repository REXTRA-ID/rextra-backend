#!/usr/bin/env bash
# Memulihkan cadangan terbaru ke database sementara lalu menghapusnya lagi.
# Data yang sedang dipakai tidak tersentuh. Jalankan sebulan sekali.
set -euo pipefail
cd "$(dirname "$0")"
berkas=${1:-$(find cadangan -name 'rextra-*.dump' | sort | tail -1)}
[ -f "$berkas" ] || { echo "Belum ada cadangan." >&2; exit 1; }
db() { docker compose exec -T db "$@"; }

db dropdb -U postgres --if-exists uji_cadangan
trap 'db dropdb -U postgres --if-exists uji_cadangan' EXIT
db createdb -U postgres uji_cadangan
db pg_restore -U postgres --exit-on-error --no-owner -d uji_cadangan < "$berkas"
hitung() { db psql -U postgres -d uji_cadangan -Atc "SELECT count(*) FROM $1"; }
echo "$berkas bisa dipulihkan: $(hitung users) pengguna, $(hitung professions) profesi"
