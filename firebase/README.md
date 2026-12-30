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
   `rextra-environment`. Opsi Android untuk Firestore ada di
   `lib/core/live/live_updates.dart`, terpisah dari `firebase_options.dart` yang
   di HP memakai project login Google. Di iOS, macOS, dan Windows pembaruan
   langsung mati sampai aplikasinya didaftarkan dan opsinya ditambahkan di sana;
   sisanya tetap jalan.
