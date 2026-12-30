package jejak_studi

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"
)

// Record is one education record as the app sends and receives it. Months are
// "YYYY-MM"; end_date and gpa are estimates until the record is completed.
type Record struct {
	ID       string `json:"id"`
	ClientID string `json:"client_id"`
	Status   string `json:"status"`
	Type     string `json:"type"`
	Level    string `json:"level"`

	Institution string `json:"institution"`
	Faculty     string `json:"faculty"`
	Program     string `json:"program"`
	StartMonth  string `json:"start_date"`
	EndMonth    string `json:"end_date"`

	CurrentSemester      *int   `json:"current_semester"`
	CurrentSemesterStart string `json:"current_semester_start"`
	NextSemester         *int   `json:"next_semester"`
	NextSemesterStart    string `json:"next_semester_start"`
	IsFinalSemester      bool   `json:"is_final_semester"`
	Grade                *int   `json:"grade"`

	GPA            *float64 `json:"gpa"`
	TotalSemesters *int     `json:"total_semesters"`
	FinalScore     string   `json:"final_score"`

	ExchangeProgram string `json:"exchange_program"`
	HostInstitution string `json:"host_institution"`
	HostCountry     string `json:"host_country"`
}

const (
	maxText        = 150
	maxShortText   = 50
	maxClientID    = 64
	maxSemester    = 20
	typeRegular    = "reguler"
	typeExchange   = "studentExchange"
	monthLayout    = "2006-01"
	firstValidYear = 1950
	lastValidYear  = 2100
)

var (
	collegeLevels = map[string]bool{"d1": true, "d2": true, "d3": true, "d4": true, "s1": true, "s2": true, "s3": true, "profesi": true, "spesialis": true}
	// schoolGrades holds the last grade; some SMK programs run four years.
	schoolGrades = map[string]int{"sma": 12, "smk": 13}
	studyTypes   = map[string]bool{typeRegular: true, typeExchange: true, "jointDegree": true, "doubleDegree": true}
)

func invalid(format string, a ...any) error {
	return myerror.InvalidRequest(fmt.Errorf(format, a...))
}

// checker collects the first problem, so the field list below reads straight.
type checker struct{ err error }

func (c *checker) fail(format string, a ...any) {
	if c.err == nil {
		c.err = invalid(format, a...)
	}
}

func (c *checker) text(label, v string, limit int, required bool) string {
	v = strings.TrimSpace(v)
	if v == "" && required {
		c.fail("%s wajib diisi", label)
	}
	if utf8.RuneCountInString(v) > limit {
		c.fail("%s maksimal %d karakter", label, limit)
	}
	return v
}

func (c *checker) month(label, v string) time.Time {
	t, err := time.Parse(monthLayout, v)
	if err != nil || t.Year() < firstValidYear || t.Year() > lastValidYear {
		c.fail("%s harus berformat YYYY-MM", label)
	}
	return t
}

func (c *checker) number(label string, v *int, low, high int) *int {
	if v == nil || *v < low || *v > high {
		c.fail("%s harus antara %d dan %d", label, low, high)
	}
	return v
}

// gpa keeps two decimals, as the column does.
func (c *checker) gpa(v *float64, required bool) *float64 {
	if v == nil {
		if required {
			c.fail("IPK wajib diisi")
		}
		return nil
	}
	if !(*v >= 0 && *v <= 4) {
		c.fail("IPK harus antara 0 dan 4")
		return nil
	}
	r := math.Round(*v*100) / 100
	return &r
}

// fill checks r against its status and writes it onto e. Fields that do not
// belong to the status are cleared, so a graduate keeps no running semester.
func fill(e *entity.UserEducation, r Record) error {
	c := &checker{}
	level := strings.ToLower(strings.TrimSpace(r.Level))
	lastGrade, school := schoolGrades[level]
	if !school && !collegeLevels[level] {
		return invalid("jenjang tidak dikenal")
	}
	planned := r.Status == entity.EducationPlanned
	n := entity.UserEducation{
		ID: e.ID, UserID: e.UserID, ClientID: e.ClientID, CreatedAt: e.CreatedAt, LastTransitionAt: e.LastTransitionAt,
		Status: r.Status, Type: typeRegular, Level: level,
		Institution: c.text("nama institusi", r.Institution, maxText, !planned),
		Program:     c.text("program studi", r.Program, maxText, !planned && level != "sma"),
		StartMonth:  c.month("bulan mulai", r.StartMonth),
		EndMonth:    c.month("bulan selesai", r.EndMonth),
	}
	if c.err == nil && !n.EndMonth.After(n.StartMonth) {
		c.fail("bulan selesai harus setelah bulan mulai")
	}
	switch r.Status {
	case entity.EducationPlanned:
		if !school {
			n.Faculty = c.text("fakultas", r.Faculty, maxText, false)
		}
	case entity.EducationOngoing:
		if school {
			n.Grade = c.number("kelas", r.Grade, 10, lastGrade)
			break
		}
		n.Faculty = c.text("fakultas", r.Faculty, maxText, true)
		n.CurrentSemester = c.number("semester saat ini", r.CurrentSemester, 1, maxSemester)
		n.NextSemester = c.number("semester berikutnya", r.NextSemester, 2, maxSemester+1)
		start, next := c.month("mulai semester saat ini", r.CurrentSemesterStart), c.month("mulai semester berikutnya", r.NextSemesterStart)
		n.CurrentSemesterStart, n.NextSemesterStart = &start, &next
		n.IsFinalSemester = r.IsFinalSemester
		if c.err != nil {
			return c.err
		}
		if *n.NextSemester <= *n.CurrentSemester {
			c.fail("semester berikutnya harus lebih besar dari semester saat ini")
		}
		// No grade point exists before the first semester ends.
		n.GPA = c.gpa(r.GPA, *n.CurrentSemester > 1)
	case entity.EducationCompleted:
		n.FinalScore = c.text("nilai akhir", r.FinalScore, maxShortText, false)
		if school {
			if r.Type != "" && r.Type != typeRegular {
				c.fail("jenis studi ini hanya untuk pendidikan tinggi")
			}
			break
		}
		if r.Type != "" {
			n.Type = r.Type
		}
		if !studyTypes[n.Type] {
			c.fail("jenis studi tidak dikenal")
		}
		if n.Type == typeExchange {
			n.ExchangeProgram = c.text("nama program exchange", r.ExchangeProgram, maxText, true)
			n.HostInstitution = c.text("perguruan tinggi tujuan", r.HostInstitution, maxText, true)
			n.HostCountry = c.text("negara tujuan", r.HostCountry, maxText, true)
			break
		}
		n.FinalScore = ""
		n.Faculty = c.text("fakultas", r.Faculty, maxText, true)
		n.TotalSemesters = c.number("total semester", r.TotalSemesters, 1, maxSemester)
		n.GPA = c.gpa(r.GPA, true)
	default:
		c.fail("status harus ongoing, completed, atau planned")
	}
	if c.err != nil {
		return c.err
	}
	*e = n
	return nil
}

func monthText(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(monthLayout)
}

func toRecord(e entity.UserEducation) Record {
	return Record{
		ID: e.ID.String(), ClientID: e.ClientID, Status: e.Status, Type: e.Type, Level: e.Level,
		Institution: e.Institution, Faculty: e.Faculty, Program: e.Program,
		StartMonth: monthText(&e.StartMonth), EndMonth: monthText(&e.EndMonth),
		CurrentSemester: e.CurrentSemester, CurrentSemesterStart: monthText(e.CurrentSemesterStart),
		NextSemester: e.NextSemester, NextSemesterStart: monthText(e.NextSemesterStart),
		IsFinalSemester: e.IsFinalSemester, Grade: e.Grade, GPA: e.GPA, TotalSemesters: e.TotalSemesters,
		FinalScore: e.FinalScore, ExchangeProgram: e.ExchangeProgram, HostInstitution: e.HostInstitution, HostCountry: e.HostCountry,
	}
}

// period is the semester or grade an ongoing record is in, nil otherwise.
func period(e entity.UserEducation) *int {
	if e.Grade != nil {
		return e.Grade
	}
	return e.CurrentSemester
}

func samePeriod(a, b *int) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}
