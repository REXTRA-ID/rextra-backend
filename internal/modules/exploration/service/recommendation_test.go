package service

import (
	"context"
	"testing"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// recDB adds a profession that needs Alfa and Beta (wajib) and Delta
// (dianjurkan), all named with a tag of their own.
func recDB(t *testing.T) (*gorm.DB, *explorationService, string) {
	t.Helper()
	db, s := catalogDB(t)
	if err := db.AutoMigrate(&entity.CareerPlan{}, &entity.PortfolioSemester{}, &entity.PortfolioActivity{}, &entity.ProfessionMainCategory{}, &entity.ProfessionSubCategory{},
		&entity.RiasecCode{}, &entity.Skill{}, &entity.Tool{}, &entity.Profession{}, &entity.ProfessionAlias{}, &entity.ProfessionSkill{}, &entity.ProfessionTool{}); err != nil {
		t.Fatal(err)
	}
	tag := uuid.NewString()[:8]
	scan := func(q string, a ...any) (id int64) {
		if err := db.Raw(q, a...).Scan(&id).Error; err != nil {
			t.Fatal(err)
		}
		return id
	}
	main := scan(`INSERT INTO profession_main_categories (code, name, description) VALUES (?, ?, '') RETURNING id`, tag, "M"+tag)
	sub := scan(`INSERT INTO profession_sub_categories (main_category_id, code, name, description) VALUES (?, ?, ?, '') RETURNING id`, main, tag, "S"+tag)
	t.Cleanup(func() {
		db.Exec(`DELETE FROM professions WHERE slug = ?`, tag)
		db.Exec(`DELETE FROM skills WHERE name LIKE ?`, "%"+tag)
		db.Exec(`DELETE FROM profession_sub_categories WHERE id = ?`, sub)
		db.Exec(`DELETE FROM profession_main_categories WHERE id = ?`, main)
	})
	p := scan(`INSERT INTO professions (slug, name, main_category_id, sub_category_id) VALUES (?, ?, ?, ?) RETURNING id`, tag, "Perakit "+tag, main, sub)
	for name, priority := range map[string]string{"Alfa": "wajib", "Beta": "wajib", "Delta": "dianjurkan"} {
		k := scan(`INSERT INTO skills (name) VALUES (?) RETURNING id`, name+" "+tag)
		if err := db.Exec(`INSERT INTO profession_skill_rels (profession_id, skill_id, skill_type, priority) VALUES (?, ?, 'hard', ?)`, p, k, priority).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db, s, tag
}

func addPlan(t *testing.T, db *gorm.DB, uid, positions string) {
	t.Helper()
	if err := db.Exec(`INSERT INTO career_plans (user_id, name, study_program, level, graduation_year, goal_term, target_positions, created_at, updated_at)
		VALUES (?, 'Rencana', 'Informatika', 'S1', 2028, 'short', ?::jsonb, now(), now())`, uid, positions).Error; err != nil {
		t.Fatal(err)
	}
}

func TestRecommendationsMatchMissingSkillsAndTargets(t *testing.T) {
	db, s, tag := recDB(t)
	ctx := context.Background()
	uid := newUser(t, db)
	addPlan(t, db, uid, `["Perakit `+tag+` Junior", "Penjinak Awan"]`)
	// Beta sudah terlihat di portofolio, jadi bukan alasan lagi.
	sem := entity.PortfolioSemester{UserID: uuid.MustParse(uid), Semester: 1}
	if err := db.Create(&sem).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.PortfolioActivity{UserID: uuid.MustParse(uid), SemesterID: sem.ID, Name: "Proyek", Skills: []string{"Beta " + tag}}).Error; err != nil {
		t.Fatal(err)
	}
	add := func(title, desc string, more ...func(*entity.ExplorationCatalogItem)) entity.ExplorationCatalogItem {
		it := entity.ExplorationCatalogItem{Title: title, Description: desc, Type: "Kursus", IsPublished: true}
		for _, f := range more {
			f(&it)
		}
		return addItem(t, db, it)
	}
	add("Kursus Beta "+tag, "")
	add("Kursus memasak", "Belajar resep.")
	add("Alfa "+tag+" tutup", "", func(i *entity.ExplorationCatalogItem) { i.RegistrationDeadline = day("2027-03-01") })
	add("Alfa "+tag+" draf", "", func(i *entity.ExplorationCatalogItem) { i.IsPublished = false })
	add("Kelas umum", "Pengantar Delta "+tag+".")
	add("Alfa "+tag+" nanti", "", func(i *entity.ExplorationCatalogItem) { i.RegistrationDeadline = day("2027-05-01") })
	add("Alfa "+tag+" segera", "", func(i *entity.ExplorationCatalogItem) { i.RegistrationDeadline = day("2027-03-12") })
	add("Magang Perakit "+tag, "Memakai Alfa "+tag+".")
	add("Lomba Penjinak Awan", "")
	tracked := add("Alfa "+tag+" dipantau", "")
	req := internship()
	req.CatalogItemID = tracked.ID.String()
	if _, err := s.Create(ctx, uid, req); err != nil {
		t.Fatal(err)
	}

	r, err := s.Recommendations(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, it := range r.Items {
		got = append(got, it.Title)
	}
	want := []string{"Magang Perakit " + tag, "Alfa " + tag + " segera", "Alfa " + tag + " nanti", "Lomba Penjinak Awan", "Kelas umum"}
	if !same(got, want) {
		t.Fatalf("items %v\nwant  %v", got, want)
	}
	if first := r.Items[0]; !same(first.Skills, []string{"Alfa " + tag}) || !same(first.Positions, []string{"Perakit " + tag + " Junior"}) {
		t.Errorf("reason %v %v", first.Skills, first.Positions)
	}
	if last := r.Items[4]; !same(last.Skills, []string{"Delta " + tag}) || len(last.Positions) != 0 {
		t.Errorf("reason %v %v", last.Skills, last.Positions)
	}
	if !r.HasPlan || !same(r.UnknownPositions, []string{"Penjinak Awan"}) || !same(r.MissingSkills, []string{"Alfa " + tag, "Delta " + tag}) {
		t.Errorf("basis %+v", r)
	}
}

func TestRecommendationsWithoutPlanOrCatalog(t *testing.T) {
	db, s, tag := recDB(t)
	uid := newUser(t, db)
	r, err := s.Recommendations(context.Background(), uid)
	if err != nil || r.HasPlan || r.Items == nil || r.Positions == nil || r.UnknownPositions == nil || r.MissingSkills == nil {
		t.Errorf("no plan: %+v %v", r, err)
	}
	addPlan(t, db, uid, `["Perakit `+tag+`"]`)
	r, err = s.Recommendations(context.Background(), uid)
	if err != nil || !r.HasPlan || len(r.Items) != 0 || len(r.MissingSkills) != 3 {
		t.Errorf("empty catalog: %+v %v", r, err)
	}
}
