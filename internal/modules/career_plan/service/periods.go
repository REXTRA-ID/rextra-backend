package service

import (
	"fmt"
	"time"

	"rextra-backend/internal/entity"
)

const monthLayout = "2006-01"

var (
	jakarta    = time.FixedZone("WIB", 7*60*60)
	monthNames = [...]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
)

// Period is one part of the roadmap. End is its last month; the last period
// has none, so every later step has a place.
type Period struct {
	Label string `json:"label"`
	Start string `json:"start"`
	End   string `json:"end"`
	Steps []Step `json:"steps"`

	start, end time.Time
}

func newPeriod(label string, start, end time.Time) Period {
	p := Period{Label: label, Start: start.Format(monthLayout), Steps: []Step{}, start: start, end: end}
	if !end.IsZero() {
		p.End = end.Format(monthLayout)
	}
	return p
}

func firstOfMonth(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

const maxStudyPeriods = 16

// periods splits the time ahead by what the user is studying: semesters, or
// school grades, up to graduation. Without a running study it uses half years
// for as long as the goal term says.
func periods(study *entity.UserEducation, goalTerm string, now time.Time) (string, []Period) {
	now = firstOfMonth(now)
	switch {
	case study != nil && study.Grade != nil:
		return "kelas", schoolPeriods(study, now)
	case study != nil && study.CurrentSemester != nil && study.CurrentSemesterStart != nil && study.NextSemesterStart != nil:
		return "semester", semesterPeriods(study)
	}
	half := time.Date(now.Year(), (now.Month()-1)/6*6+1, 1, 0, 0, 0, 0, time.UTC)
	n := 6
	if goalTerm == "short" {
		n = 2
	}
	out := []Period{}
	for range n {
		last := half.AddDate(0, 5, 0)
		out = append(out, newPeriod(fmt.Sprintf("%s–%s %d", monthNames[half.Month()-1], monthNames[last.Month()-1], half.Year()), half, last))
		half = half.AddDate(0, 6, 0)
	}
	return "waktu", append(out, newPeriod("Setelahnya", half, time.Time{}))
}

func semesterPeriods(e *entity.UserEducation) []Period {
	start, next, semester := *e.CurrentSemesterStart, *e.NextSemesterStart, *e.CurrentSemester
	if !next.After(start) {
		next = start.AddDate(0, 6, 0)
	}
	if e.IsFinalSemester && e.EndMonth.After(start) {
		next = e.EndMonth.AddDate(0, 1, 0)
	}
	out := []Period{}
	for {
		end := next.AddDate(0, -1, 0)
		// The last semester ends at graduation when that comes first.
		if e.EndMonth.After(start) && e.EndMonth.Before(end) {
			end = e.EndMonth
		}
		out = append(out, newPeriod(fmt.Sprintf("Semester %d", semester), start, end))
		start, next, semester = next, next.AddDate(0, 6, 0), semester+1
		if e.IsFinalSemester || !start.Before(e.EndMonth) || len(out) == maxStudyPeriods {
			return append(out, newPeriod("Setelah lulus", end.AddDate(0, 1, 0), time.Time{}))
		}
	}
}

func schoolPeriods(e *entity.UserEducation, now time.Time) []Period {
	year := now.Year()
	if now.Month() < time.July {
		year--
	}
	lastGrade := 12
	if e.Level == entity.SchoolTypeSMK {
		lastGrade = 13
	}
	out := []Period{}
	for grade := *e.Grade; ; grade++ {
		start := time.Date(year, time.July, 1, 0, 0, 0, 0, time.UTC)
		end := start.AddDate(0, 11, 0)
		if e.EndMonth.After(start) && e.EndMonth.Before(end) {
			end = e.EndMonth
		}
		out = append(out, newPeriod(fmt.Sprintf("Kelas %d", grade), start, end))
		year++
		if grade >= lastGrade || !end.Before(e.EndMonth) {
			return append(out, newPeriod("Setelah lulus", end.AddDate(0, 1, 0), time.Time{}))
		}
	}
}
