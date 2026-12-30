package seeders

import (
	"fmt"
	"os"
	"rextra-backend/db/seeder/seeds"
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
		seeds.SeedProfessionSubCategory,
	}
	if os.Getenv("APP_MODE") != "development" {
		return master
	}
	return append([]func(*gorm.DB) error{seeds.SeederUser, seeds.SeedPromos}, master...)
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
