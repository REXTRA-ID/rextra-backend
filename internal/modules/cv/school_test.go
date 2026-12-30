package cv

import (
	"strings"
	"testing"

	"rextra-backend/internal/entity"
)

func TestSchoolEducationInTheCV(t *testing.T) {
	c := &entity.CVContent{Education: []entity.CVEducation{{Level: "SMK", Institution: "SMKN 1", Program: "RPL", Start: "2024-07", End: "2027-05", Ongoing: true}}}
	it := JobItem{Quote: "Lulusan SMK semua jurusan"}
	matchEducation(&it, c)
	if !strings.Contains(it.Hint, "masih sekolah") || strings.Contains(it.Hint, "kuliah") {
		t.Errorf("hint for a school student = %q", it.Hint)
	}
	c.Education[0].Ongoing = false
	it = JobItem{Quote: "Minimal SMA/SMK semua jurusan"}
	if matchEducation(&it, c); it.Status != JobInCV || it.Evidence != "SMK RPL" {
		t.Errorf("SMK graduate = %+v", it)
	}

	sma := entity.CVEducation{Level: "SMA/MA", Institution: "SMAN 3", Start: "2021-07", End: "2024-05"}
	if cr := checkEducationQuality(&entity.CVContent{Education: []entity.CVEducation{sma}}); cr.Status != StatusGood {
		t.Errorf("SMA without a major is complete: %+v", cr)
	}
	sma.Level = "S1"
	if cr := checkEducationQuality(&entity.CVContent{Education: []entity.CVEducation{sma}}); cr.Status == StatusGood {
		t.Error("S1 without a study program is not complete")
	}
}
