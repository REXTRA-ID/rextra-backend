package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"

	"gorm.io/gorm"
)

func catalogDB(t *testing.T) (*gorm.DB, *explorationService) {
	t.Helper()
	db := testDB(t)
	if err := db.AutoMigrate(&entity.ExplorationCatalogItem{}, &entity.ExplorationActivity{}); err != nil {
		t.Fatal(err)
	}
	// Katalog dibagi bersama: kosongkan supaya hasil tiap tes pasti.
	t.Cleanup(func() { db.Exec("DELETE FROM exploration_catalog_items") })
	db.Exec("DELETE FROM exploration_activities WHERE catalog_item_id IS NOT NULL")
	db.Exec("DELETE FROM exploration_catalog_items")
	s := New(db).(*explorationService)
	s.now = func() time.Time { return time.Date(2027, 3, 10, 9, 0, 0, 0, time.UTC) }
	return db, s
}

func day(v string) *time.Time {
	t, _ := time.Parse(dateLayout, v)
	return &t
}

func label(v string) *string { return &v }

func addItem(t *testing.T, db *gorm.DB, it entity.ExplorationCatalogItem) entity.ExplorationCatalogItem {
	t.Helper()
	if it.Organizer == "" {
		it.Organizer = "Penyelenggara"
	}
	if err := db.Create(&it).Error; err != nil {
		t.Fatal(err)
	}
	return it
}

func titles(items []dto_response.ExplorationCatalogItem) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.Title)
	}
	return out
}

func same(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCatalogFiltersFollowTheRFSTable(t *testing.T) {
	f := New(nil).(*explorationService).catalogLabels()
	if len(f) != len(activityTypes) {
		t.Fatalf("labels for %d types, want all %d", len(f), len(activityTypes))
	}
	keys := func(typ string) []string {
		out := []string{}
		for _, l := range f[typ] {
			out = append(out, l.Key)
		}
		return out
	}
	for typ, want := range map[string][]string{
		"Kursus":                 {"mode", "cost", "city", "duration"},
		"Bootcamp":               {"mode", "cost", "city", "duration"},
		"Organisasi":             {"mode", "city", "compensation", "duration"},
		"Proyek":                 {"mode", "city", "compensation", "duration"},
		"Kompetisi":              {"mode", "cost", "city", "compensation", "duration"},
		"Magang/KP":              {"work_scheme", "city", "compensation", "duration"},
		"Program Fresh Graduate": {"work_scheme", "city", "compensation", "duration"},
	} {
		if got := keys(typ); !same(got, want) {
			t.Errorf("%s labels %v, want %v", typ, got, want)
		}
	}
	options := func(typ, key string) []string {
		for _, l := range f[typ] {
			if l.Key == key {
				out := []string{}
				for _, o := range l.Options {
					out = append(out, o.Value)
				}
				return out
			}
		}
		return nil
	}
	if got := options("Kompetisi", "compensation"); !same(got, []string{"prize"}) {
		t.Errorf("Kompetisi compensation %v, want only prize", got)
	}
	if got := options("Organisasi", "duration"); !same(got, []string{"1_3_months", "3_6_months", "6_months_plus"}) {
		t.Errorf("Organisasi duration %v", got)
	}
	if got := options("Magang/KP", "compensation"); !same(got, []string{"paid", "stipend", "unpaid"}) {
		t.Errorf("Magang compensation %v", got)
	}
}

func TestCatalogListsOnlyPublishedOpenItems(t *testing.T) {
	db, s := catalogDB(t)
	addItem(t, db, entity.ExplorationCatalogItem{Title: "Tanpa tenggat", Type: "Kursus", IsPublished: true})
	addItem(t, db, entity.ExplorationCatalogItem{Title: "Tenggat jauh", Type: "Kompetisi", IsPublished: true, RegistrationDeadline: day("2027-05-01")})
	addItem(t, db, entity.ExplorationCatalogItem{Title: "Tenggat dekat", Type: "Magang/KP", IsPublished: true, RegistrationDeadline: day("2027-03-12")})
	addItem(t, db, entity.ExplorationCatalogItem{Title: "Tenggat hari ini", Type: "Magang/KP", IsPublished: true, RegistrationDeadline: day("2027-03-10")})
	addItem(t, db, entity.ExplorationCatalogItem{Title: "Sudah tutup", Type: "Magang/KP", IsPublished: true, RegistrationDeadline: day("2027-03-09")})
	addItem(t, db, entity.ExplorationCatalogItem{Title: "Draf", Type: "Kursus", IsPublished: false})

	page, err := s.Catalog(context.Background(), newUser(t, db), dto_request.ExplorationCatalogQuery{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Tenggat hari ini", "Tenggat dekat", "Tenggat jauh", "Tanpa tenggat"}
	if got := titles(page.Items); !same(got, want) {
		t.Fatalf("list %v, want %v", got, want)
	}
	if page.HasMore {
		t.Error("has_more with everything on one page")
	}
}

func TestCatalogFilterAndSearch(t *testing.T) {
	db, s := catalogDB(t)
	addItem(t, db, entity.ExplorationCatalogItem{Title: "Kursus SQL", Type: "Kursus", Organizer: "Dicoding", IsPublished: true,
		Mode: label("online"), Cost: label("free"), Duration: label("1_4_weeks")})
	addItem(t, db, entity.ExplorationCatalogItem{Title: "Bootcamp UI", Type: "Bootcamp", IsPublished: true,
		Mode: label("offline"), City: "Bandung", Cost: label("paid")})
	addItem(t, db, entity.ExplorationCatalogItem{Title: "Magang Data", Type: "Magang/KP", IsPublished: true,
		WorkScheme: label("on_site"), City: "Jakarta Selatan", Compensation: label("stipend")})
	uid := newUser(t, db)
	for name, c := range map[string]struct {
		q    dto_request.ExplorationCatalogQuery
		want []string
	}{
		"group":         {dto_request.ExplorationCatalogQuery{Group: "Rekrutmen Kerja"}, []string{"Magang Data"}},
		"type":          {dto_request.ExplorationCatalogQuery{Type: "Bootcamp"}, []string{"Bootcamp UI"}},
		"mode":          {dto_request.ExplorationCatalogQuery{Mode: "online"}, []string{"Kursus SQL"}},
		"cost":          {dto_request.ExplorationCatalogQuery{Cost: "paid"}, []string{"Bootcamp UI"}},
		"work scheme":   {dto_request.ExplorationCatalogQuery{WorkScheme: "on_site"}, []string{"Magang Data"}},
		"compensation":  {dto_request.ExplorationCatalogQuery{Compensation: "stipend"}, []string{"Magang Data"}},
		"duration":      {dto_request.ExplorationCatalogQuery{Duration: "1_4_weeks"}, []string{"Kursus SQL"}},
		"city":          {dto_request.ExplorationCatalogQuery{City: "bandung"}, []string{"Bootcamp UI"}},
		"search title":  {dto_request.ExplorationCatalogQuery{Search: "sql"}, []string{"Kursus SQL"}},
		"search org":    {dto_request.ExplorationCatalogQuery{Search: "dicod"}, []string{"Kursus SQL"}},
		"search % only": {dto_request.ExplorationCatalogQuery{Search: "%"}, []string{}},
	} {
		page, err := s.Catalog(context.Background(), uid, c.q)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := titles(page.Items); !same(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if _, err := s.Catalog(context.Background(), uid, dto_request.ExplorationCatalogQuery{Mode: "teleport"}); code(err) != http.StatusBadRequest {
		t.Errorf("unknown mode: %v, want 400", err)
	}
}

func TestCatalogPages(t *testing.T) {
	db, s := catalogDB(t)
	for _, d := range []string{"2027-04-01", "2027-04-02", "2027-04-03"} {
		addItem(t, db, entity.ExplorationCatalogItem{Title: d, Type: "Kursus", IsPublished: true, RegistrationDeadline: day(d)})
	}
	uid := newUser(t, db)
	p1, _ := s.Catalog(context.Background(), uid, dto_request.ExplorationCatalogQuery{Limit: 2})
	p2, _ := s.Catalog(context.Background(), uid, dto_request.ExplorationCatalogQuery{Limit: 2, Page: 2})
	if !same(titles(p1.Items), []string{"2027-04-01", "2027-04-02"}) || !p1.HasMore {
		t.Errorf("page 1 %v more=%v", titles(p1.Items), p1.HasMore)
	}
	if !same(titles(p2.Items), []string{"2027-04-03"}) || p2.HasMore {
		t.Errorf("page 2 %v more=%v", titles(p2.Items), p2.HasMore)
	}
}

func TestCatalogCitiesComeFromPublishedItems(t *testing.T) {
	db, s := catalogDB(t)
	addItem(t, db, entity.ExplorationCatalogItem{Title: "a", Type: "Kursus", IsPublished: true, City: "Surabaya"})
	addItem(t, db, entity.ExplorationCatalogItem{Title: "b", Type: "Kursus", IsPublished: true, City: "Bandung"})
	addItem(t, db, entity.ExplorationCatalogItem{Title: "c", Type: "Kursus", IsPublished: true, City: "Bandung"})
	addItem(t, db, entity.ExplorationCatalogItem{Title: "d", Type: "Kursus", IsPublished: false, City: "Medan"})
	addItem(t, db, entity.ExplorationCatalogItem{Title: "e", Type: "Kursus", IsPublished: true})
	f, err := s.CatalogFilters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !same(f.Cities, []string{"Bandung", "Surabaya"}) {
		t.Errorf("cities %v", f.Cities)
	}
	if len(f.Types) != len(activityTypes) || f.Types[0].Name != "Kursus" || f.Types[0].Group != "Persiapan Karier" {
		t.Errorf("types %+v", f.Types)
	}
}

func TestCatalogItemDetailAndTracking(t *testing.T) {
	db, s := catalogDB(t)
	ctx := context.Background()
	open := addItem(t, db, entity.ExplorationCatalogItem{Title: "Magang Data", Type: "Magang/KP", Organizer: "PT Contoh",
		Description: "Membantu tim data.", Link: "https://example.com/magang", IsPublished: true,
		WorkScheme: label("hybrid"), City: "Jakarta Selatan", Compensation: label("paid"), Duration: label("3_6_months"),
		RegistrationDeadline: day("2027-03-20"), StartDate: day("2027-04-01"), EndDate: day("2027-09-30")})
	closed := addItem(t, db, entity.ExplorationCatalogItem{Title: "Tutup", Type: "Kursus", IsPublished: true, RegistrationDeadline: day("2027-03-01")})
	draft := addItem(t, db, entity.ExplorationCatalogItem{Title: "Draf", Type: "Kursus"})
	uid := newUser(t, db)

	it, err := s.CatalogItem(ctx, uid, open.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if it.Group != "Rekrutmen Kerja" || !it.HasSelection || it.IsClosed || it.TrackedActivityID != nil {
		t.Errorf("detail %+v", it)
	}
	if it.WorkScheme == nil || it.WorkScheme.Label != "Hybrid" || it.Compensation.Label != "Berbayar" || it.Duration.Label != "3–6 Bulan" {
		t.Errorf("labels %+v %+v %+v", it.WorkScheme, it.Compensation, it.Duration)
	}
	if it.Mode != nil || it.Cost != nil {
		t.Errorf("empty labels must be null: %+v %+v", it.Mode, it.Cost)
	}
	if *it.RegistrationDeadline != "2027-03-20" || *it.StartDate != "2027-04-01" {
		t.Errorf("dates %v %v", *it.RegistrationDeadline, *it.StartDate)
	}
	if c, err := s.CatalogItem(ctx, uid, closed.ID.String()); err != nil || !c.IsClosed {
		t.Errorf("closed item: %+v %v", c, err)
	}
	if _, err := s.CatalogItem(ctx, uid, draft.ID.String()); code(err) != http.StatusNotFound {
		t.Errorf("draft: %v, want 404", err)
	}
	if _, err := s.CatalogItem(ctx, uid, "bukan-uuid"); code(err) != http.StatusNotFound {
		t.Errorf("bad id: %v, want 404", err)
	}

	req := internship()
	req.CatalogItemID = open.ID.String()
	a, err := s.Create(ctx, uid, req)
	if err != nil {
		t.Fatal(err)
	}
	if a.CatalogItemID == nil || *a.CatalogItemID != open.ID.String() {
		t.Errorf("activity catalog id %v", a.CatalogItemID)
	}
	// Tahap usulan: tenggat katalog jadi tanggal tahap Pendaftaran.
	if len(a.Stages) != 5 || a.Stages[0].Name != "Pendaftaran" || a.Stages[0].Date == nil || *a.Stages[0].Date != "2027-03-20" {
		t.Errorf("stages %+v", a.Stages)
	}
	for _, st := range a.Stages[1:] {
		if st.Date != nil {
			t.Errorf("stage %s dated %v", st.Name, *st.Date)
		}
	}
	it, _ = s.CatalogItem(ctx, uid, open.ID.String())
	if it.TrackedActivityID == nil || *it.TrackedActivityID != a.ID {
		t.Errorf("tracked %v, want %s", it.TrackedActivityID, a.ID)
	}
	// Pengguna lain belum memantaunya.
	if other, _ := s.CatalogItem(ctx, newUser(t, db), open.ID.String()); other.TrackedActivityID != nil {
		t.Error("tracked by another user leaks")
	}
	if _, err := s.Create(ctx, uid, req); code(err) != http.StatusConflict {
		t.Errorf("second tracking: %v, want 409", err)
	}
	// Ubah kegiatan tidak melepas tautannya ke katalog.
	upd := internship()
	upd.Name = "Magang Data (diubah)"
	if u, err := s.Update(ctx, uid, a.ID, upd); err != nil || u.CatalogItemID == nil {
		t.Errorf("update keeps link: %+v %v", u.CatalogItemID, err)
	}
	if err := s.Delete(ctx, uid, a.ID); err != nil {
		t.Fatal(err)
	}
	if it, _ = s.CatalogItem(ctx, uid, open.ID.String()); it.TrackedActivityID != nil {
		t.Error("deleted activity still tracked")
	}
	for _, id := range []string{draft.ID.String(), "bukan-uuid"} {
		bad := internship()
		bad.CatalogItemID = id
		if _, err := s.Create(ctx, uid, bad); code(err) != http.StatusNotFound {
			t.Errorf("track %s: %v, want 404", id, err)
		}
	}
}
