package cv

import "testing"

func TestKeywordTerms(t *testing.T) {
	for _, tc := range []struct {
		text, keyword string
		want          bool
	}{
		{"Membuat REST API dengan Go", "REST API Design", true},
		{"Membuat REST API dengan Go", "Golang", true},
		{"Melakukan riset pengguna ke 12 orang", "User Research", true},
		{"Membuat prototipe di Figma", "Wireframing & Prototyping", true},
		{"Optimasi query PostgreSQL", "Database Optimization", true},
		{"Menjalankan iklan Meta Ads", "Paid Ads (Meta/Google)", true},
		{"Memakai Git untuk kerja tim", "Git & Version Control", true},
		{"Memimpin sprint Scrum", "Agile / Scrum", true},
		{"Konsumsi pesan dari Kafka", "Message Queue (Kafka/RabbitMQ)", true},
		{"Conducted user research", "Riset pengguna", true}, // the user's own skill name
		// Near misses that must not count.
		{"Mengolah data di Google Sheets", "Paid Ads (Meta/Google)", false},
		{"Built a landing page", "A/B Testing", false},
		{"Mengikuti rapat go live", "Golang", false},
		{"Membuat API sederhana", "API Documentation", false},
		{"Menulis laporan harian", "Technical Writing", false},
		// A keyword without known terms still accepts one part of its name.
		{"Memakai Ahrefs", "Ahrefs / Semrush", true},
		{"Punya a di sini", "A/Z Uji", false},
	} {
		if got := mentionsKeyword(tc.text, tc.keyword); got != tc.want {
			t.Errorf("%q in %q = %v", tc.keyword, tc.text, got)
		}
	}
}

func TestKeywordTermsBelongToOneSkill(t *testing.T) {
	seen := map[string]string{}
	for name, terms := range keywordTerms {
		for _, term := range append([]string{name}, terms...) {
			k := termKey(term)
			if other, ok := seen[k]; ok {
				t.Errorf("%q is listed for %q and %q", term, other, name)
			}
			seen[k] = name
		}
	}
}
