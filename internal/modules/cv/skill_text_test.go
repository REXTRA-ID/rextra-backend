package cv

import "testing"

func TestSkillSentenceKnowsPartsOfCombinedNames(t *testing.T) {
	cases := map[string]string{
		"Message Queue (Kafka/RabbitMQ)": "Mengirim pesan lewat Kafka",
		"Git & Version Control":          "Menyimpan kode di Git",
		"Docker / Podman":                "Menjalankan layanan dengan Podman",
		"Golang":                         "",
	}
	text := "Mengirim pesan lewat Kafka. Menyimpan kode di Git. Menjalankan layanan dengan Podman."
	for skill, want := range cases {
		if got := SkillSentence(text, skill); got != want {
			t.Errorf("%s: %q, want %q", skill, got, want)
		}
	}
}
