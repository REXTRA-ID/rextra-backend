package clubtest

import (
	"context"
	"reflect"
	"testing"

	"rextra-backend/internal/entity"
	membershipRepo "rextra-backend/internal/modules/membership/repository"
	membershipSvc "rextra-backend/internal/modules/membership/service"
	entitlementRepo "rextra-backend/internal/modules/user_entitlement/repository"
)

// Benefits per plan, verbatim from the slide "B2C Revenue Strategy -
// REXTRA CLUB".
var slideBenefits = map[string][]string{
	"Basic": {
		"Akses semua fitur utama aplikasi (Persona REXTRA, Kenali Diri, Eksplorasi Karier, CV Generator)",
		"Dapat 3 token AI per bulan untuk menggunakan fitur berbasis AI",
		"Cocok untuk pengguna baru yang ingin mulai mengenali arah karier",
	},
	"Plus": {
		"Akses penuh ke semua fitur aplikasi",
		"Dapat 5 token AI per bulan untuk menggunakan fitur berbasis AI",
		"Prioritas dalam penggunaan fitur AI dan akses modul karier digital",
		"Ideal bagi pengguna yang ingin bimbingan lebih intensif",
	},
	"Max": {
		"Akses premium dan tak terbatas ke seluruh fitur aplikasi",
		"Dapat 10 token AI per bulan untuk menggunakan fitur berbasis AI",
		"Termasuk fitur lanjutan: laporan perkembangan karier adaptif dan sesi mentoring eksklusif",
		"Direkomendasikan bagi pengguna aktif yang ingin hasil maksimal dari fitur AI",
	},
}

func TestPlansCarryTheSlideBenefits(t *testing.T) {
	db := setup(t)
	for name, want := range slideBenefits {
		p := plan(t, db, name)
		got, err := p.GetBenefits()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s benefits = %q (%v), want %q", name, got, err, want)
		}
	}

	u := newUser(t, db)
	svc := membershipSvc.NewMembershipPlanService(
		membershipRepo.NewMembershipPlanRepository(db),
		membershipRepo.NewUserMembershipRepository(db),
		entitlementRepo.NewUserEntitlementRepository(db),
	)
	res, err := svc.GetCatalog(context.Background(), u.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range res.Plans {
		if !reflect.DeepEqual(p.PlanBenefits, slideBenefits[p.PlanName]) {
			t.Errorf("catalog %s plan_benefits = %q", p.PlanName, p.PlanBenefits)
		}
	}

	paid := standardUser(t, db)
	pay(t, db, paid, "Plus", 1, entity.ChangeTypeNewPurchase, 0)
	dash, err := newMembershipService(db).GetDashboard(context.Background(), paid.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(dash.Membership.PlanBenefits, slideBenefits["Plus"]) {
		t.Errorf("dashboard plan_benefits = %q", dash.Membership.PlanBenefits)
	}
}
