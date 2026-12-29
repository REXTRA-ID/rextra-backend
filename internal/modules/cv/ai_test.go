package cv

import (
	"encoding/json"
	"strings"
	"testing"

	"rextra-backend/internal/entity"
)

// The AI must know whether the user still studies, or it calls a student
// "lulusan" (seen in a real draft, 29-12-2026).
func TestAIEducationCarriesStudyStatus(t *testing.T) {
	got := aiEducation([]entity.CVEducation{
		{Level: "S1", Institution: "Universitas Uji", Program: "Statistika", Start: "2022-08", End: "2026-08", Ongoing: true, GPA: "3,61"},
		{Level: "D3", Institution: "Politeknik Uji", Program: "Akuntansi", Start: "2018-08", End: "2021-07"},
	})
	raw, _ := json.Marshal(got)
	want := `[{"level":"S1","program":"Statistika","ongoing":true,"graduation":"2026-08"},` +
		`{"level":"D3","program":"Akuntansi","ongoing":false,"graduation":"2021-07"}]`
	if string(raw) != want {
		t.Fatalf("got  %s\nwant %s", raw, want)
	}
	// Still no institution, GPA or other personal detail (spec 8.3).
	if strings.Contains(string(raw), "Universitas") || strings.Contains(string(raw), "3,61") {
		t.Fatal("institution or GPA sent to the AI")
	}
}
