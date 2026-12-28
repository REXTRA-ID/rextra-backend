package seeds

import (
	"rextra-backend/internal/entity"
	mylog "rextra-backend/internal/pkg/logger"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func strPtr(s string) *string {
	return &s
}

func SeedTokenBundles(db *gorm.DB) error {
	mylog.Infof("[PROCESS] Seeding token bundles...")

	// Six bundles at the RFS tier price (RFS Rextra Club G.2): the price a
	// custom purchase of the same amount costs. Admins can lower it later.
	bundles := []entity.TokenBundlePackage{
		{Name: "Starter Pack", TokenAmount: 10, PriceRp: 9500, DisplayOrder: 1},
		{Name: "Basic Pack", TokenAmount: 25, PriceRp: 22500, DisplayOrder: 2},
		{Name: "Standard Pack", TokenAmount: 50, PriceRp: 45000, Label: strPtr("Popular"), DisplayOrder: 3},
		{Name: "Medium Pack", TokenAmount: 100, PriceRp: 90000, DisplayOrder: 4},
		{Name: "Large Pack", TokenAmount: 250, PriceRp: 200000, Label: strPtr("Best Value"), DisplayOrder: 5},
		{Name: "Super Pack", TokenAmount: 500, PriceRp: 400000, DisplayOrder: 6},
	}

	names := make([]string, 0, len(bundles))
	for _, b := range bundles {
		b.IsActive = true
		names = append(names, b.Name)
		if err := db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "name"}},
			DoUpdates: clause.AssignmentColumns([]string{"token_amount", "price_rp", "label", "display_order", "is_active"}),
		}).Create(&b).Error; err != nil {
			return err
		}
	}
	// Bundles an older seed created (Ultra Pack) are switched off, not deleted:
	// past purchases still point at them.
	return db.Model(&entity.TokenBundlePackage{}).Where("name NOT IN ?", names).UpdateColumn("is_active", false).Error
}


func SeedPromos(db *gorm.DB) error {
	mylog.Infof("[PROCESS] Seeding promo codes...")

	now := time.Now().UTC()
	future := now.AddDate(1, 0, 0)
	max50k := int64(50000)
	max1M := int64(1000000)

	promos := []entity.Discounts{
		{
			Code: "REXTRACLUB", Name: "Promo Rextra Club 50%", DiscountType: entity.DiscountTypePercentage,
			Value: 50, Status: entity.DiscountStatusActive, MaxDiscountAmount: &max50k, StartsAt: &now, EndsAt: &future,
			AppliesTo: entity.DiscountAppliesToMembership, IsPublic: true,
		},
		{
			Code: "PROMO50", Name: "Diskon 50 Persen Global", DiscountType: entity.DiscountTypePercentage,
			Value: 50, Status: entity.DiscountStatusActive, StartsAt: &now, EndsAt: &future,
			AppliesTo: entity.DiscountAppliesToGlobal, IsPublic: true,
		},
		{
			Code: "HEMAT10", Name: "Hemat 10 Ribu", DiscountType: entity.DiscountTypeFixed,
			Value: 10000, Status: entity.DiscountStatusActive, StartsAt: &now, EndsAt: &future,
			AppliesTo: entity.DiscountAppliesToGlobal, IsPublic: true,
		},
		{
			Code: "SPECIAL99", Name: "Admin Test 99%", DiscountType: entity.DiscountTypePercentage,
			Value: 99, Status: entity.DiscountStatusActive, MaxDiscountAmount: &max1M, StartsAt: &now, EndsAt: &future,
			AppliesTo: entity.DiscountAppliesToMembership, IsPublic: false,
		},
	}

	for _, p := range promos {
		db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "code"}},
			DoUpdates: clause.AssignmentColumns([]string{"value", "status", "discount_type", "max_discount_amount", "applies_to", "is_public"}),
		}).Create(&p)
	}

	return nil
}
