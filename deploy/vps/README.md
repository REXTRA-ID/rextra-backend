# Memasang REXTRA di VPS

Butuh Ubuntu atau Debian dengan Docker, dan domain API yang sudah menunjuk ke
IP VPS. Hanya port 22, 80, dan 443 yang perlu terbuka.

```sh
git clone https://github.com/REXTRA-ID/rextra-backend rextra && cd rextra/deploy/vps
cp env.contoh .env && chmod 600 .env && nano .env
./pasang.sh
curl https://DOMAIN-API/api/siap      # {"message":"siap"}
```

| Perintah | Guna |
| --- | --- |
| `./pasang.sh` | memasang `main` terbaru; versi lama dinyalakan lagi bila gagal |
| `git pull` | memperbarui folder ini sendiri, sebelum `./pasang.sh` |
| `./pasang.sh <commit> <commit>` | memasang versi backend dan REXTRA-AI tertentu |
| `./cadangkan.sh` | cadangan database, disimpan 14 hari |
| `./uji-cadangan.sh` | memastikan cadangan terbaru bisa dipulihkan |
| `docker compose logs -f backend` | catatan berjalan |

Cadangan tiap malam pukul 02.00 WIB, lewat `crontab -e`:

```
0 19 * * * /home/NAMA/rextra/deploy/vps/cadangkan.sh >> /home/NAMA/cadangan.log 2>&1
```

Cadangan berisi data pribadi. Tujuan di luar VPS sebaiknya terenkripsi
(`rclone config`, jenis `crypt`), dan masa simpannya sama: 14 hari.

**Mengembalikan dari cadangan** menimpa data yang sekarang. Hentikan dulu
layanannya, lalu:

```sh
docker compose stop gerbang backend ai
docker compose exec -T db dropdb -U postgres rextra
docker compose exec -T db createdb -U postgres rextra
docker compose exec -T db pg_restore -U postgres -d rextra < cadangan/NAMA.dump
VERSI=$(cat .versi) docker compose up -d
```

Akun yang dihapus setelah tanggal cadangan akan muncul lagi dan harus dihapus
ulang.
