package service

import mailer "rextra-backend/internal/pkg/email"

const (
	verificationSubject = "Verifikasi akun REXTRA"
	resetSubject        = "Buat kata sandi baru REXTRA"
)

func verificationMail(name, link string) mailer.Page {
	return mailer.Page{
		Rexi: mailer.RexiLetter, Title: "Verifikasi akun kamu", Name: name,
		Preview: "Tinggal satu langkah lagi untuk mengaktifkan akunmu.",
		Text:    []string{"Tinggal satu langkah lagi. Ketuk tombol ini untuk mengaktifkan akun REXTRA kamu. Tautannya berlaku 24 jam."},
		Button:  mailer.Button{Label: "Verifikasi akun", Link: link},
		Note:    "Tidak merasa mendaftar di REXTRA? Abaikan email ini.",
	}
}

func resetMail(name, link string) mailer.Page {
	return mailer.Page{
		Rexi: mailer.RexiLock, Title: "Buat kata sandi baru", Name: name,
		Preview: "Tautannya berlaku 24 jam dan hanya bisa dipakai sekali.",
		Text: []string{
			"Ada permintaan untuk mengganti kata sandi akun REXTRA kamu. Ketuk tombol ini untuk membuat yang baru. Tautannya berlaku 24 jam dan hanya bisa dipakai sekali.",
			"Setelah kata sandinya diganti, akunmu keluar dari semua perangkat. Masuk lagi dengan kata sandi yang baru.",
		},
		Button: mailer.Button{Label: "Buat kata sandi baru", Link: link},
		Note:   "Tidak merasa meminta ini? Abaikan email ini. Kata sandimu tidak berubah.",
	}
}
