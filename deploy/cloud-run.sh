#!/usr/bin/env bash
# Memasang REXTRA ke Google Cloud: Cloud SQL, Secret Manager, dan dua layanan
# Cloud Run (backend ini, terbuka; REXTRA-AI, hanya bisa dipanggil backend).
#
#   deploy/cloud-run.sh siapkan   sekali saja: API, akun layanan, database, rahasia (mulai berbayar)
#   deploy/cloud-run.sh pasang    bangun image, migrasi, pasang kedua layanan; ulangi tiap rilis
#   deploy/cloud-run.sh cek       periksa hasilnya
#
# Setelannya di deploy/cloud-run.env; rahasia hanya ada di Secret Manager dan
# tidak pernah dicetak. Perlu gcloud (sudah `gcloud auth login`), docker,
# openssl, dan repo REXTRA-AI (tempatnya: AI_DIR). `siapkan` aman diulang.
set -euo pipefail

. "$(dirname "$0")/cloud-run.env"
AI_DIR=${AI_DIR:-$(dirname "$0")/../../REXTRA-AI}

DB=rextra-db
API_SA=rextra-api@$PROJECT.iam.gserviceaccount.com
AI_SA=rextra-ai@$PROJECT.iam.gserviceaccount.com
IMAGES=$REGION-docker.pkg.dev/$PROJECT/rextra
INSTANCE=$PROJECT:$REGION:$DB

g() { gcloud --project="$PROJECT" --quiet "$@"; }
ada() { g "$@" >/dev/null 2>&1; }

rahasia() { # nama; nilainya dari stdin. Yang sudah ada tidak diganti.
  if ada secrets describe "$1"; then cat >/dev/null; else g secrets create "$1" --replication-policy=automatic --data-file=-; fi
}
boleh_baca() { # rahasia akun
  g secrets add-iam-policy-binding "$1" --member="serviceAccount:$2" --role=roles/secretmanager.secretAccessor >/dev/null
}
peran() { # akun peran
  # Akun yang baru dibuat kadang belum langsung dikenal.
  local i
  for i in 1 2 3 4 5; do
    g projects add-iam-policy-binding "$PROJECT" --member="serviceAccount:$1" --role="$2" --condition=None >/dev/null && return
    sleep 10
  done
  return 1
}

siapkan() {
  g services enable run.googleapis.com sqladmin.googleapis.com secretmanager.googleapis.com \
    artifactregistry.googleapis.com iamcredentials.googleapis.com

  ada artifacts repositories describe rextra --location="$REGION" ||
    g artifacts repositories create rextra --location="$REGION" --repository-format=docker
  for sa in rextra-api rextra-ai; do
    ada iam service-accounts describe "$sa@$PROJECT.iam.gserviceaccount.com" || g iam service-accounts create "$sa"
  done
  peran "$API_SA" roles/cloudsql.client
  peran "$AI_SA" roles/cloudsql.client
  # Login Google membaca akun Firebase, dan hapus akun menghapusnya.
  peran "$API_SA" roles/firebaseauth.admin

  # Edisi Enterprise: hanya edisi ini yang punya mesin kecil. Batas koneksi
  # dinaikkan karena saat rilis versi lama dan baru menyala bersamaan.
  ada sql instances describe "$DB" ||
    g sql instances create "$DB" --database-version=POSTGRES_16 --edition=enterprise --tier=db-f1-micro \
      --region="$REGION" --availability-type=zonal --storage-type=SSD --storage-size=10 --storage-auto-increase \
      --backup --backup-start-time=19:00 --deletion-protection --database-flags=max_connections=50
  ada sql databases describe rextra --instance="$DB" || g sql databases create rextra --instance="$DB"

  # Hanya huruf dan angka: nilainya juga dipakai di dalam URL.
  openssl rand -hex 32 | tr -d '\n' | rahasia jwt-secret
  openssl rand -hex 32 | tr -d '\n' | rahasia cv-internal-key
  openssl rand -hex 24 | tr -d '\n' | rahasia db-password
  local pass; pass=$(g secrets versions access latest --secret=db-password)
  if g sql users list --instance="$DB" --format='value(name)' | grep -qx rextra; then
    g sql users set-password rextra --instance="$DB" --password="$pass"
  else
    g sql users create rextra --instance="$DB" --password="$pass"
  fi
  printf 'postgresql+psycopg2://rextra:%s@/rextra?host=/cloudsql/%s' "$pass" "$INSTANCE" | rahasia ai-database-url

  for s in jwt-secret cv-internal-key db-password; do boleh_baca "$s" "$API_SA"; done
  for s in jwt-secret cv-internal-key ai-database-url; do boleh_baca "$s" "$AI_SA"; done
}

pasang() {
  case $MODE in
    hemat) daya=(--min-instances=0 --cpu-throttling) ;;
    penuh) daya=(--min-instances=1 --no-cpu-throttling) ;;
    *) echo "MODE harus hemat atau penuh" >&2; exit 1 ;;
  esac
  local here; here=$(cd "$(dirname "$0")/.." && pwd)
  for d in "$here" "$AI_DIR"; do
    [ -z "$(git -C "$d" status --porcelain)" ] || { echo "$d punya perubahan yang belum di-commit" >&2; exit 1; }
  done
  # Gagal membaca daftar rahasia menghentikan skrip, bukan mematikan fiturnya.
  local punya; punya=$(g secrets list --format='value(name.basename())')
  ada_rahasia() { grep -qx "$1" <<<"$punya"; }
  tanda() { if ada_rahasia "$1"; then echo nyala; else echo mati; fi; }
  echo "Backend    : $(git -C "$here" log -1 --format='%h %s')"
  echo "REXTRA-AI  : $(git -C "$AI_DIR" log -1 --format='%h %s')"
  echo "Proyek     : $PROJECT ($REGION), mode $MODE"
  echo "Firestore  : ${FIRESTORE_PROJECT_ID:-mati} | FCM: ${FCM_PROJECT_ID:-mati} | bucket foto: ${PHOTO_BUCKET:-mati}"
  echo "AI         : ${AI_PROVIDER:-mati} | Xendit: $(tanda xendit-secret-key) | email: ${SMTP_HOST:-mati}"
  local api ai number
  api=$IMAGES/backend:$(git -C "$here" rev-parse --short HEAD)
  ai=$IMAGES/ai:$(git -C "$AI_DIR" rev-parse --short HEAD)
  number=$(g projects describe "$PROJECT" --format='value(projectNumber)')
  local api_url=https://rextra-api-$number.$REGION.run.app ai_url=https://rextra-ai-$number.$REGION.run.app

  gcloud auth configure-docker "$REGION-docker.pkg.dev" --quiet
  docker build --platform=linux/amd64 -f "$here/docker/prod/Dockerfile" -t "$api" "$here"
  docker build --platform=linux/amd64 -f "$AI_DIR/docker/prod/Dockerfile" -t "$ai" "$AI_DIR"
  docker push "$api"
  docker push "$ai"

  # Izin untuk layanan Google yang dinyalakan saja.
  [ -z "$PHOTO_BUCKET" ] || g storage buckets add-iam-policy-binding "gs://$PHOTO_BUCKET" \
    --member="serviceAccount:$API_SA" --role=roles/storage.objectUser >/dev/null
  [ -z "$FCM_PROJECT_ID" ] || peran "$API_SA" roles/firebasecloudmessaging.admin
  if [ -n "$FIRESTORE_PROJECT_ID" ]; then
    peran "$API_SA" roles/datastore.user
    # Menandatangani token masuk Firestore tanpa berkas kunci.
    g iam service-accounts add-iam-policy-binding "$API_SA" --member="serviceAccount:$API_SA" \
      --role=roles/iam.serviceAccountTokenCreator >/dev/null
  fi

  local env="APP_MODE=production,DB_HOST=/cloudsql/$INSTANCE,DB_USER=rextra,DB_NAME=rextra,DB_MAX_CONNS=12"
  local sec="JWT_SECRET=jwt-secret:latest,DB_PASS=db-password:latest"
  local ai_env="ENV=production,APP_NAME=rextra-ai,APP_VERSION=1,SQLALCHEMY_POOL_SIZE=2,SQLALCHEMY_MAX_OVERFLOW=2"
  local ai_sec="JWT_SECRET=jwt-secret:latest,SECRET_KEY=jwt-secret:latest,CV_INTERNAL_KEY=cv-internal-key:latest,DATABASE_URL=ai-database-url:latest"
  if [ -n "$AI_PROVIDER" ]; then
    boleh_baca ai-api-key "$AI_SA"
    ai_env+=",AI_PROVIDER=$AI_PROVIDER"
    ai_sec+=",${AI_PROVIDER^^}_API_KEY=ai-api-key:latest"
  else
    ai_env+=",OPENROUTER_API_KEY="
  fi

  g run jobs deploy rextra-migrasi --region="$REGION" --image="$api" --service-account="$API_SA" \
    --set-cloudsql-instances="$INSTANCE" --set-env-vars="$env" --set-secrets="$sec" \
    --args=--migrate,--seeder --max-retries=0 --task-timeout=15m --execute-now --wait
  g run jobs deploy rextra-migrasi-ai --region="$REGION" --image="$ai" --service-account="$AI_SA" \
    --set-cloudsql-instances="$INSTANCE" --set-env-vars="$ai_env" --set-secrets="$ai_sec" \
    --command=python --args=-m,scripts.setup_database --max-retries=0 --task-timeout=15m --execute-now --wait

  # Satu instans: batas permintaan AI dan cache backend ada di memori.
  g run deploy rextra-ai --region="$REGION" --image="$ai" --service-account="$AI_SA" \
    --add-cloudsql-instances="$INSTANCE" --set-env-vars="$ai_env" --set-secrets="$ai_sec" \
    --no-allow-unauthenticated --min-instances=0 --max-instances=1 --cpu=1 --memory=512Mi --timeout=120
  g run services add-iam-policy-binding rextra-ai --region="$REGION" \
    --member="serviceAccount:$API_SA" --role=roles/run.invoker >/dev/null

  env+=",APP_NAME=REXTRA,APP_URL=$api_url/api/v1,SERVER_URL=$api_url,FE_URL=$FE_URL,FIREBASE_PROJECT_ID=$PROJECT"
  env+=",AI_BACKEND_URL=$ai_url,AI_BACKEND_AUTH=google,PHOTO_BUCKET=$PHOTO_BUCKET"
  env+=",FIRESTORE_PROJECT_ID=$FIRESTORE_PROJECT_ID,FCM_PROJECT_ID=$FCM_PROJECT_ID"
  env+=",SMTP_HOST=$SMTP_HOST,SMTP_PORT=587,SMTP_SENDER_NAME=REXTRA,SMTP_AUTH_EMAIL=$SMTP_AUTH_EMAIL"
  sec+=",CV_INTERNAL_KEY=cv-internal-key:latest"
  # Dipakai begitu rahasianya dibuat.
  local pair
  for pair in XENDIT_SECRET_KEY=xendit-secret-key XENDIT_WEBHOOK_TOKEN=xendit-webhook-token SMTP_AUTH_PASSWORD=smtp-password; do
    if ada_rahasia "${pair#*=}"; then boleh_baca "${pair#*=}" "$API_SA"; sec+=",$pair:latest"; fi
  done
  g run deploy rextra-api --region="$REGION" --image="$api" --service-account="$API_SA" \
    --add-cloudsql-instances="$INSTANCE" --set-env-vars="$env" --set-secrets="$sec" \
    --allow-unauthenticated "${daya[@]}" --max-instances=1 --cpu=1 --memory=512Mi --timeout=150
  echo "Alamat API: $api_url/api/v1"
}

cek() {
  local number; number=$(g projects describe "$PROJECT" --format='value(projectNumber)')
  local api=https://rextra-api-$number.$REGION.run.app ai=https://rextra-ai-$number.$REGION.run.app
  kode() { curl -s -m 30 -o /dev/null -w '%{http_code}' "$1"; }
  echo "backend hidup (200): $(kode "$api/api/ping")"
  echo "tanpa login ditolak (401): $(kode "$api/api/v1/auth/me")"
  echo "AI tertutup dari luar (403): $(kode "$ai/health")"
}

case ${1:-} in
  siapkan | pasang | cek) "$1" ;;
  *) sed -n '2,12p' "$0"; exit 1 ;;
esac
