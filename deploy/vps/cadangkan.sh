#!/usr/bin/env bash
# Mencadangkan database, menghapus cadangan lebih tua dari 14 hari, dan
# menyalinnya ke luar VPS bila CADANGAN_LUAR diisi. Jalankan tiap malam (cron).
set -euo pipefail
umask 077
cd "$(dirname "$0")"
mkdir -p cadangan
berkas="cadangan/rextra-$(date -u +%Y%m%d-%H%M%S).dump"

docker compose exec -T db pg_dump -U postgres -Fc rextra > "$berkas.belum"
# Cadangan yang tidak bisa dibaca sama dengan tidak punya cadangan.
docker compose exec -T db pg_restore --list < "$berkas.belum" > /dev/null
mv "$berkas.belum" "$berkas"
find cadangan -name 'rextra-*' -mtime +13 -delete
echo "tersimpan: $berkas ($(du -h "$berkas" | cut -f1))"

luar=$(sed -n 's/^CADANGAN_LUAR=//p' .env)
if [ -n "$luar" ]; then
  # sync, supaya cadangan yang sudah lewat 14 hari juga hilang di sana.
  docker run --rm -v "$PWD/rclone.conf:/config/rclone/rclone.conf:ro" \
    -v "$PWD/cadangan:/cadangan:ro" rclone/rclone:1.71 sync /cadangan "$luar"
  echo "tersalin ke luar VPS"
else
  echo "PERINGATAN: CADANGAN_LUAR kosong, cadangan hanya ada di VPS ini." >&2
fi
