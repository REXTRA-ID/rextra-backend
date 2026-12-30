package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func month(v string) time.Time {
	t, err := time.Parse("2006-01", v)
	if err != nil {
		panic(err)
	}
	return t
}

func ptr[T any](v T) *T { return &v }

func labels(list []Period) string {
	out := []string{}
	for _, p := range list {
		out = append(out, fmt.Sprintf("%s %s..%s", p.Label, p.Start, p.End))
	}
	return strings.Join(out, " | ")
}

func TestPeriods(t *testing.T) {
	college := entity.UserEducation{Level: "s1", CurrentSemester: ptr(6), CurrentSemesterStart: ptr(month("2027-02")),
		NextSemester: ptr(7), NextSemesterStart: ptr(month("2027-08")), EndMonth: month("2028-07")}
	final := college
	final.IsFinalSemester, final.EndMonth = true, month("2027-07")
	sma := entity.UserEducation{Level: "sma", Grade: ptr(11), EndMonth: month("2028-05")}
	odd := college
	odd.EndMonth = month("2026-01") // graduation estimate already behind
	cases := []struct {
		name, now, term, basis, want string
		edu                          *entity.UserEducation
	}{
		{"college", "2027-03", "medium", "semester", "Semester 6 2027-02..2027-07 | Semester 7 2027-08..2028-01 | Semester 8 2028-02..2028-07 | Setelah lulus 2028-08..", &college},
		{"final semester", "2027-03", "medium", "semester", "Semester 6 2027-02..2027-07 | Setelah lulus 2027-08..", &final},
		{"estimate behind", "2027-03", "medium", "semester", "Semester 6 2027-02..2027-07 | Setelah lulus 2027-08..", &odd},
		{"school", "2026-12", "long", "kelas", "Kelas 11 2026-07..2027-06 | Kelas 12 2027-07..2028-05 | Setelah lulus 2028-06..", &sma},
		{"no study, short", "2026-12", "short", "waktu", "Juli–Desember 2026 2026-07..2026-12 | Januari–Juni 2027 2027-01..2027-06 | Setelahnya 2027-07..", nil},
	}
	for _, c := range cases {
		basis, got := periods(c.edu, c.term, month(c.now))
		if basis != c.basis || labels(got) != c.want {
			t.Errorf("%s: %s\n got %s\nwant %s", c.name, basis, labels(got), c.want)
		}
	}
	if _, got := periods(nil, "long", month("2026-12")); len(got) != 7 {
		t.Errorf("long goal without a study: %d periods", len(got))
	}
}

// roadmapDB has one profession with four skills and an alias.
func roadmapDB(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	db := testDB(t)
	if err := db.AutoMigrate(&entity.UserEducation{}, &entity.CareerPlanStep{}, &entity.PortfolioSemester{}, &entity.PortfolioActivity{},
		&entity.ProfessionMainCategory{}, &entity.ProfessionSubCategory{}, &entity.RiasecCode{}, &entity.Skill{}, &entity.Tool{},
		&entity.Profession{}, &entity.ProfessionAlias{}, &entity.ProfessionSkill{}, &entity.ProfessionTool{}); err != nil {
		t.Fatal(err)
	}
	tag := strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	name := "Perakit " + tag
	run := func(q string, a ...any) {
		if err := db.Exec(q, a...).Error; err != nil {
			t.Fatal(err)
		}
	}
	var main, sub, id int64
	scan := func(dst *int64, q string, a ...any) {
		if err := db.Raw(q, a...).Scan(dst).Error; err != nil {
			t.Fatal(err)
		}
	}
	scan(&main, `INSERT INTO profession_main_categories (code, name, description) VALUES (?, ?, '') RETURNING id`, tag, "M"+tag)
	scan(&sub, `INSERT INTO profession_sub_categories (main_category_id, code, name, description) VALUES (?, ?, ?, '') RETURNING id`, main, tag, "S"+tag)
	t.Cleanup(func() {
		run(`DELETE FROM professions WHERE name = ?`, name)
		run(`DELETE FROM skills WHERE name LIKE ?`, "%"+tag)
		run(`DELETE FROM profession_sub_categories WHERE id = ?`, sub)
		run(`DELETE FROM profession_main_categories WHERE id = ?`, main)
	})
	scan(&id, `INSERT INTO professions (slug, name, main_category_id, sub_category_id) VALUES (?, ?, ?, ?) RETURNING id`, tag, name, main, sub)
	for i, s := range []string{"Alfa", "Beta", "Gama", "Delta"} {
		var skill int64
		scan(&skill, `INSERT INTO skills (name) VALUES (?) RETURNING id`, s+" "+tag)
		priority := "wajib"
		if i == 3 {
			priority = "dianjurkan"
		}
		run(`INSERT INTO profession_skill_rels (profession_id, skill_id, skill_type, priority) VALUES (?, ?, 'hard', ?)`, id, skill, priority)
	}
	return db, tag
}

func newRoadmap(db *gorm.DB) CareerPlanService {
	s := NewCareerPlan(db).(*careerPlanService)
	s.now = func() time.Time { return month("2026-12").AddDate(0, 0, 14) }
	return s
}

func TestSkillsAreComparedWithTheProfession(t *testing.T) {
	db, tag := roadmapDB(t)
	svc, ctx, user := newRoadmap(db), context.Background(), newUser(t, db)
	uid := uuid.MustParse(user)
	sem := entity.PortfolioSemester{UserID: uid, Semester: 5, Status: "ongoing"}
	if err := db.Create(&sem).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.PortfolioActivity{SemesterID: sem.ID, UserID: uid, Name: "Lomba", Category: "x", Role: "Ketua",
		StartDate: month("2026-01"), Activities: "Mengatur tim. Memakai Alfa " + tag + " setiap hari."}).Error; err != nil {
		t.Fatal(err)
	}
	req := validPlan()
	req.TargetPositions, req.Skills = []string{"Perakit " + tag, "Profesi yang tidak ada"}, []string{"beta " + tag}
	plan, err := svc.Create(ctx, user, req)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Roadmap(ctx, user, plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Targets) != 2 || got.Targets[0].Profession != "Perakit "+tag || got.Targets[1].Profession != "" || got.Targets[1].Skills == nil {
		t.Fatalf("targets = %+v", got.Targets)
	}
	out := []string{}
	for _, s := range got.Targets[0].Skills {
		out = append(out, strings.TrimSuffix(s.Name, " "+tag)+":"+s.Status+":"+s.Priority)
	}
	if strings.Join(out, " ") != "Alfa:shown:wajib Beta:claimed:wajib Gama:missing:wajib Delta:missing:dianjurkan" {
		t.Fatalf("skills = %v", out)
	}
	if a := got.Targets[0].Skills[0]; a.Activity != "Lomba" || a.Evidence != "Memakai Alfa "+tag+" setiap hari" {
		t.Fatalf("evidence = %+v", a)
	}

	// A tag also shows a skill, without a sentence to quote.
	db.Exec(`UPDATE portfolio_activities SET skills = ? WHERE user_id = ?`, `["gama `+tag+`"]`, uid)
	tagged, err := svc.Roadmap(ctx, user, plan.ID)
	if err != nil || tagged.Targets[0].Skills[2].Status != "shown" || tagged.Targets[0].Skills[2].Evidence != "" || tagged.Targets[0].Skills[2].Activity != "Lomba" {
		t.Fatalf("tagged = %+v, %v", tagged.Targets, err)
	}
	db.Exec(`UPDATE portfolio_activities SET skills = '[]' WHERE user_id = ?`, uid)

	n, err := svc.SuggestSteps(ctx, user, plan.ID)
	if err != nil || n != 2 {
		t.Fatalf("suggest = %d, %v", n, err)
	}
	if n, err = svc.SuggestSteps(ctx, user, plan.ID); err != nil || n != 0 {
		t.Fatalf("suggesting again = %d, %v", n, err)
	}
	got, _ = svc.Roadmap(ctx, user, plan.ID)
	// medium goal: six half years, two skills, so the first and the fourth.
	if a, b := got.Periods[0].Steps, got.Periods[3].Steps; len(a) != 1 || a[0].Skill != "Gama "+tag || a[0].TargetMonth != "2026-12" || len(b) != 1 || b[0].Skill != "Delta "+tag {
		t.Fatalf("periods = %+v", got.Periods)
	}
	step := got.Periods[0].Steps[0]
	if _, err := svc.UpdateStep(ctx, user, plan.ID, step.ID, StepRequest{Title: step.Title, TargetMonth: step.TargetMonth, Done: true}); err != nil {
		t.Fatal(err)
	}
	got, _ = svc.Roadmap(ctx, user, plan.ID)
	if s := got.Targets[0].Skills[2]; s.Status != "claimed" || got.Done != 1 || got.Total != 2 {
		t.Fatalf("a finished step counts as the user's claim: %+v, %d/%d", s, got.Done, got.Total)
	}
}

func TestStepsFollowTheStudyAndStayPrivate(t *testing.T) {
	db, _ := roadmapDB(t)
	svc, ctx, user, other := newRoadmap(db), context.Background(), newUser(t, db), newUser(t, db)
	uid := uuid.MustParse(user)
	if err := db.Create(&entity.UserEducation{UserID: uid, Status: entity.EducationOngoing, Level: "s1", Type: "reguler",
		StartMonth: month("2024-08"), EndMonth: month("2028-07"), CurrentSemester: ptr(5), CurrentSemesterStart: ptr(month("2026-08")),
		NextSemester: ptr(6), NextSemesterStart: ptr(month("2027-02"))}).Error; err != nil {
		t.Fatal(err)
	}
	plan, err := svc.Create(ctx, user, validPlan())
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"2026-07", "2026-10", "2027-04", "2030-01"} {
		if _, err := svc.AddStep(ctx, user, plan.ID, StepRequest{Title: " Langkah " + m, TargetMonth: m}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := svc.Roadmap(ctx, user, plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	last := got.Periods[len(got.Periods)-1]
	if got.Basis != "semester" || len(got.Earlier) != 1 || len(got.Periods[0].Steps) != 1 || len(got.Periods[1].Steps) != 1 || len(last.Steps) != 1 {
		t.Fatalf("roadmap = %+v", got)
	}
	if got.Late != 2 || !got.Periods[0].Steps[0].Late || got.Periods[1].Steps[0].Late {
		t.Fatalf("late = %d, %+v", got.Late, got.Periods[0].Steps)
	}
	step := got.Earlier[0]
	bad := map[string]StepRequest{"no title": {Title: " ", TargetMonth: "2027-01"}, "long": {Title: strings.Repeat("x", 121), TargetMonth: "2027-01"}, "month": {Title: "x", TargetMonth: "2027"}}
	for name, r := range bad {
		if _, err := svc.AddStep(ctx, user, plan.ID, r); status(err) != http.StatusBadRequest {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := svc.Roadmap(ctx, other, plan.ID); status(err) != http.StatusNotFound {
		t.Errorf("other roadmap: %v", err)
	}
	if _, err := svc.UpdateStep(ctx, other, plan.ID, step.ID, StepRequest{Title: "x", TargetMonth: "2027-01"}); status(err) != http.StatusNotFound {
		t.Errorf("other update: %v", err)
	}
	if err := svc.DeleteStep(ctx, other, plan.ID, step.ID); status(err) != http.StatusNotFound {
		t.Errorf("other delete: %v", err)
	}
	if err := svc.DeleteStep(ctx, user, plan.ID, step.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, user, plan.ID); err != nil {
		t.Fatal(err)
	}
	var left int64
	db.Model(&entity.CareerPlanStep{}).Where("plan_id = ?", plan.ID).Count(&left)
	if left != 0 {
		t.Errorf("%d steps left behind", left)
	}
}

func TestPlanAcceptsSchoolLevelsAndManySkills(t *testing.T) {
	db := testDB(t)
	svc, user := NewCareerPlan(db), newUser(t, db)
	for _, level := range []string{"SMA", "SMK"} {
		r := validPlan()
		r.Level = level
		r.Skills = strings.Split("a,b,c,d,e,f,g,h,i,j,k,l", ",")
		if got, err := svc.Create(context.Background(), user, r); err != nil || len(got.Skills) != 12 {
			t.Errorf("%s: %+v, %v", level, got, err)
		}
	}
}

func TestOptionsListProfessionsWithTheirSkills(t *testing.T) {
	db, tag := roadmapDB(t)
	list, err := NewCareerPlan(db).Options(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.Name == "Perakit "+tag {
			if len(p.Skills) != 4 || p.Skills[3] != "Delta "+tag {
				t.Fatalf("skills = %v", p.Skills)
			}
			return
		}
	}
	t.Fatal("profession missing")
}
