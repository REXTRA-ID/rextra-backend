package seeds

import (
	"math"

	"rextra-backend/internal/entity"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// yearlyPrice is the fixed 12-month price of each Rextra Club plan (B2C
// Revenue Strategy). It is set directly, not derived from a percentage.
var yearlyPrice = map[entity.PlanName]int64{
	entity.PlanNameBasic: 180000,
	entity.PlanNamePlus:  300000,
	entity.PlanNameMax:   480000,
}

// pointRate is the purchase reward rate: 1 poin per Rp1.000 of the price
// paid (RFS Rextra Club F.2, default mode).
const pointRate = 1000

// SeedPlanDurations gives each paid plan a monthly and a yearly option, and
// Starter its free one-month trial duration. Every other duration of a plan
// (old 3 and 6 month rows, Standard's rows) is switched off, not deleted,
// because past transactions point at them.
func SeedPlanDurations(db *gorm.DB) error {
	var plans []entity.MembershipPlans
	if err := db.Find(&plans).Error; err != nil {
		return err
	}

	for _, plan := range plans {
		offers := map[int]int64{}
		switch {
		case yearlyPrice[plan.PlanName] > 0:
			offers[1] = plan.BasePrice1M
			offers[12] = yearlyPrice[plan.PlanName]
		case plan.PlanName == entity.PlanNameStarter:
			offers[1] = 0
		}

		months := []int{}
		for m, final := range offers {
			months = append(months, m)
			normal := plan.BasePrice1M * int64(m)
			discount := 0.0
			if normal > 0 && final < normal {
				discount = math.Round((1-float64(final)/float64(normal))*10000) / 100
			}
			dur := entity.PlanDuration{
				PlanID:         plan.ID,
				DurationMonths: m,
				Price:          normal,
				DiscountPct:    discount,
				FinalPrice:     final,
				DurationPrice:  final,
				TokenAmount:    plan.BaseToken1M * m,
				PointsActive:   final > 0,
				PointsValue:    int(final / pointRate),
				IsActive:       true,
			}
			if err := db.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "plan_id"}, {Name: "duration_months"}},
				DoUpdates: clause.AssignmentColumns([]string{"price", "discount_pct", "final_price", "duration_price", "token_amount", "points_active", "points_value", "is_active"}),
			}).Create(&dur).Error; err != nil {
				return err
			}
		}

		off := db.Model(&entity.PlanDuration{}).Where("plan_id = ?", plan.ID)
		if len(months) > 0 {
			off = off.Where("duration_months NOT IN ?", months)
		}
		if err := off.Update("is_active", false).Error; err != nil {
			return err
		}
	}
	return nil
}
