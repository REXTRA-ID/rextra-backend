package cv

import "strings"

// keywordTerms are other ways a CV may name a hard skill of Kamus Karier, in
// Indonesian or English. A term must mean the same skill, not a wider one:
// "Google" alone is not "Paid Ads". A skill missing here is still matched by
// its own name.
var keywordTerms = map[string][]string{
	"A/B Testing":                      {"AB testing", "A/B test", "uji A/B", "pengujian A/B", "split testing"},
	"Agile / Scrum":                    {"Agile", "Scrum", "Kanban"},
	"API Documentation":                {"dokumentasi API", "Swagger", "OpenAPI"},
	"AWS":                              {"Amazon Web Services"},
	"B2B Sales":                        {"penjualan B2B", "B2B"},
	"Bash Scripting":                   {"Bash", "shell script", "shell scripting", "skrip shell"},
	"Brand Identity Design":            {"brand identity", "identitas merek", "identitas brand", "identitas visual", "desain logo", "logo design"},
	"Business Development":             {"pengembangan bisnis", "bizdev"},
	"CI/CD Pipeline":                   {"CI/CD", "GitHub Actions", "GitLab CI", "Jenkins"},
	"Code Review":                      {"code reviews", "tinjauan kode", "review kode", "meninjau kode"},
	"Community Building":               {"membangun komunitas", "mengelola komunitas", "community management", "manajemen komunitas"},
	"Competitor Analysis":              {"analisis kompetitor", "analisis pesaing", "competitive analysis", "competitor research", "riset kompetitor"},
	"Content Marketing":                {"pemasaran konten", "content plan", "content planning", "kalender konten", "content calendar", "strategi konten", "content strategy"},
	"Conversion Rate Optimization":     {"CRO", "optimasi konversi", "conversion optimization", "tingkat konversi", "conversion rate"},
	"Copywriting":                      {"copywriter", "menulis copy", "naskah iklan"},
	"Database Optimization":            {"optimasi database", "optimasi basis data", "optimasi query", "optimasi kueri", "query optimization", "query tuning", "indexing"},
	"Design System":                    {"design systems", "sistem desain", "component library", "pustaka komponen"},
	"Developer Relations":              {"DevRel", "developer advocacy"},
	"Docker":                           {"Dockerfile", "docker-compose"},
	"Email Marketing":                  {"pemasaran email", "email campaign", "kampanye email", "newsletter", "Mailchimp"},
	"Financial Modeling":               {"financial model", "model keuangan", "pemodelan keuangan", "proyeksi keuangan"},
	"Fundraising & Investor Relations": {"fundraising", "penggalangan dana", "investor relations", "hubungan investor"},
	"GCP":                              {"Google Cloud", "Google Cloud Platform"},
	"Git & Version Control":            {"Git", "GitHub", "GitLab", "version control"},
	"Golang":                           {"dengan Go", "bahasa Go", "with Go", "in Go", "Go dan", "Go and"},
	"Growth Hacking":                   {"growth marketing", "growth experiment"},
	"gRPC":                             nil,
	"Interaction Design":               {"desain interaksi", "interaction designer"},
	"Java Spring Boot":                 {"Spring Boot"},
	"Kubernetes":                       {"K8s"},
	"Linux Administration":             {"Linux", "Ubuntu"},
	"Marketing Analytics":              {"analitik pemasaran", "analisis pemasaran", "Google Analytics", "GA4", "analisis kampanye", "campaign analysis"},
	"Market Research":                  {"riset pasar", "survei pasar", "penelitian pasar"},
	"Message Queue (Kafka/RabbitMQ)":   {"message queue", "Kafka", "RabbitMQ"},
	"Microservices":                    {"microservice", "layanan mikro"},
	"Monitoring & Observability":       {"monitoring", "observability", "Grafana", "Prometheus"},
	"Motion Design":                    {"motion graphic", "motion graphics", "After Effects"},
	"MySQL":                            nil,
	"Node.js":                          {"NodeJS", "Express.js"},
	"Paid Ads (Meta/Google)":           {"paid ads", "Meta Ads", "Google Ads", "Facebook Ads", "Instagram Ads", "iklan berbayar"},
	"Partnership Management":           {"partnership", "kemitraan", "kerja sama sponsor", "sponsorship"},
	"PostgreSQL":                       {"Postgres"},
	"Product Analytics":                {"analitik produk", "Mixpanel", "Amplitude"},
	"Product Roadmap":                  {"roadmap produk", "peta jalan produk"},
	"Product Strategy":                 {"strategi produk"},
	"Project Management":               {"manajemen proyek", "mengelola proyek", "project manager", "manajer proyek"},
	"Public Speaking":                  {"presentasi", "pembicara", "narasumber", "berbicara di depan umum", "presented", "presenter"},
	"Python":                           nil,
	"Redis":                            nil,
	"REST API Design":                  {"REST API", "RESTful", "RESTful API", "desain API", "API design"},
	"Risk Management":                  {"manajemen risiko", "mitigasi risiko"},
	"SEO":                              {"search engine optimization", "riset kata kunci", "keyword research"},
	"Social Media Marketing":           {"pemasaran media sosial", "media sosial", "social media"},
	"Solution Selling":                 {"solution sales"},
	"Stakeholder Management":           {"stakeholder", "stakeholders", "pemangku kepentingan"},
	"System Design":                    {"desain sistem", "perancangan sistem", "arsitektur sistem", "system architecture"},
	"Technical Writing":                {"dokumentasi teknis", "technical documentation", "penulisan teknis"},
	"Terraform":                        {"infrastructure as code"},
	"Typography":                       {"tipografi"},
	"Usability Testing":                {"usability test", "uji kegunaan", "uji ketergunaan", "uji usabilitas"},
	"User Research":                    {"riset pengguna", "wawancara pengguna", "user interview", "user interviews"},
	"User Story Writing":               {"user story", "user stories"},
	"UX Writing":                       {"UX writer", "microcopy", "UX copy"},
	"Visual Design":                    {"desain visual", "desain grafis", "graphic design"},
	"Wireframing & Prototyping":        {"wireframe", "wireframes", "wireframing", "prototype", "prototypes", "prototyping", "prototipe", "purwarupa"},
}

func termKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// termGroups maps every name and term to all names of the same skill, so
// "Riset pengguna" typed by the user also finds "user research".
var termGroups = func() map[string][]string {
	out := map[string][]string{}
	for name, terms := range keywordTerms {
		group := append([]string{name}, terms...)
		for _, term := range group {
			out[termKey(term)] = group
		}
	}
	return out
}()

// mentionsKeyword finds a skill by any of its known names. For a skill
// without known names, one part of a combined name is enough: "Ahrefs" for
// "Ahrefs / Semrush".
func mentionsKeyword(text, keyword string) bool {
	if mentions(text, keyword) {
		return true
	}
	group, known := termGroups[termKey(keyword)]
	if !known {
		group = keywordParts.Split(keyword, -1)
	}
	for _, term := range group {
		// A single letter ("A" of "A/B") is not a name.
		if len(strings.TrimSpace(term)) > 1 && mentions(text, term) {
			return true
		}
	}
	return false
}
