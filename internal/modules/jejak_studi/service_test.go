package jejak_studi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE EXTENSION IF NOT EXISTS "uuid-ossp"`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&entity.User{}, &entity.UserEducation{}, &entity.EducationLog{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func newUser(t *testing.T, db *gorm.DB) string {
	t.Helper()
	u := entity.User{ID: uuid.New(), Fullname: "Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "0812", Role: entity.RoleUser}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u.ID.String()
}

func p[T any](v T) *T { return &v }

func college() Record {
	return Record{Status: "ongoing", Level: "s1", Institution: " Universitas Gadjah Mada ", Faculty: "Teknik", Program: "Informatika",
		StartMonth: "2024-08", EndMonth: "2028-07", CurrentSemester: p(5), CurrentSemesterStart: "2026-08",
		NextSemester: p(6), NextSemesterStart: "2027-02", GPA: p(3.61)}
}

func school(level string, grade int) Record {
	return Record{Status: "ongoing", Level: level, Institution: "SMA Negeri 3", Program: "IPA", StartMonth: "2025-07", EndMonth: "2028-05", Grade: p(grade)}
}

func graduated() Record {
	return Record{Status: "completed", Type: "reguler", Level: "s1", Institution: "UGM", Faculty: "Teknik", Program: "Informatika",
		StartMonth: "2024-08", EndMonth: "2028-07", TotalSemesters: p(8), GPA: p(3.7)}
}

func plan() Record {
	return Record{Status: "planned", Level: "s2", StartMonth: "2028-09", EndMonth: "2030-08"}
}

func code(err error) int {
	var e myerror.Error
	if errors.As(err, &e) {
		return e.StatusCode
	}
	return 0
}

func logs(t *testing.T, db *gorm.DB, user string) []string {
	t.Helper()
	var rows []entity.EducationLog
	if err := db.Where("user_id = ?", user).Order("created_at").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Event+":"+r.FromStatus+">"+r.ToStatus)
	}
	return out
}

func TestRecordsAreGroupedByStatus(t *testing.T) {
	db := testDB(t)
	s, ctx, user := NewService(db), context.Background(), newUser(t, db)
	empty, err := s.List(ctx, user)
	if err != nil || empty.Ongoing != nil || empty.Completed == nil || empty.Planned == nil {
		t.Fatalf("empty list = %+v, %v", empty, err)
	}
	made, err := s.Create(ctx, user, college())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []Record{graduated(), plan()} {
		if _, err := s.Create(ctx, user, r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.List(ctx, user)
	if err != nil || got.Ongoing == nil || len(got.Completed) != 1 || len(got.Planned) != 1 {
		t.Fatalf("list = %+v, %v", got, err)
	}
	o := got.Ongoing
	if o.ID != made.ID || o.Institution != "Universitas Gadjah Mada" || o.StartMonth != "2024-08" || o.EndMonth != "2028-07" ||
		o.NextSemesterStart != "2027-02" || *o.CurrentSemester != 5 || *o.GPA != 3.61 {
		t.Fatalf("ongoing = %+v", o)
	}
	if other, _ := s.List(ctx, newUser(t, db)); other.Ongoing != nil || len(other.Completed) != 0 {
		t.Fatalf("other user sees %+v", other)
	}
}

func TestOnlyOneOngoingEvenAtTheSameTime(t *testing.T) {
	db := testDB(t)
	s, user := NewService(db), newUser(t, db)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() { defer wg.Done(); _, errs[i] = s.Create(context.Background(), user, college()) }()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if code(err) != http.StatusConflict {
			t.Errorf("want 409, got %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d ongoing records saved", ok)
	}
}

func TestSameClientIDIsSavedOnce(t *testing.T) {
	db := testDB(t)
	s, ctx, user := NewService(db), context.Background(), newUser(t, db)
	r := college()
	r.ClientID = "1767"
	a, err := s.Create(ctx, user, r)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Create(ctx, user, r)
	if err != nil || a.ID != b.ID {
		t.Fatalf("retry = %+v, %v", b, err)
	}
	if _, err := s.Create(ctx, newUser(t, db), r); err != nil {
		t.Fatalf("same client id for another user: %v", err)
	}
}

func TestGraduateChangesTheSameRecord(t *testing.T) {
	db := testDB(t)
	s, ctx, user := NewService(db), context.Background(), newUser(t, db)
	o, _ := s.Create(ctx, user, college())
	bad := graduated()
	bad.GPA = nil
	if _, err := s.Complete(ctx, user, o.ID, bad); code(err) != http.StatusBadRequest {
		t.Fatalf("missing final gpa: %v", err)
	}
	done, err := s.Complete(ctx, user, o.ID, graduated())
	if err != nil || done.ID != o.ID || done.Status != "completed" || done.CurrentSemester != nil || *done.GPA != 3.7 {
		t.Fatalf("complete = %+v, %v", done, err)
	}
	if got := logs(t, db, user); strings.Join(got, " ") != "created:>ongoing status_changed:ongoing>completed" {
		t.Fatalf("logs = %v", got)
	}
	if _, err := s.Complete(ctx, user, o.ID, graduated()); code(err) != http.StatusConflict {
		t.Fatalf("completing twice: %v", err)
	}
	if _, err := s.Create(ctx, user, college()); err != nil {
		t.Fatalf("next study after graduating: %v", err)
	}
}

func TestStartingAPlan(t *testing.T) {
	db := testDB(t)
	s, ctx, user := NewService(db), context.Background(), newUser(t, db)
	pl, err := s.Create(ctx, user, plan())
	if err != nil {
		t.Fatal(err)
	}
	busy, _ := s.Create(ctx, user, college())
	if _, err := s.Start(ctx, user, pl.ID, college()); code(err) != http.StatusConflict {
		t.Fatalf("second ongoing: %v", err)
	}
	if got, _ := s.List(ctx, user); len(got.Planned) != 1 {
		t.Fatal("a refused start must keep the plan")
	}
	if err := s.Delete(ctx, user, busy.ID); err != nil {
		t.Fatal(err)
	}
	first := college()
	first.CurrentSemester, first.NextSemester, first.GPA = p(1), p(2), nil
	got, err := s.Start(ctx, user, pl.ID, first)
	if err != nil || got.ID != pl.ID || got.Status != "ongoing" || got.GPA != nil {
		t.Fatalf("start = %+v, %v", got, err)
	}
}

func TestUpdateKeepsStatusAndLogsANewSemester(t *testing.T) {
	db := testDB(t)
	s, ctx, user := NewService(db), context.Background(), newUser(t, db)
	o, _ := s.Create(ctx, user, college())
	r := college()
	r.Program = "Sistem Informasi"
	if got, err := s.Update(ctx, user, o.ID, r); err != nil || got.Program != "Sistem Informasi" {
		t.Fatalf("update = %+v, %v", got, err)
	}
	if n := len(logs(t, db, user)); n != 1 {
		t.Fatalf("a plain edit is no transition, %d logs", n)
	}
	r.CurrentSemester, r.NextSemester = p(6), p(7)
	if _, err := s.Update(ctx, user, o.ID, r); err != nil {
		t.Fatal(err)
	}
	if got := logs(t, db, user); got[len(got)-1] != "period_changed:ongoing>ongoing" {
		t.Fatalf("logs = %v", got)
	}
	if _, err := s.Update(ctx, user, o.ID, graduated()); code(err) != http.StatusBadRequest {
		t.Fatalf("status through update: %v", err)
	}
	other := newUser(t, db)
	if _, err := s.Update(ctx, other, o.ID, r); code(err) != http.StatusNotFound {
		t.Fatalf("other user update: %v", err)
	}
	if err := s.Delete(ctx, other, o.ID); code(err) != http.StatusNotFound {
		t.Fatalf("other user delete: %v", err)
	}
	if _, err := s.Complete(ctx, user, "bukan-uuid", graduated()); code(err) != http.StatusNotFound {
		t.Fatalf("bad id: %v", err)
	}
}

func TestSchoolRecords(t *testing.T) {
	db := testDB(t)
	s, ctx := NewService(db), context.Background()
	noMajor := school("sma", 10)
	noMajor.Program = ""
	for name, r := range map[string]Record{"sma": school("sma", 12), "smk year 4": school("smk", 13), "sma without a major": noMajor} {
		got, err := s.Create(ctx, newUser(t, db), r)
		if err != nil || got.CurrentSemester != nil || got.GPA != nil || got.Grade == nil {
			t.Errorf("%s = %+v, %v", name, got, err)
		}
	}
	done := Record{Status: "completed", Level: "sma", Institution: "SMA Negeri 3", StartMonth: "2021-07", EndMonth: "2024-05", FinalScore: "88,5"}
	if got, err := s.Create(ctx, newUser(t, db), done); err != nil || got.FinalScore != "88,5" {
		t.Errorf("completed school = %+v, %v", got, err)
	}
}

func TestInvalidRecordsAreRejected(t *testing.T) {
	db := testDB(t)
	s, user := NewService(db), newUser(t, db)
	edit := func(r Record, f func(*Record)) Record { f(&r); return r }
	smk := school("smk", 11)
	smk.Program = ""
	cases := map[string]Record{
		"no status":         edit(college(), func(r *Record) { r.Status = "" }),
		"bad level":         edit(college(), func(r *Record) { r.Level = "tk" }),
		"no institution":    edit(college(), func(r *Record) { r.Institution = " " }),
		"no faculty":        edit(college(), func(r *Record) { r.Faculty = "" }),
		"text too long":     edit(college(), func(r *Record) { r.Program = strings.Repeat("x", 151) }),
		"bad month":         edit(college(), func(r *Record) { r.StartMonth = "2024-13" }),
		"month out of era":  edit(college(), func(r *Record) { r.StartMonth = "0001-01" }),
		"end before start":  edit(college(), func(r *Record) { r.EndMonth = "2024-08" }),
		"no semester":       edit(college(), func(r *Record) { r.CurrentSemester = nil }),
		"semester order":    edit(college(), func(r *Record) { r.NextSemester = p(5) }),
		"gpa above four":    edit(college(), func(r *Record) { r.GPA = p(4.01) }),
		"no gpa in sem 5":   edit(college(), func(r *Record) { r.GPA = nil }),
		"sma grade 13":      school("sma", 13),
		"smk without major": smk,
		"no total semester": edit(graduated(), func(r *Record) { r.TotalSemesters = nil }),
		"bad type":          edit(graduated(), func(r *Record) { r.Type = "kursus" }),
		"school exchange":   edit(graduated(), func(r *Record) { r.Type, r.Level = "studentExchange", "sma" }),
		"exchange no host":  edit(graduated(), func(r *Record) { r.Type = "studentExchange" }),
		"plan without end":  edit(plan(), func(r *Record) { r.EndMonth = "" }),
		"client id long":    edit(plan(), func(r *Record) { r.ClientID = strings.Repeat("1", 65) }),
	}
	for name, r := range cases {
		if _, err := s.Create(context.Background(), user, r); code(err) != http.StatusBadRequest {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestImportFromThePhone(t *testing.T) {
	db := testDB(t)
	s, ctx, user := NewService(db), context.Background(), newUser(t, db)
	with := func(r Record, id string) Record { r.ClientID = id; return r }
	broken := with(graduated(), "3")
	broken.Institution = ""
	batch := []Record{with(college(), "1"), with(graduated(), "2"), broken, graduated()}
	results := func(in []Record) string {
		got, err := s.Import(ctx, user, in)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, r := range got {
			out = append(out, r.ClientID+"="+r.Result)
		}
		return strings.Join(out, " ")
	}
	if got := results(batch); got != "1=imported 2=imported 3=invalid =invalid" {
		t.Fatalf("first import: %s", got)
	}
	if got := results(batch[:2]); got != "1=exists 2=exists" {
		t.Fatalf("repeated import: %s", got)
	}
	if got := results([]Record{with(college(), "9")}); got != "9=conflict" {
		t.Fatalf("second ongoing: %s", got)
	}
	list, _ := s.List(ctx, user)
	if err := s.Delete(ctx, user, list.Completed[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := results(batch[1:2]); got != "2=deleted" {
		t.Fatalf("a deleted record must not come back: %s", got)
	}
	if _, err := s.Import(ctx, user, make([]Record, maxRecords+1)); code(err) != http.StatusBadRequest {
		t.Fatalf("huge import: %v", err)
	}
}

func TestRecordLimit(t *testing.T) {
	db := testDB(t)
	s, ctx, user := NewService(db), context.Background(), newUser(t, db)
	for range maxRecords {
		if _, err := s.Create(ctx, user, plan()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Create(ctx, user, plan()); code(err) != http.StatusBadRequest {
		t.Fatalf("over the limit: %v", err)
	}
}

func TestOngoingStudyUpdatesTheProfile(t *testing.T) {
	db := testDB(t)
	s, ctx, user := NewService(db), context.Background(), newUser(t, db)
	profile := func() entity.User {
		var u entity.User
		if err := db.Take(&u, "id = ?", user).Error; err != nil {
			t.Fatal(err)
		}
		return u
	}
	imported := school("sma", 11)
	imported.ClientID = "1"
	if _, err := s.Import(ctx, user, []Record{imported}); err != nil {
		t.Fatal(err)
	}
	if u := profile(); u.StudyStatus != "" {
		t.Fatalf("old phone data must not overwrite the profile: %+v", u)
	}
	list, _ := s.List(ctx, user)
	r := school("sma", 12)
	r.Program = ""
	if _, err := s.Update(ctx, user, list.Ongoing.ID, r); err != nil {
		t.Fatal(err)
	}
	if u := profile(); !u.StudyComplete() || u.SchoolType != "sma" || *u.Grade != 12 || u.Major != "Belum ada penjurusan" || u.Semester != nil {
		t.Fatalf("profile of a school student = %+v", u)
	}
	if err := s.Delete(ctx, user, list.Ongoing.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, user, college()); err != nil {
		t.Fatal(err)
	}
	if u := profile(); u.StudyStatus != "mahasiswa" || *u.Semester != 5 || u.Institution != "Universitas Gadjah Mada" || u.Grade != nil || u.Major != "" || u.SchoolType != "" {
		t.Fatalf("profile of a college student = %+v", u)
	}
	if _, err := s.Create(ctx, user, graduated()); err != nil {
		t.Fatal(err)
	}
	if u := profile(); *u.Semester != 5 {
		t.Fatal("a finished study must not touch the profile")
	}
}
