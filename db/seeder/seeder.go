package seeders

import (
	"fmt"
	"os"
	"rextra-backend/db/seeder/seeds"
	"rextra-backend/internal/entity"
	mylog "rextra-backend/internal/pkg/logger"

	"gorm.io/gorm"
)

// chosen leaves the demo accounts and promos out of every server that is not
// for development: the accounts include an admin with a known password.
func chosen() []func(*gorm.DB) error {
	master := []func(*gorm.DB) error{
		seeds.SeederMembershipPlan,
		seeds.SeedPlanDurations,
		seeds.SeedTokenBundles,
		seeds.SeederRiasecCodes,
		seeds.SeedKenaliDiriCategories,
		seeds.SeedProfessionMainCategory,
		seeds.SeedProfessionSubCategory, // stays last: see SeedingIfEmpty
	}
	if os.Getenv("APP_MODE") != "development" {
		return master
	}
	return append([]func(*gorm.DB) error{seeds.SeederUser, seeds.SeedPromos}, master...)
}

// SeedingIfEmpty is for a server that prepares its database on every start.
// Seeding resets plan prices and token bundles, so it must not run again after
// an admin changed them. The last seeder's table tells whether all of them ran.
func SeedingIfEmpty(db *gorm.DB) error {
	var n int64
	if err := db.Model(&entity.ProfessionSubCategory{}).Limit(1).Count(&n).Error; err != nil || n > 0 {
		return err
	}
	return Seeding(db)
}

func Seeding(db *gorm.DB) error {
	fmt.Println(mylog.ColorizeInfo("\n=========== Start Seeding ==========="))
	for _, seeder := range chosen() {
		if err := seeder(db); err != nil {
			return err
		}
	}

	return nil
}
