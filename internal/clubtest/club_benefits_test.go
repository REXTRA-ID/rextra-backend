package clubtest

import (
	"context"
	"testing"
	"time"

	"rextra-backend/internal/entity"
	membershipRepo "rextra-backend/internal/modules/membership/repository"
	personaRepo "rextra-backend/internal/modules/persona/repository"
	subSvc "rextra-backend/internal/modules/subscription/service"
	tokenRepo "rextra-backend/internal/modules/token/repository"
	userRepo "rextra-backend/internal/modules/user/repository"
	entitlementRepo "rextra-backend/internal/modules/user_entitlement/repository"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// The dashboard groups a plan's entitlements under their feature, so the
// feature name has to be loaded with each entitlement.
func TestDashboardGroupsBenefitsByFeature(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	plus := plan(t, db, "Plus")
	monthly := activeDurations(plus)[1]

	tag := uuid.NewString()[:8]
	action := entity.ActionCategory{Name: "Gunakan", Slug: "use-" + tag}
	must(t, db.Create(&action).Error)
	var mappings []entity.DurationAccessMapping
	for i, name := range []string{"Kenali Diri " + tag, "CV Generator " + tag} {
		f := entity.Feature{Name: name, Slug: "f" + string(rune('a'+i)) + tag, Prefix: "p" + string(rune('a'+i)) + tag, Description: "uji"}
		must(t, db.Create(&f).Error)
		e := entity.Entitlement{Key: f.Slug + ".use", Name: "Pakai " + name, Level: entity.EntitlementLevelFeature,
			FeatureID: f.ID, ActionCategoryID: action.ID, RestrictionType: entity.RestrictionUnlimited}
		must(t, db.Create(&e).Error)
		m := entity.DurationAccessMapping{PlanDurationID: monthly.ID, EntitlementID: e.ID, EntitlementKey: e.Key, EntitlementName: e.Name}
		must(t, db.Create(&m).Error)
		mappings = append(mappings, m)
	}
	t.Cleanup(func() {
		for _, m := range mappings {
			db.Delete(&entity.DurationAccessMapping{}, "id = ?", m.ID)
			db.Delete(&entity.Entitlement{}, "id = ?", m.EntitlementID)
		}
		db.Delete(&entity.Feature{}, "slug LIKE ?", "%"+tag)
		db.Delete(&action)
	})

	exp := time.Now().AddDate(0, 1, 0)
	months := 1
	must(t, db.Create(&entity.Memberships{UserID: u.ID, PlanName: entity.PlanNamePlus, PlanID: &plus.ID, DurationID: &monthly.ID,
		IsActive: true, ExpiredAt: &exp, DurationMonths: &months, PaidCycleCount: 1}).Error)

	svc := newMembershipService(db)
	res, err := svc.GetDashboard(context.Background(), u.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, b := range res.Benefits {
		names = append(names, b.FeatureName)
	}
	if len(names) != 2 || names[0] != "Kenali Diri "+tag || names[1] != "CV Generator "+tag {
		t.Fatalf("benefit groups = %q, want one per feature with its name", names)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newMembershipService(db *gorm.DB) subSvc.UserMembershipService {
	return subSvc.NewUserMembershipService(
		membershipRepo.NewUserMembershipRepository(db),
		membershipRepo.NewMembershipPlanRepository(db),
		userRepo.NewUserRepository(db),
		entitlementRepo.NewUserEntitlementRepository(db),
		tokenRepo.NewTokenWalletRepository(db),
		personaRepo.NewPersona(db),
		db,
	)
}
