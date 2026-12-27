package entity

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestActivateRenewalExtendsFromCurrentExpiry(t *testing.T) {
	plus := MembershipPlans{ID: uuid.New(), PlanName: PlanNamePlus}
	month := PlanDuration{ID: uuid.New(), DurationMonths: 1}
	year := PlanDuration{ID: uuid.New(), DurationMonths: 12}

	m := NewMembership(uuid.New(), PlanNameStandard)
	m.Activate(&plus, &month)
	first := *m.ExpiredAt

	m.Activate(&plus, &year)
	if want := first.AddDate(0, 12, 0); !m.ExpiredAt.Equal(want) {
		t.Fatalf("renewal expires %v, want %v (remaining time kept)", m.ExpiredAt, want)
	}
	if m.PaidCycleCount != 2 || *m.DurationMonths != 12 {
		t.Fatalf("cycles=%d months=%d", m.PaidCycleCount, *m.DurationMonths)
	}
}

func TestActivateOtherPlanStartsFromNow(t *testing.T) {
	basic := MembershipPlans{ID: uuid.New(), PlanName: PlanNameBasic}
	max := MembershipPlans{ID: uuid.New(), PlanName: PlanNameMax}
	month := PlanDuration{ID: uuid.New(), DurationMonths: 1}

	m := NewMembership(uuid.New(), PlanNameStandard)
	m.Activate(&basic, &month)
	m.Activate(&max, &month)
	if want := time.Now().UTC().AddDate(0, 1, 0); m.ExpiredAt.Sub(want).Abs() > time.Minute {
		t.Fatalf("upgrade expires %v, want about %v", m.ExpiredAt, want)
	}
}
