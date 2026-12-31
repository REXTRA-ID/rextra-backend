package service

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	"rextra-backend/db/migrations"
	"rextra-backend/internal/entity"
	"rextra-backend/internal/modules/account"
	membershipRepo "rextra-backend/internal/modules/membership/repository"
	personaRepo "rextra-backend/internal/modules/persona/repository"
	tokenRepo "rextra-backend/internal/modules/token/repository"
	userRepo "rextra-backend/internal/modules/user/repository"
	entitlementRepo "rextra-backend/internal/modules/user_entitlement/repository"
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
	if err := db.AutoMigrate(&entity.User{}, &entity.Persona{}, &entity.MembershipPlans{}, &entity.PlanDuration{}, &entity.Memberships{}, &entity.TokenWallet{}, &entity.PaymentTransactions{}); err != nil {
		t.Fatal(err)
	}
	if err := migrations.AddAccountDeletions(db); err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct {
		name entity.PlanName
		cat  entity.PlanCategory
	}{{entity.PlanNameStandard, entity.PlanCategoryUnpaid}, {entity.PlanNameStarter, entity.PlanCategoryUnpaid}, {entity.PlanNameBasic, entity.PlanCategoryPaid}} {
		plan := entity.MembershipPlans{PlanName: p.name, Category: p.cat, Status: entity.PlanStatusActive, StarterDurationMonths: 1}
		if err := db.Where("plan_name = ?", p.name).FirstOrCreate(&plan).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func newService(db *gorm.DB) UserMembershipService {
	return NewUserMembershipService(
		membershipRepo.NewUserMembershipRepository(db),
		membershipRepo.NewMembershipPlanRepository(db),
		userRepo.NewUserRepository(db),
		entitlementRepo.NewUserEntitlementRepository(db),
		tokenRepo.NewTokenWalletRepository(db),
		personaRepo.NewPersona(db),
		db,
	)
}

func newUser(t *testing.T, db *gorm.DB) string {
	t.Helper()
	u := entity.User{ID: uuid.New(), Fullname: "Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "0812", Role: entity.RoleUser}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u.ID.String()
}

func withPersona(t *testing.T, db *gorm.DB, user string) {
	t.Helper()
	if err := db.Create(&entity.Persona{UserID: uuid.MustParse(user)}).Error; err != nil {
		t.Fatal(err)
	}
}

func status(err error) int {
	var e myerror.Error
	if errors.As(err, &e) {
		return e.StatusCode
	}
	return 0
}

func TestNewUserStartsOnStandard(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	user := newUser(t, db)

	m, err := svc.GetMyMembership(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if m.PlanName != "Standard" || !m.IsActive || m.HasClaimedStarter || m.ExpiredAt != nil {
		t.Fatalf("new user membership: %+v", m)
	}

	d, err := svc.GetDashboard(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if d.Membership.PlanName != "Standard" || d.UIState.IsExpired || d.UIState.IsNearExpiry || d.UIState.HasClaimedStarter {
		t.Fatalf("new user dashboard: %+v", d)
	}
}

func TestClaimStarterNeedsPersona(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	user := newUser(t, db)

	err := svc.ClaimStarter(context.Background(), user)
	if status(err) != http.StatusBadRequest {
		t.Fatalf("claim without persona: %v", err)
	}
	m, _ := svc.GetMyMembership(context.Background(), user)
	if m.PlanName != "Standard" {
		t.Fatalf("plan changed without persona: %s", m.PlanName)
	}
}

// Someone who deleted their account gets 7 days for a month, then 30 again
// (user's decision, 2026-12-31).
func TestReturningUserGetsAShorterTrial(t *testing.T) {
	db := testDB(t)
	svc, ctx := newService(db), context.Background()
	email := uuid.NewString() + "@example.com"
	join := func() string {
		t.Helper()
		u := entity.User{ID: uuid.New(), Fullname: "Uji", Email: email, Password: "x", PhoneNumber: "0812", Role: entity.RoleUser}
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
		withPersona(t, db, u.ID.String())
		return u.ID.String()
	}
	trial := func(user string, want int) {
		t.Helper()
		offer, err := svc.GetMyMembership(ctx, user)
		if err != nil || offer.StarterTrialDays != want {
			t.Fatalf("offered %d days (%v), want %d", offer.StarterTrialDays, err, want)
		}
		if err := svc.ClaimStarter(ctx, user); err != nil {
			t.Fatal(err)
		}
		m, _ := svc.GetMyMembership(ctx, user)
		until, _ := time.Parse(time.RFC3339, *m.ExpiredAt)
		if d := time.Until(until).Hours() / 24; d > float64(want) || d < float64(want)-.1 {
			t.Fatalf("trial lasts %.1f days, want %d", d, want)
		}
	}
	leave := func(user string) {
		t.Helper()
		for _, table := range []string{"memberships WHERE user_id", "personas WHERE user_id", "users WHERE id"} {
			if err := db.Exec("DELETE FROM "+table+" = ?", user).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := account.MarkDeleted(db, email); err != nil {
			t.Fatal(err)
		}
	}

	first := join()
	trial(first, 30)
	leave(first)
	second := join()
	trial(second, 7)
	leave(second)
	if err := db.Exec("UPDATE deleted_emails SET deleted_at = deleted_at - interval '1 month'").Error; err != nil {
		t.Fatal(err)
	}
	third := join()
	trial(third, 30)
	leave(third)
}

func TestClaimStarterOnceFor30Days(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	ctx := context.Background()
	user := newUser(t, db)
	withPersona(t, db, user)

	before := time.Now().UTC()
	if err := svc.ClaimStarter(ctx, user); err != nil {
		t.Fatal(err)
	}
	m, err := svc.GetMyMembership(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if m.PlanName != "Starter" || !m.IsActive || !m.HasClaimedStarter || m.ExpiredAt == nil {
		t.Fatalf("after claim: %+v", m)
	}
	exp, _ := time.Parse(time.RFC3339, *m.ExpiredAt)
	if want := before.Add(30 * 24 * time.Hour); exp.Before(want.Add(-time.Minute)) || exp.After(want.Add(time.Minute)) {
		t.Fatalf("starter expires %v, want about %v", exp, want)
	}
	if m.CurrentTokenBalance != 0 {
		t.Fatalf("starter must not grant tokens: %d", m.CurrentTokenBalance)
	}

	if err := svc.ClaimStarter(ctx, user); status(err) != http.StatusBadRequest {
		t.Fatalf("second claim: %v", err)
	}
}

func TestExpiredStarterFallsBackToStandard(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	ctx := context.Background()
	user := newUser(t, db)
	withPersona(t, db, user)
	if err := svc.ClaimStarter(ctx, user); err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().Add(-time.Hour)
	if err := db.Model(&entity.Memberships{}).Where("user_id = ?", user).Update("expired_at", past).Error; err != nil {
		t.Fatal(err)
	}

	m, err := svc.GetMyMembership(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if m.PlanName != "Standard" || !m.IsActive || !m.HasClaimedStarter || m.ExpiredAt != nil {
		t.Fatalf("expired starter: %+v", m)
	}
	if err := svc.ClaimStarter(ctx, user); status(err) != http.StatusBadRequest {
		t.Fatalf("claim after trial ended: %v", err)
	}
}

func TestClaimStarterRefusedAfterClubPurchase(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	ctx := context.Background()
	user := newUser(t, db)
	withPersona(t, db, user)
	m := entity.NewMembership(uuid.MustParse(user), entity.PlanNameStandard)
	m.PaidCycleCount = 1
	if err := db.Create(&m).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.ClaimStarter(ctx, user); status(err) != http.StatusBadRequest {
		t.Fatalf("claim after club purchase: %v", err)
	}
}

// A paid plan falls back to Standard once the 7-day grace after its end is
// over (during the grace week it can still be renewed).
func TestExpiredPaidPlanFallsBackToStandard(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	user := newUser(t, db)
	if _, err := svc.GetMyMembership(context.Background(), user); err != nil {
		t.Fatal(err)
	}
	var basic entity.MembershipPlans
	db.Where("plan_name = ?", entity.PlanNameBasic).First(&basic)
	past := time.Now().Add(-entity.GracePeriod - time.Hour)
	months := 1
	if err := db.Model(&entity.Memberships{}).Where("user_id = ?", user).Updates(map[string]any{
		"plan_name": entity.PlanNameBasic, "plan_id": basic.ID, "expired_at": past, "duration_months": months, "paid_cycle_count": 1,
	}).Error; err != nil {
		t.Fatal(err)
	}

	got, err := svc.GetMyMembership(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if got.PlanName != string(entity.PlanNameStandard) || got.ExpiredAt != nil {
		t.Fatalf("after expiry plan=%s expired_at=%v, want Standard without expiry", got.PlanName, got.ExpiredAt)
	}
	if got.PaidCycleCount != 1 {
		t.Fatalf("paid cycle count lost: %d", got.PaidCycleCount)
	}
}
