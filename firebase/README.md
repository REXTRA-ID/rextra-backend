# Firestore

PostgreSQL tetap sumber data. Firestore hanya mengabari aplikasi bahwa status
pembayaran atau saldo token berubah, lalu aplikasi membaca datanya dari API.

```
token_wallet / payment_transactions
  -> trigger -> realtime_outbox -> internal/modules/realtime -> Firestore -> aplikasi
```

Trigger dipakai karena REXTRA-AI juga mengubah `token_wallet` langsung. Kalau
Firestore mati, perubahan menunggu di `realtime_outbox` dan pembayaran tetap jalan.

| Dokumen | Isi |
| --- | --- |
| `users/{user_id}/live/wallet` | `balance`, `updated_at` |
| `users/{user_id}/payments/{transaction_id}` | `status`, `updated_at` |

Aplikasi masuk lewat `POST /api/v1/realtime/session`. Aturan akses ada di
`firestore.rules`: pengguna hanya membaca miliknya, tidak ada klien yang menulis.

## Emulator lokal

Butuh Node dan Java 25 atau lebih baru. Dari folder ini:

```bash
npx firebase-tools emulators:start --project demo-rextra
```

Env backend: `FIRESTORE_PROJECT_ID=demo-rextra`,
`FIRESTORE_EMULATOR_HOST=127.0.0.1:8085`,
`FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099`, dan
kedua `*_SERVICE_ACCOUNT_KEY` dikosongkan. Di dalam Docker, `127.0.0.1` adalah
container itu sendiri; jalankan dengan `--network host`.

Aplikasi: `flutter run --dart-define=FIREBASE_EMULATOR_HOST=127.0.0.1`
(emulator Android: `10.0.2.2`).

## Project asli

Di `rextra-environment`, langkah 1 dan 2 sudah selesai (30 Desember 2026).
Ulangi langkah 2 setiap kali `firestore.rules` berubah.

1. Firestore Console: buat database `(default)` mode production. Lokasinya
   tidak bisa diganti setelah dibuat.
2. Pasang aturan: `npx firebase-tools deploy --only firestore:rules --project <project>`.
3. Env backend: `FIRESTORE_PROJECT_ID=<project>` dan
   `FIRESTORE_SERVICE_ACCOUNT_KEY` (base64) dari project yang sama. Login
   Google memakai `FIREBASE_SERVICE_ACCOUNT_KEY`; lihat bagian Login Google. Di
   Cloud Run kunci Firestore boleh kosong; akun layanannya perlu akses Firestore
   dan Service Account Token Creator.
4. Jalankan migrasi (`--migrate`) agar trigger terpasang.
5. Aplikasi web dan Android (`id.rextra.student`) sudah terdaftar di
   `rextra-environment`, dan project itu menjadi project utama aplikasi di
   `lib/firebase_options.dart`. `android/app/google-services.json` (tidak ikut
   git) harus diunduh dari project yang sama:
   `npx firebase-tools apps:sdkconfig ANDROID 1:1012605951105:android:8b57a29b3572867d940180 --project rextra-environment --out android/app/google-services.json`.
   Dengan berkas project lain, aplikasi tetap jalan tanpa notifikasi.
   Di iOS, macOS, dan Windows pembaruan langsung dan notifikasi mati sampai
   aplikasinya didaftarkan; sisanya tetap jalan.

## Login Google

Aplikasi Android, web, dan backend harus memakai project yang sama
(`rextra-environment`): `FIREBASE_SERVICE_ACCOUNT_KEY` dari project lain menolak
semua login Google. Akun REXTRA dicocokkan lewat email, bukan UID Firebase.

Setiap kunci penanda tangan Android harus terdaftar, kalau tidak login gagal
dengan `ApiException: 10`:

```bash
npx firebase-tools apps:android:sha:create 1:1012605951105:android:8b57a29b3572867d940180 <SHA-1> --project rextra-environment
```

SHA-1 kunci debug: `keytool -list -v -keystore ~/.android/debug.keystore -storepass android`.
Untuk Play Store, daftarkan kunci unggah dan kunci penandatanganan aplikasi dari
Play Console. Satu pasangan paket dan SHA-1 hanya boleh ada di satu project:
dua SHA-1 `id.rextra.student` masih terdaftar di `try-oauth-73caf` (`509f1e6a...`
dan `5ae151a9...`) dan harus dihapus di sana dulu. Setelah menambah kunci, unduh
ulang `google-services.json`.

## Notifikasi HP (FCM)

Tidak ada antrean. Tiap 5 detik `internal/modules/push` menghitung dari data
sekarang apa yang perlu dikabarkan, lalu mencatatnya di `push_sent` supaya tidak
terkirim dua kali. Hanya HP yang notifikasinya dinyalakan pengguna (`push_devices`,
paling banyak 10 per pengguna) yang menerima.

| Kabar | Kapan |
| --- | --- |
| Pembayaran berhasil, gagal, kedaluwarsa | begitu statusnya berubah |
| Paket berbayar hampir berakhir | 7, 3, dan 1 hari sebelumnya, 09.00-20.00 WIB |
| Tahap Pantau Kegiatan | sehari sebelum dan pada harinya, 09.00-20.00 WIB, digabung satu per hari |

Menyalakannya:

1. Aktifkan Firebase Cloud Messaging API (V1) di project.
2. Env backend: `FCM_PROJECT_ID=<project>`, harus sama dengan project utama
   aplikasi. `FCM_SERVICE_ACCOUNT_KEY` boleh kosong; yang dipakai lalu
   `FIRESTORE_SERVICE_ACCOUNT_KEY`. Kosongkan `FCM_PROJECT_ID` untuk mematikan;
   aplikasi menyembunyikan sakelarnya.
3. Jalankan migrasi (`--migrate`).
4. Di Cloud Run: CPU selalu aktif dan minimal satu instance, karena pengirimnya
   berjalan di luar permintaan HTTP.

## Foto di Cloud Storage

Pas foto CV dan foto profil disimpan di bucket privat. Keduanya terpisah:
mengganti foto profil tidak mengubah CV. Aplikasi mengambilnya lewat
`GET /api/v1/cv-photo/image` dan `GET /api/v1/profile-photo/image`, hanya untuk
pemiliknya: tidak ada tautan publik dan tidak ada aturan Storage untuk klien.
PostgreSQL menyimpan nama berkas acaknya (`object_key` di `user_photos` dan
`profile_photos`). Tanpa `PHOTO_BUCKET`, foto disimpan di PostgreSQL.

Trigger mencatat berkas yang tidak dipakai lagi di `photo_deletions`, termasuk
saat akunnya dihapus, dan backend menghapusnya dari bucket dalam sekitar 15
detik. Kalau bucket sedang bermasalah, penghapusan diulang.

Bucket `rextra-environment-foto` di project `rextra-environment` sudah dibuat
dengan pengaturan di bawah, dan akun layanan Firebase Admin SDK sudah bisa
memakainya. Untuk project lain:

1. Buat bucket sendiri, bukan bucket bawaan Firebase: lokasi `asia-southeast2`
   (tidak bisa diganti), kelas Standard, akses seragam, pencegahan akses publik
   aktif, tanpa versi berkas, dan **soft delete 0 hari**. Bawaannya 7 hari, jadi
   foto yang sudah dihapus pengguna masih bisa dipulihkan selama itu.
2. Beri akun layanan backend peran Storage Object User di bucket itu saja.
3. Jalankan migrasi (`--migrate`).
4. Env backend: `PHOTO_BUCKET=<bucket>`. `PHOTO_SERVICE_ACCOUNT_KEY` boleh kosong;
   yang dipakai lalu `FIRESTORE_SERVICE_ACCOUNT_KEY`, dan di Cloud Run akun
   layanannya sendiri.

Foto lama di PostgreSQL dipindahkan otomatis setelah backend menyala. Jangan
mengosongkan `PHOTO_BUCKET` sesudah itu: foto di bucket tidak bisa dimuat sampai
env-nya diisi lagi.
