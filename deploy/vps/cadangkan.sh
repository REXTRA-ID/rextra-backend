#!/usr/bin/env bash
# Mencadangkan database, menghapus cadangan berumur 13 hari ke atas (jadi tidak
# pernah lebih dari 14 hari, sesuai Kebijakan Privasi), dan menyalinnya ke luar VPS bila CADANGAN_LUAR diisi. Jalankan tiap malam (cron).
set -euo pipefail
umask 077
cd "$(dirname "$0")"
mkdir -p cadangan
berkas="cadangan/rextra-$(date -u +%Y%m%d-%H%M%S).dump"

docker compose exec -T db pg_dump -U postgres -Fc rextra > "$berkas.belum"
# Cadangan yang tidak bisa dibaca sama dengan tidak punya cadangan.
docker compose exec -T db pg_restore --list < "$berkas.belum" > /dev/null
mv "$berkas.belum" "$berkas"
find cadangan -name 'rextra-*' -mmin +$((13 * 24 * 60)) -delete
echo "tersimpan: $berkas ($(du -h "$berkas" | cut -f1))"

luar=$(sed -n 's/^CADANGAN_LUAR=//p' .env)
if [ -n "$luar" ]; then
  # copy lalu hapus menurut umur. Bukan sync: di VPS baru, folder cadangan yang
  # masih kosong akan menghapus semua cadangan di luar.
  rclone() {
    docker run --rm -u "$(id -u):$(id -g)" -v "$PWD/cadangan:/cadangan:ro" \
      -v "$PWD/rclone.conf:/config/rclone/rclone.conf:ro" rclone/rclone:1.71 "$@"
  }
  rclone copy --include 'rextra-*.dump' /cadangan "$luar"
  rclone delete --include 'rextra-*.dump' --min-age 13d "$luar"
  echo "tersalin ke luar VPS"
else
  echo "PERINGATAN: CADANGAN_LUAR kosong, cadangan hanya ada di VPS ini." >&2
fi
