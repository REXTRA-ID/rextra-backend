#!/usr/bin/env python3
"""Uji sistem: satu pengguna baru memakai REXTRA dari daftar sampai hapus akun.

  AI_DIR=../REXTRA-AI scripts/ci/sistem/uji.py

Menyalakan compose.yml, menjalankan pemeriksaan, lalu membersihkannya. Yang
diuji di sini hanya hal yang tidak terlihat dari tes tiap repo: image produksi,
migrasi di database kosong, email, dan sambungan backend ke REXTRA-AI.
"""
import base64
import datetime
import json
import pathlib
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request

DIR = pathlib.Path(__file__).parent
COMPOSE = ["docker", "compose", "-f", str(DIR / "compose.yml")]
BASE = "http://127.0.0.1:18000"
API = BASE + "/api/v1"
MAIL = "http://127.0.0.1:18025/api/v1"
EMAIL, PASSWORD = "uji-sistem@example.com", "Rahasia123"
NEW_PASSWORD = "RahasiaBaru123"  # Dipakai sejak new_password().
failures = []

# Rute yang memang boleh dibuka tanpa masuk. Rute baru di luar daftar ini yang
# menjawab tanpa login akan menggagalkan uji.
PUBLIC = {
    "GET /api/ping", "GET /api/siap", "GET /hapus-akun", "GET /privasi", "GET /syarat",
    "POST /api/v1/auth/login", "POST /api/v1/auth/register", "GET /api/v1/auth/verify",
    "POST /api/v1/auth/send-email", "POST /api/v1/auth/forget", "POST /api/v1/auth/change",
    "GET /api/v1/auth/reset",  # halaman dari tautan email, hanya memeriksa tautannya
    "POST /api/v1/auth/google",
    "GET /api/v1/token/bundle", "GET /api/v1/token/bundle/:id",  # daftar harga
    "GET /api/v1/p/:code",  # portofolio yang dibagikan pemiliknya
    "GET /api/v1/checkout/invoice/download", "GET /api/v1/cv-documents/pdf",  # tautan bertanda tangan
    "GET /api/v1/payment/finish",
    "POST /api/v1/payment/simulate/:transactionId",  # selalu 404 di luar development
}


def call(method, url, body=None, token=None):
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(url, method=method, data=data, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            status, raw = r.status, r.read()
    except urllib.error.HTTPError as e:
        status, raw = e.code, e.read()
    try:
        return status, json.loads(raw)
    except ValueError:
        return status, raw.decode(errors="replace")


def check(name, ok, detail=""):
    print(("OK    " if ok else "GAGAL ") + name + ("" if ok else f": {str(detail)[:400]}"), flush=True)
    if not ok:
        failures.append(name)
    return ok


def logs(service):
    return subprocess.run(COMPOSE + ["logs", "--no-log-prefix", service], capture_output=True, text=True).stdout


def sql(query):
    r = subprocess.run(COMPOSE + ["exec", "-T", "db", "psql", "-U", "postgres", "-d", "rextra", "-Atqc", query],
                       capture_output=True, text=True)
    return r.stdout.strip() or r.stderr.strip()


def up(*args):
    """Menunggu pemeriksaan kesehatan bawaan image menyatakan semuanya sehat."""
    start = time.monotonic()
    subprocess.run(COMPOSE + ["up", "-d", "--wait", "--wait-timeout", "180", *args], check=True)
    return time.monotonic() - start


def restart_keeps_data():
    """Deploy berikutnya: mulai lagi di atas database yang sudah terisi."""
    sql("UPDATE membership_plans SET base_price1_m = 12345 WHERE base_price1_m > 0")
    before = sql("SELECT count(*) FROM professions")
    seconds = up("--force-recreate", "--no-deps", "backend", "ai")
    check(f"mulai ulang di atas database terisi ({seconds:.0f} detik)", call("GET", BASE + "/api/siap")[0] == 200)
    changed = sql("SELECT count(*) > 0 AND bool_and(base_price1_m = 12345) FROM membership_plans WHERE base_price1_m > 0")
    check("harga yang diubah admin tidak tertimpa", changed == "t", changed)
    after = sql("SELECT count(*) FROM professions")
    check("jumlah profesi tetap", before == after and int(after) > 0, (before, after))


def failed_migration_never_serves():
    """Coolify hanya memindahkan pengunjung ke versi baru yang sehat."""
    sql("CREATE ROLE tanpa_izin LOGIN PASSWORD 'uji'")
    r = subprocess.run(COMPOSE + ["run", "--rm", "--no-deps", "-e", "DB_USER=tanpa_izin", "backend"],
                       capture_output=True, text=True, timeout=60)
    out = r.stdout + r.stderr
    check("migrasi yang gagal menghentikan versi baru", r.returncode != 0 and "permission denied" in out and
          "GIN-debug" not in out, (r.returncode, out[-400:]))
    r = subprocess.run(COMPOSE + ["exec", "-T", "-e", "APP_PORT=1", "backend", "/app/rextra", "--health"], capture_output=True)
    check("pemeriksaan kesehatan gagal bila server tidak menjawab", r.returncode != 0, r.returncode)


def sign_up():
    s, r = call("POST", API + "/auth/register", {
        "fullname": "Uji Sistem", "email": EMAIL, "password": PASSWORD, "phone_number": "081200000000",
        "study_status": "mahasiswa", "institution": "Universitas Uji"})
    check("daftar", s in (200, 201), r)
    s, r = call("POST", API + "/auth/login", {"email": EMAIL, "password": PASSWORD})
    check("masuk sebelum verifikasi ditolak", s in (401, 403), (s, r))
    link = None
    for _ in range(20):
        found = call("GET", MAIL + "/messages")[1]["messages"]
        if found:
            text = call("GET", MAIL + "/message/" + found[0]["ID"])[1]["HTML"]
            link = re.search(r"http://127\.0\.0\.1:18000/api/v1/auth/verify\?token=[\w.\-]+", text)
            break
        time.sleep(1)
    if not check("email verifikasi sampai dan berisi tautan", link):
        return None
    try:
        call("GET", link.group(0))
    except OSError:
        pass  # Setelah berhasil, tautan mengarahkan ke web, yang tidak ada di sini.
    s, r = call("POST", API + "/auth/login", {"email": EMAIL, "password": PASSWORD})
    check("masuk setelah verifikasi", s == 200, (s, r))
    data = r.get("data") or {}
    other = (call("POST", API + "/auth/login", {"email": EMAIL, "password": PASSWORD})[1].get("data") or {}).get("access_token")
    s, r = call("DELETE", API + "/auth/logout", token=other)
    check("keluar dari satu perangkat", s == 200, (s, r))
    s, r = call("GET", API + "/auth/me", token=other)
    check("token yang sudah keluar ditolak", s == 401, (s, r))
    s, r = call("GET", API + "/auth/me", token=data.get("access_token"))
    check("perangkat lain tetap masuk", s == 200, (s, r))
    token = new_password() or data.get("access_token")
    adults_only(token)
    return token


def adults_only(token):
    """Hanya pengguna 18 tahun ke atas. Akun Google masuk tanpa tanggal lahir,
    jadi tiap permintaan diperiksa, bukan hanya formulir daftar."""
    def born(years):
        # Selisih sehari membuat hasilnya sama di zona waktu mana pun.
        day = datetime.date.today() - datetime.timedelta(days=1)
        return f"{day.year - years}-{day.month:02}-{min(day.day, 28):02}"

    def code(reply):
        return reply[0], reply[1].get("error_code") if isinstance(reply[1], dict) else reply[1]

    reply = call("GET", API + "/my/membership", token=token)
    check("tanpa tanggal lahir: fitur tertutup", code(reply) == (403, "E4033"), reply)
    account = {"fullname": "Uji Umur", "email": "uji-umur@example.com", "password": PASSWORD, "phone_number": "081200000001"}
    reply = call("POST", API + "/auth/register", {**account, "birth_date": born(17)})
    check("daftar di bawah 18 tahun ditolak", code(reply) == (403, "E4034"), reply)

    s, r = call("POST", API + "/auth/register", account)
    sql("UPDATE users SET is_verified = true WHERE email = 'uji-umur@example.com'")
    minor = (call("POST", API + "/auth/login", {"email": account["email"], "password": PASSWORD})[1].get("data") or {}).get("access_token")
    s, r = call("PUT", API + "/auth/me/birth-date", {"birth_date": born(16)}, minor)
    check("tanggal lahir asli tersimpan", s == 200 and r["data"]["personal_info"]["ai_access"] == "age_restricted", (s, r))
    s, r = call("PUT", API + "/auth/me/birth-date", {"birth_date": born(20)}, minor)
    check("tanggal lahir tidak bisa diganti", s == 409, (s, r))
    reply = call("GET", API + "/my/membership", token=minor)
    check("di bawah 18 tahun: fitur tertutup", code(reply) == (403, "E4034"), reply)
    s, r = call("DELETE", API + "/push/device", {"token": "bukan-hp"}, minor)
    check("di bawah 18 tahun: notifikasi HP bisa dilepas", s == 200, (s, r))
    s, r = call("DELETE", API + "/auth/logout", token=minor)
    check("di bawah 18 tahun: bisa keluar", s == 200, (s, r))
    minor = (call("POST", API + "/auth/login", {"email": account["email"], "password": PASSWORD})[1].get("data") or {}).get("access_token")
    s, r = call("DELETE", API + "/auth/me", {"confirm": "HAPUS"}, minor)
    check("di bawah 18 tahun: bisa menghapus akun", s == 200, (s, r))

    s, r = call("PUT", API + "/auth/me/birth-date", {"birth_date": born(18)}, token)
    check("simpan tanggal lahir 18 tahun", s == 200, (s, r))
    s, r = call("GET", API + "/my/membership", token=token)
    check("18 tahun: fitur terbuka", s == 200, (s, r))


def mail_link(path):
    """Tautan di email terbaru yang mengarah ke path itu."""
    for _ in range(20):
        for m in call("GET", MAIL + "/messages")[1]["messages"]:
            text = call("GET", MAIL + "/message/" + m["ID"])[1]["HTML"]
            if link := re.search(r"http://127\.0\.0\.1:18000/api/v1" + path + r"\?token=([\w.\-]+)", text):
                return link
        time.sleep(1)


def new_password():
    """Ganti kata sandi lewat email: semua perangkat keluar. Hasilnya token baru."""
    before = (call("POST", API + "/auth/login", {"email": EMAIL, "password": PASSWORD})[1].get("data") or {}).get("access_token")
    s, r = call("POST", API + "/auth/forget", {"email": EMAIL})
    link = mail_link("/auth/reset")
    if not check("email ganti kata sandi sampai", s == 200 and link, (s, r)):
        return None
    s, r = call("POST", API + "/auth/change?token=" + link.group(1), {"new_password": NEW_PASSWORD})
    check("ganti kata sandi", s == 200, (s, r))
    s, r = call("GET", API + "/auth/me", token=before)
    check("kata sandi baru mengeluarkan semua perangkat", s == 401, (s, r))
    s, r = call("POST", API + "/auth/login", {"email": EMAIL, "password": NEW_PASSWORD})
    check("masuk dengan kata sandi baru", s == 200, (s, r))
    return (r.get("data") or {}).get("access_token")


def kenali_diri(token):
    """RIASEC gratis: lewat backend ke REXTRA-AI dan database yang sama."""
    start = lambda: call("POST", API + "/career-profile/recommendation/start", {}, token)
    s, r = start()
    check("Kenali Diri butuh persona dulu", s == 403 and "persona_required" in str(r), (s, r))
    payload = token.split(".")[1]
    user_id = json.loads(base64.urlsafe_b64decode(payload + "=" * (-len(payload) % 4)))["user_id"]
    s, r = call("POST", API + "/persona/create", {
        "user_id": user_id, "has_career_goal": False, "building_portofolio": False, "in_recruitment_process": False}, token)
    check("simpan persona", s in (200, 201), (s, r))
    study = {
        "status": "ongoing", "type": "reguler", "level": "s1", "institution": "Universitas Uji", "faculty": "Teknik",
        "program": "Informatika", "start_date": "2024-08", "end_date": "2028-07",
        "current_semester": 5, "current_semester_start": "2026-08", "next_semester": 6, "next_semester_start": "2027-02"}
    s, r = call("POST", API + "/jejak-studi", study, token)
    check("isian yang kurang dijelaskan", s == 400 and r.get("error") == "IPK wajib diisi", (s, r))
    s, r = call("POST", API + "/jejak-studi", {**study, "gpa": 3.61}, token)
    check("simpan data studi", s in (200, 201), (s, r))
    s, r = call("PUT", API + "/persona/mission/complete", {"user_id": user_id, "mission_key": "education_saved"}, token)
    check("misi data studi selesai", s == 200, (s, r))
    s, r = start()
    if not check("mulai Kenali Diri", s == 200, (s, r)):
        return
    session = r["session_token"]
    s, r = call("GET", API + "/career-profile/riasec/questions", token=token)
    questions = r.get("data") if s == 200 else []
    check("72 pertanyaan RIASEC", len(questions) == 72, (s, r))
    # Tipe R paling tinggi, tipe I kedua.
    answers = [{"question_id": n, "answer_value": 5 if n <= 12 else 4 if n <= 24 else 2,
                "answered_at": "2026-01-01T00:00:00Z"} for n in range(1, 73)]
    s, r = call("POST", API + "/career-profile/riasec/submit", {"session_token": session, "responses": answers}, token)
    check("kirim jawaban, hasilnya diawali R", s == 200 and r["riasec_code_info"]["riasec_code"].startswith("R"), (s, r))
    s, r = call("GET", API + "/kenali-diri/history", token=token)
    check("hasil muncul di riwayat", s == 200 and session in str(r), (s, r))


def catalogue(token):
    s, r = call("GET", API + "/jelajah-profesi/professions?limit=5", token=token)
    check("Kamus Karier berisi profesi", s == 200 and len(r["data"]["data"]) == 5, (s, r))
    s, r = call("GET", API + "/my/membership", token=token)
    check("uji coba 30 hari ditawarkan ke akun baru", s == 200 and r["data"]["starter_trial_days"] == 30, (s, r))


def errors_stay_private(token):
    for method, path, body in (("GET", "/career-plans/bukan-uuid", None), ("GET", "/portfolio/activities/bukan-uuid", None),
                               ("POST", "/career-plans", {"title": 5}), ("GET", "/checkout/transaction/bukan-uuid", None)):
        s, r = call(method, API + path, body, token)
        check(f"{method} {path} tidak membocorkan galat dalam",
              400 <= s < 500 and not re.search(r"SQLSTATE|pq:|goroutine|\.go:|cannot unmarshal", str(r)), (s, r))


def delete_account(token):
    s, r = call("DELETE", API + "/auth/me", {"confirm": "HAPUS"}, token)
    check("hapus akun", s == 200, (s, r))
    check("token lama tidak berlaku", call("GET", API + "/auth/me", token=token)[0] == 401)
    s, r = call("POST", API + "/auth/login", {"email": EMAIL, "password": NEW_PASSWORD})
    check("tidak bisa masuk lagi", s >= 400, (s, r))
    left = sql("SELECT count(*) FROM users")
    check("tidak ada akun tersisa, termasuk akun contoh", left == "0", left)


def routes_need_login(user_token):
    routes = sorted(set(re.findall(r"\[GIN-debug\] (GET|POST|PUT|PATCH|DELETE)\s+(/\S*)", logs("backend"))))
    check("daftar rute terbaca", len(routes) > 100, len(routes))
    open_routes, admin_open = [], []
    for method, path in routes:
        if f"{method} {path}" in PUBLIC:
            continue
        url = BASE + re.sub(r"[:*]\w+", "00000000-0000-4000-8000-000000000000", path)
        s, _ = call(method, url, None if method == "GET" else {})
        if s not in (401, 403):
            open_routes.append(f"{method} {path} -> {s}")
        if "/admin" in path:
            s, _ = call(method, url, None if method == "GET" else {}, user_token)
            if s != 403:
                admin_open.append(f"{method} {path} -> {s}")
    check(f"{len(routes)} rute menolak tanpa login", not open_routes, "\n  ".join([""] + open_routes))
    check("rute admin menolak pengguna biasa", not admin_open, "\n  ".join([""] + admin_open))


def ai_waits_for_backend():
    """AI yang menyala lebih dulu tidak boleh membuat tabel milik backend."""
    sql("CREATE DATABASE setengah")
    psql = COMPOSE + ["exec", "-T", "db", "psql", "-U", "postgres", "-d", "setengah", "-Atqc"]
    # Backend baru membuat tabel, belum mengisi data awal.
    subprocess.run(psql + ["CREATE TABLE profession_sub_categories (id int)"], check=True)
    r = subprocess.run(COMPOSE + ["run", "--rm", "--no-deps", "-e", "DATABASE_URL=postgresql://postgres:uji@db:5432/setengah", "ai"],
                       capture_output=True, text=True, timeout=60)
    tables = subprocess.run(psql + ["SELECT string_agg(tablename, ' ') FROM pg_tables WHERE schemaname = 'public'"],
                            capture_output=True, text=True).stdout.strip()
    check("AI menunggu backend selesai menyiapkan database", r.returncode != 0 and "backend has not" in r.stderr + r.stdout
          and tables == "profession_sub_categories", (r.returncode, tables, (r.stdout + r.stderr)[-200:]))


def main():
    subprocess.run(COMPOSE + ["down", "-v"], check=True, capture_output=True)
    try:
        subprocess.run(COMPOSE + ["build", "--quiet"], check=True)
        print(f"menyala dari database kosong dalam {up('--quiet-pull'):.0f} detik")
        token = sign_up()
        routes_need_login(token)
        if token:
            kenali_diri(token)
            catalogue(token)
            errors_stay_private(token)
            delete_account(token)
        restart_keeps_data()
        failed_migration_never_serves()
        ai_waits_for_backend()
    finally:
        if failures or sys.exc_info()[0]:
            for name in ("backend", "ai"):
                print(f"--- {name}\n" + "\n".join(l for l in logs(name).splitlines() if "GIN-debug" not in l)[-4000:])
        subprocess.run(COMPOSE + ["down", "-v"], capture_output=True)
    if failures:
        sys.exit(f"{len(failures)} pemeriksaan gagal: " + "; ".join(failures))
    print("semua pemeriksaan sistem lulus")


if __name__ == "__main__":
    main()
