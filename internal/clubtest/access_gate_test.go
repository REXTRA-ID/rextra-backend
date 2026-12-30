package clubtest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/entity"
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/access"
	actionRepo "rextra-backend/internal/modules/action_category/repository"
	actionSvc "rextra-backend/internal/modules/action_category/service"
	"rextra-backend/internal/modules/career_plan"
	careerprofile "rextra-backend/internal/modules/career_profile"
	"rextra-backend/internal/modules/cv"
	entRepo "rextra-backend/internal/modules/entitlement/repository"
	entSvc "rextra-backend/internal/modules/entitlement/service"
	"rextra-backend/internal/modules/exploration"
	featureRepo "rextra-backend/internal/modules/feature/repository"
	featureSvc "rextra-backend/internal/modules/feature/service"
	"rextra-backend/internal/modules/photo"
	"rextra-backend/internal/modules/portfolio_profile"
	myjwt "rextra-backend/internal/pkg/jwt"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// entitle creates the entitlement of a feature, mapped to the monthly
// duration of the plans.
func entitle(t *testing.T, db *gorm.DB, key string, r entity.RestrictionType, enforced bool, plans ...string) entity.Entitlement {
	t.Helper()
	tag := uuid.NewString()[:8]
	action := entity.ActionCategory{Name: "Uji", Slug: "a-" + tag}
	must(t, db.Create(&action).Error)
	f := entity.Feature{Name: "Uji " + tag, Slug: "f-" + tag, Prefix: "p" + tag}
	must(t, db.Create(&f).Error)
	e := entity.Entitlement{Key: key, Name: "Uji", Level: entity.EntitlementLevelFeature, FeatureID: f.ID, ActionCategoryID: action.ID,
		RestrictionType: r, Enforced: enforced}
	must(t, db.Create(&e).Error)
	t.Cleanup(func() {
		db.Exec("DELETE FROM user_entitlement_quotas WHERE entitlement_id = ?", e.ID)
		db.Exec("DELETE FROM duration_access_mappings WHERE entitlement_id = ?", e.ID)
		db.Exec("DELETE FROM entitlements WHERE id = ?", e.ID)
		db.Exec("DELETE FROM features WHERE id = ?", f.ID)
		db.Exec("DELETE FROM action_categories WHERE id = ?", action.ID)
	})
	for _, name := range plans {
		d := activeDurations(plan(t, db, name))[1]
		must(t, db.Create(&entity.DurationAccessMapping{PlanDurationID: d.ID, EntitlementID: e.ID, EntitlementKey: key, EntitlementName: "Uji", UsageLimit: 3}).Error)
	}
	return e
}

func check(t *testing.T, db *gorm.DB, u entity.User, key string) access.State {
	t.Helper()
	st, err := access.New(db).Check(context.Background(), u.ID, key)
	must(t, err)
	return st
}

func TestNothingIsLockedUntilAnAdminEnforcesIt(t *testing.T) {
	db := setup(t)
	nobody, standard := newUser(t, db), standardUser(t, db)
	entitle(t, db, access.CVReview, entity.RestrictionUnlimited, false, "Plus") // dipetakan, belum dinyalakan
	entitle(t, db, access.CVJobCheck, entity.RestrictionUnlimited, true)        // dinyalakan, belum dipetakan
	off := entitle(t, db, access.CVTailored, entity.RestrictionUnlimited, true, "Plus")
	must(t, db.Model(&off).Update("status", entity.EntitlementStatusInactive).Error)
	for _, u := range []entity.User{nobody, standard} {
		list, err := access.New(db).States(context.Background(), u.ID)
		must(t, err)
		if len(list) != len(access.Features) {
			t.Fatalf("%d states, want %d", len(list), len(access.Features))
		}
		for _, st := range list {
			if !st.Allowed || st.Plans == nil || st.Message != "" {
				t.Errorf("%+v, want open", st)
			}
		}
	}
}

func TestEnforcedFeatureNeedsAMappedPlan(t *testing.T) {
	db := setup(t)
	entitle(t, db, access.CVDraft, entity.RestrictionTokenGated, true, "Max", "Plus")
	member := func(name string, months int) entity.User {
		u := standardUser(t, db)
		pay(t, db, u, name, months, entity.ChangeTypeNewPurchase, 0)
		return u
	}
	plus, basic, yearly, ended := member("Plus", 1), member("Basic", 1), member("Plus", 12), member("Plus", 1)
	must(t, db.Model(&entity.Memberships{}).Where("user_id = ?", ended.ID).Update("expired_at", time.Now().Add(-time.Hour)).Error)

	if st := check(t, db, plus, access.CVDraft); !st.Allowed {
		t.Errorf("Plus refused: %+v", st)
	}
	for name, u := range map[string]entity.User{"no membership": newUser(t, db), "Standard": standardUser(t, db), "Basic": basic, "unmapped duration": yearly, "ended": ended} {
		st := check(t, db, u, access.CVDraft)
		if st.Allowed || !slices.Equal(st.Plans, []string{"Plus", "Max"}) || st.Message != "Draf CV tersedia di paket Plus dan Max." {
			t.Errorf("%s: %+v", name, st)
		}
	}
	if st := check(t, db, basic, access.CVReview); !st.Allowed {
		t.Errorf("another feature is affected: %+v", st)
	}

	entitle(t, db, access.ActivityReview, entity.RestrictionLocked, true, "Plus")
	if st := check(t, db, plus, access.ActivityReview); st.Allowed || len(st.Plans) != 0 || st.Message != "Penilaian AI untuk kegiatan belum dibuka untuk paketmu." {
		t.Errorf("locked: %+v", st)
	}
}

// Standard dan Starter bukan paket yang dijual, tetapi admin tetap bisa
// memetakannya. Yang belum atau tidak lagi berlangganan setara Standard.
func TestFreePlansCanBeMapped(t *testing.T) {
	db := setup(t)
	nobody, standard, starter, ended, basic := newUser(t, db), standardUser(t, db), standardUser(t, db), standardUser(t, db), standardUser(t, db)
	must(t, db.Create(&entity.Persona{UserID: starter.ID}).Error)
	t.Cleanup(func() { db.Exec("DELETE FROM personas WHERE user_id = ?", starter.ID) })
	must(t, newMembershipService(db).ClaimStarter(context.Background(), starter.ID.String()))
	pay(t, db, ended, "Plus", 1, entity.ChangeTypeNewPurchase, 0)
	must(t, db.Model(&entity.Memberships{}).Where("user_id = ?", ended.ID).Update("expired_at", time.Now().Add(-time.Hour)).Error)
	pay(t, db, basic, "Basic", 1, entity.ChangeTypeNewPurchase, 0)

	// Data awal tidak memberi Standard durasi; admin menambahkannya dulu.
	d := entity.PlanDuration{PlanID: plan(t, db, "Standard").ID, DurationMonths: 1, IsActive: true}
	must(t, db.Create(&d).Error)
	t.Cleanup(func() { db.Exec("DELETE FROM plan_durations WHERE id = ?", d.ID) })
	entitle(t, db, access.CVDraft, entity.RestrictionUnlimited, true, "Standard", "Plus")
	entitle(t, db, access.CVReview, entity.RestrictionUnlimited, true, "Starter", "Plus")
	for name, c := range map[string]struct {
		u               entity.User
		draft, reviewed bool
	}{"none": {nobody, true, false}, "Standard": {standard, true, false}, "ended": {ended, true, false}, "Starter": {starter, false, true}, "Basic": {basic, false, false}} {
		for key, want := range map[string]bool{access.CVDraft: c.draft, access.CVReview: c.reviewed} {
			st := check(t, db, c.u, key)
			if st.Allowed != want {
				t.Errorf("%s %s: allowed %v, want %v", name, key, st.Allowed, want)
			}
			// Halaman paket tidak menjual Standard atau Starter.
			if !want && !slices.Equal(st.Plans, []string{"Plus"}) {
				t.Errorf("%s %s: plans %v", name, key, st.Plans)
			}
		}
	}
}

// Kunci di kode harus bisa dibuat lewat layar admin yang ada.
func TestEveryKeyCanBeCreatedByAnAdmin(t *testing.T) {
	db := setup(t)
	ctx := context.Background()
	features, subs, actions, ents := featureRepo.NewFeatureRepository(db), featureRepo.NewSubFeatureRepository(db), actionRepo.NewActionCategoryRepository(db), entRepo.NewEntitlementRepository(db)
	fs, ss := featureSvc.NewFeatureService(features), featureSvc.NewSubFeatureService(features, subs)
	as, es := actionSvc.NewActionCategoryService(actions), entSvc.NewEntitlementService(ents, features, subs, actions)
	fid, sid, aid := map[string]string{}, map[string]string{}, map[string]string{}
	t.Cleanup(func() {
		for _, f := range access.Features {
			db.Exec("DELETE FROM entitlements WHERE key = ?", f.Key)
		}
		for _, id := range sid {
			db.Exec("DELETE FROM sub_features WHERE id = ?", id)
		}
		for _, id := range fid {
			db.Exec("DELETE FROM features WHERE id = ?", id)
		}
		for _, id := range aid {
			db.Exec("DELETE FROM action_categories WHERE id = ?", id)
		}
	})
	for _, f := range access.Features {
		part := strings.SplitN(f.Key, ".", 3)
		if fid[part[0]] == "" {
			r, err := fs.Create(ctx, dto_request.CreateFeatureRequest{Name: part[0], Slug: part[0], Prefix: part[0], Type: "bertingkat"})
			must(t, err)
			fid[part[0]] = r.Id
		}
		if k := part[0] + part[1]; sid[k] == "" {
			r, err := ss.Create(ctx, fid[part[0]], dto_request.CreateSubFeatureRequest{Name: part[1], Slug: part[1]})
			must(t, err)
			sid[k] = r.Id
		}
		if aid[part[2]] == "" {
			r, err := as.Create(ctx, dto_request.CreateActionCategoryRequest{Name: part[2], Slug: part[2]})
			must(t, err)
			aid[part[2]] = r.Id
		}
		sub := sid[part[0]+part[1]]
		r, err := es.Create(ctx, dto_request.CreateEntitlementRequest{FeatureID: fid[part[0]], SubFeatureID: &sub, ActionCategoryID: aid[part[2]],
			Name: f.Name, Level: "sub_fitur", RestrictionType: "unlimited"})
		if err != nil || r.Key != f.Key || r.Enforced {
			t.Errorf("%s: %+v %v", f.Key, r, err)
		}
	}
}

func TestGuardAnswers403BeforeTheHandler(t *testing.T) {
	db := setup(t)
	entitle(t, db, access.CareerPlanCreate, entity.RestrictionUnlimited, true, "Plus")
	u := standardUser(t, db)
	ran := 0
	app := gin.New()
	r := app.Group("/api/v1/career-plans", func(c *gin.Context) { c.Set("user_id", u.ID.String()) }, access.Guard(db))
	r.POST("", func(c *gin.Context) { ran++ })
	r.GET("", func(c *gin.Context) { ran++ })
	send := func(method string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/career-plans", nil))
		return w
	}
	if w := send(http.MethodPost); w.Code != 403 || ran != 0 || !strings.Contains(w.Body.String(), `"error_code":"plan_required"`) ||
		!strings.Contains(w.Body.String(), "Rencana Karier baru tersedia di paket Plus.") {
		t.Errorf("POST %d ran %d: %s", w.Code, ran, w.Body)
	}
	if w := send(http.MethodGet); w.Code != 200 || ran != 1 {
		t.Errorf("GET %d ran %d", w.Code, ran)
	}
}

// Memakai modul dan login sungguhan: rute yang salah tulis, atau grup yang
// lupa memasang Guard, akan lolos di sini.
func TestEveryGatedRouteIsGuarded(t *testing.T) {
	db := setup(t)
	t.Setenv("JWT_SECRET", "uji")
	gin.SetMode(gin.TestMode)
	app, m := gin.New(), middleware.New(db)
	careerprofile.InitModule(app, db, m)
	cv.InitModule(app, db, m, &photo.Storage{DB: db})
	career_plan.InitModule(app, db, m)
	exploration.InitModule(app, db, m)
	portfolio_profile.InitModule(app, db, m)
	access.InitModule(app, db, m)
	u := standardUser(t, db)
	must(t, db.Exec("UPDATE users SET birth_date = '2000-01-31' WHERE id = ?", u.ID).Error)
	tok, err := myjwt.GenerateToken(map[string]string{"user_id": u.ID.String(), "email": u.Email, "role": "USER"}, time.Hour)
	must(t, err)
	send := func(method, path, body string) (int, string) {
		w, req := httptest.NewRecorder(), httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		app.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	locked := func(code int, body string) bool { return code == 403 && strings.Contains(body, `"plan_required"`) }
	id := uuid.NewString()
	path := strings.NewReplacer(":check_id", id, ":id", id)
	for route := range access.Routes {
		method, p, _ := strings.Cut(route, " ")
		if code, body := send(method, path.Replace(p), "{}"); code == 401 || locked(code, body) {
			t.Errorf("open %s: %d %s", route, code, body)
		}
	}
	used := map[string]bool{access.PublicProfile: true}
	for _, key := range access.Routes {
		used[key] = true
	}
	for _, f := range access.Features {
		if !used[f.Key] {
			t.Errorf("%s has no route", f.Key)
		}
		entitle(t, db, f.Key, entity.RestrictionUnlimited, true, "Plus")
	}
	for route := range access.Routes {
		method, p, _ := strings.Cut(route, " ")
		if code, body := send(method, path.Replace(p), "{}"); !locked(code, body) {
			t.Errorf("enforced %s: %d %s", route, code, body)
		}
	}
	// Profil publik: hanya menyalakan yang butuh paket.
	if code, body := send("PUT", "/api/v1/portfolio/public", `{"enabled":true,"activity_ids":[]}`); !locked(code, body) {
		t.Errorf("publish: %d %s", code, body)
	}
	if code, body := send("PUT", "/api/v1/portfolio/public", `{"enabled":false,"activity_ids":[]}`); code != 200 {
		t.Errorf("stop sharing: %d %s", code, body)
	}
	must(t, db.Exec("UPDATE public_profiles SET enabled = true WHERE user_id = ?", u.ID).Error)
	if code, body := send("PUT", "/api/v1/portfolio/public", `{"enabled":true,"headline":"Baru","activity_ids":[]}`); locked(code, body) {
		t.Errorf("edit a shared page: %d %s", code, body)
	}
	if code, body := send("GET", "/api/v1/access", ""); code != 200 || strings.Count(body, `"allowed":false`) != len(access.Features) {
		t.Errorf("states: %d %s", code, body)
	}
}

func TestAdminTurnsEnforcementOn(t *testing.T) {
	db := setup(t)
	e := entitle(t, db, access.PublicProfile, entity.RestrictionUnlimited, false, "Plus")
	svc := entSvc.NewEntitlementService(entRepo.NewEntitlementRepository(db), featureRepo.NewFeatureRepository(db), featureRepo.NewSubFeatureRepository(db), actionRepo.NewActionCategoryRepository(db))
	on := true
	set := func(r string, enforced *bool) (bool, error) {
		res, err := svc.UpdateRestriction(context.Background(), e.ID.String(), dto_request.UpdateEntitlementRestrictionRequest{RestrictionType: r, Enforced: enforced})
		return res.Enforced, err
	}
	if got, err := set("unlimited", &on); err != nil || !got {
		t.Fatalf("turn on: %v %v", got, err)
	}
	if got, err := set("unlimited", nil); err != nil || !got {
		t.Errorf("left out: %v %v, want unchanged", got, err)
	}
	if st := check(t, db, standardUser(t, db), access.PublicProfile); st.Allowed {
		t.Error("still open after enforcement")
	}
	// Kuota pemakaian belum dihitung, jadi tidak boleh terlihat seolah berlaku.
	if _, err := set("frequency_limited", nil); err == nil {
		t.Error("frequency_limited may not be enforced: usage is not counted")
	}
}

// Paket dengan hak akses berkuota: pembelian kedua dulu menabrak indeks unik
// kuota dan membatalkan seluruh aktivasi yang sudah dibayar.
func TestRenewalWithAQuotaEntitlement(t *testing.T) {
	db := setup(t)
	e := entitle(t, db, "uji.kuota."+uuid.NewString()[:8], entity.RestrictionFrequencyLimited, false, "Plus")
	u := standardUser(t, db)
	pay(t, db, u, "Plus", 1, entity.ChangeTypeNewPurchase, 0)
	must(t, db.Exec("UPDATE user_entitlement_quotas SET quota_used = 3, quota_remaining = 0 WHERE entitlement_id = ?", e.ID).Error)
	pay(t, db, u, "Plus", 1, entity.ChangeTypeRenewal, 0)
	var q []entity.UserEntitlementQuota
	must(t, db.Where("entitlement_id = ?", e.ID).Find(&q).Error)
	if len(q) != 1 || q[0].QuotaRemaining != 3 || q[0].QuotaUsed != 0 || !q[0].IsActive() {
		t.Errorf("quota after renewal %+v", q)
	}
}
