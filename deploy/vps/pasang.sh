#!/usr/bin/env bash
# Memasang satu versi backend dan REXTRA-AI di VPS ini:
#   ./pasang.sh [versi-backend] [versi-ai]     (bawaan: main)
# Urutannya: bangun, cadangkan, perbarui database, nyalakan, periksa. Bila
# versi baru tidak siap, versi sebelumnya dinyalakan lagi.
set -euo pipefail
cd "$(dirname "$0")"
[ -f .env ] || { echo "Salin env.contoh menjadi .env dan isi dulu." >&2; exit 1; }
isi() { sed -n "s/^$1=//p" .env; }
penyedia=$(isi AI_PROVIDER)
penyedia=${penyedia:-gemini}
for k in API_DOMAIN DB_PASS JWT_SECRET CV_INTERNAL_KEY "${penyedia^^}_API_KEY"; do
  [ -n "$(isi "$k")" ] || { echo "$k di .env masih kosong." >&2; exit 1; }
done
exec 9> .kunci
flock -n 9 || { echo "Pemasangan lain sedang berjalan." >&2; exit 1; }

ambil() { # repo versi folder
  [ -d "$3/.git" ] || git clone -q "https://github.com/REXTRA-ID/$1" "$3"
  git -C "$3" fetch -q origin
  git -C "$3" checkout -q --detach "$(git -C "$3" rev-parse --verify -q "origin/$2" || echo "$2")"
}
if [ -z "${SUMBER_BACKEND:-}" ]; then ambil rextra-backend "${1:-main}" sumber/backend; fi
if [ -z "${SUMBER_AI:-}" ]; then ambil REXTRA-AI "${2:-main}" sumber/ai; fi
backend=${SUMBER_BACKEND:-sumber/backend}
ai=${SUMBER_AI:-sumber/ai}

VERSI="$(git -C "$backend" rev-parse --short=10 HEAD)-$(git -C "$ai" rev-parse --short=10 HEAD)"
export VERSI
lama=$(cat .versi 2> /dev/null || true)
echo "== memasang $VERSI (sekarang: ${lama:-belum ada})"

docker build -q -t "rextra-backend:$VERSI" -f "$backend/docker/prod/Dockerfile" "$backend"
docker build -q -t "rextra-ai:$VERSI" -f "$ai/docker/prod/Dockerfile" "$ai"

docker compose up -d --wait db
if [ -n "$lama" ]; then ./cadangkan.sh; fi
docker compose run --rm migrasi
docker compose run --rm migrasi-ai

siap() {
  # Dari jaringan dalam, supaya tidak bergantung pada DNS dan sertifikat.
  for _ in $(seq 40); do
    if docker compose exec -T ai python -c \
      "import urllib.request as u; u.urlopen('http://backend:8000/api/siap', timeout=3)" 2> /dev/null; then
      return 0
    fi
    sleep 1
  done
  return 1
}
if docker compose up -d --remove-orphans && siap; then
  echo "$VERSI" > .versi
  echo "== $VERSI menyala"
  # Simpan versi ini dan sebelumnya saja.
  docker images --format '{{.Repository}}:{{.Tag}}' | grep -E '^rextra-(backend|ai):' |
    grep -vE ":($VERSI|${lama:-$VERSI})$" | xargs -r docker rmi > /dev/null || true
  exit 0
fi

echo "== $VERSI tidak siap" >&2
docker compose logs --tail 40 backend ai >&2
if [ -n "$lama" ]; then
  # Perubahan database tidak dibatalkan; cadangan sebelum pemasangan ada di cadangan/.
  VERSI=$lama docker compose up -d
  echo "== kembali ke $lama" >&2
fi
exit 1
