package service

import (
	"testing"
	"time"

	"rextra-backend/internal/entity"
)

func TestNewPurchaseIsAllowedFromFreePlans(t *testing.T) {
	for _, plan := range []entity.PlanName{entity.PlanNameStandard, entity.PlanNameStarter} {
		m := entity.Memberships{PlanName: plan, IsActive: true}
		if plan == entity.PlanNameStarter {
			end := time.Now().Add(24 * time.Hour)
			m.ExpiredAt = &end
		}
		if err := validateChangeType(entity.ChangeTypeNewPurchase, m); err != nil {
			t.Errorf("%s: new purchase refused: %v", plan, err)
		}
		if err := validateChangeType(entity.ChangeTypeRenewal, m); err == nil {
			t.Errorf("%s: renewal of a free plan accepted", plan)
		}
	}
}

func TestNewPurchaseIsRefusedWhilePaidPlanActive(t *testing.T) {
	end := time.Now().Add(24 * time.Hour)
	m := entity.Memberships{PlanName: entity.PlanNameBasic, IsActive: true, ExpiredAt: &end}
	if err := validateChangeType(entity.ChangeTypeNewPurchase, m); err == nil {
		t.Fatal("new purchase accepted while Basic is active")
	}
	if err := validateChangeType(entity.ChangeTypeUpgrade, m); err != nil {
		t.Fatalf("upgrade refused: %v", err)
	}
}
