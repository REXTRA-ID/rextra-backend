package jejak_studi

import (
	"unicode/utf8"

	"rextra-backend/internal/entity"

	"gorm.io/gorm"
)

const (
	noMajor            = "Belum ada penjurusan"
	profileMaxSemester = 14
	profileMaxMajor    = 100
)

// syncProfile copies the ongoing study to the short study data of the profile,
// so both screens agree. Values the profile cannot hold leave it as it is.
func syncProfile(tx *gorm.DB, e entity.UserEducation) error {
	if e.Status != entity.EducationOngoing {
		return nil
	}
	set := map[string]any{"institution": e.Institution, "semester": nil, "grade": nil, "school_type": "", "major": ""}
	if e.Grade != nil {
		major := e.Program
		if major == "" {
			major = noMajor
		}
		if utf8.RuneCountInString(major) > profileMaxMajor {
			return nil
		}
		set["study_status"], set["school_type"], set["grade"], set["major"] = entity.StudyStatusStudent, e.Level, *e.Grade, major
	} else {
		if *e.CurrentSemester > profileMaxSemester {
			return nil
		}
		set["study_status"], set["semester"] = entity.StudyStatusUniversity, *e.CurrentSemester
	}
	return tx.Model(&entity.User{}).Where("id = ?", e.UserID).Updates(set).Error
}
