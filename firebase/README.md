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
   `FIRESTORE_SERVICE_ACCOUNT_KEY` (base64) dari project yang sama. Jangan ganti
   `FIREBASE_SERVICE_ACCOUNT_KEY`: itu untuk login Google dan project-nya bisa
   berbeda. Di Cloud Run kedua kunci boleh kosong; akun layanannya perlu akses
   Firestore dan Service Account Token Creator.
4. Jalankan migrasi (`--migrate`) agar trigger terpasang.
5. Aplikasi web dan Android (`id.rextra.student`) sudah terdaftar di
   `rextra-environment`, dan project itu menjadi project utama aplikasi di
   `lib/firebase_options.dart`. `android/app/google-services.json` (tidak ikut
   git) harus diunduh dari project yang sama:
   `npx firebase-tools apps:sdkconfig ANDROID 1:1012605951105:android:8b57a29b3572867d940180 --project rextra-environment --out android/app/google-services.json`.
   Dengan berkas project lain, aplikasi tetap jalan tanpa notifikasi.
   Login Google di Android memakai project lain lewat aplikasi Firebase kedua,
   `login-google`, di `lib/core/firebase/firebase_setup.dart`. Di iOS, macOS, dan
   Windows pembaruan langsung dan notifikasi mati sampai aplikasinya didaftarkan;
   sisanya tetap jalan.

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
