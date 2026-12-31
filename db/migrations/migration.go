package migrations

import (
	"fmt"
	"rextra-backend/internal/entity"
	mylog "rextra-backend/internal/pkg/logger"

	"gorm.io/gorm"
)

func Migrate(db *gorm.DB) error {
	fmt.Println(mylog.ColorizeInfo("\n=========== Start Migrate ==========="))
	mylog.Infof("Migrating Tables...")

	if err := db.Exec(`CREATE EXTENSION IF NOT EXISTS "uuid-ossp"`).Error; err != nil {
		return err
	}

	//migrate table
	if err := db.AutoMigrate(
		&entity.User{},
		&entity.KenaliDiriCategory{},
		&entity.KenaliDiriHistory{},
		&entity.SessionToken{},
		&entity.Persona{},
		&entity.CareerPlan{}, &entity.CareerPlanStep{},
		&entity.UserEducation{}, &entity.EducationLog{},
		&entity.PortfolioSemester{},
		&entity.PortfolioActivity{}, &entity.PublicProfile{},
		&entity.UserLink{},
		&entity.CVDocument{}, &entity.CVJobCheck{}, &entity.UserPhoto{}, &entity.ProfilePhoto{},
		&entity.ExplorationCatalogItem{},
		&entity.ExplorationActivity{},
		&entity.ExplorationStage{},
		// &entity.Riasec{},
		&entity.RiasecCode{},
		&entity.CareerProfileTestSession{},
		&entity.UserCareerProfile{},
		&entity.RiasecQuestionSet{},
		&entity.RiasecResponse{},
		&entity.RiasecResult{},
		&entity.IkigaiCandidateProfession{},
		&entity.IkigaiResponse{},
		&entity.IkigaiDimensionScore{},
		&entity.IkigaiTotalScore{},

		&entity.StudentFeedback{},
		&entity.ExpertFeedback{},

		&entity.KenaliDiriFeedback{},

		&entity.CareerProfileFeedbackStudent{},
		&entity.CareerProfileObstacleOption{},
		&entity.CareerProfileFeedbackObstacle{},

		&entity.CareerProfileFeedbackExpert{},
		&entity.CareerProfileExpertObstacleOption{},
		&entity.CareerProfileFeedbackExpertObstacle{},

		&entity.CareerRecommendation{},
		// &entity.UserIkigai{},
		// &entity.UserRiasec{},
		&entity.TokenBundlePackage{},
		&entity.TokenLedger{},
		&entity.TokenWallet{},
		&entity.Voucher{},
		&entity.TopupTransaction{},
		&entity.CustomPricingTier{},
		&entity.CustomPricingConfig{},

		// Jelajah Profesi Level 1
		&entity.ProfessionMainCategory{},
		&entity.Skill{},
		&entity.Tool{},
		&entity.StudyProgram{},

		// Jelajah Profesi Level 2
		&entity.ProfessionSubCategory{},

		// Jelajah Profesi Level 3
		&entity.Profession{},

		// Jelajah Profesi Level 4
		&entity.ProfessionAlias{},
		&entity.ProfessionActivity{},
		&entity.ProfessionMarketInsight{},
		&entity.ProfessionCareerPath{},

		// Jelajah Profesi Level 5
		&entity.ProfessionSkill{},
		&entity.ProfessionTool{},
		&entity.ProfessionStudyProgram{},

		// Membership
		&entity.PlanDuration{},
		&entity.MembershipPlans{},
		&entity.Memberships{},

		// Redemption Code
		&entity.RedemptionCode{},

		// Transaction
		&entity.PaymentTransactions{},

		// Poin Transaction
		&entity.PoinTransactions{},

		// Token Usage
		&entity.TokenTransaction{},
		&entity.TokenUsageHistory{},

		// Promo Code (Sekarang Discounts)
		&entity.Discounts{},
		&entity.DiscountRedemption{},

		// Hak Akses (Access Rights)
		&entity.Feature{},
		&entity.SubFeature{},
		&entity.ActionCategory{},
		&entity.Entitlement{},
		&entity.DurationAccessMapping{},

		// Jelajah Profesi Level 6 (User Relations)
		&entity.UserFavoriteProfession{},

		// Written when a Rextra Club payment succeeds.
		&entity.SubscriptionCycle{},
		&entity.UserEntitlementQuota{},
		&entity.TokenGrant{},
	); err != nil {
		return err
	}

	mylog.Infof("Renaming plan Pro to Plus...")
	if err := RenamePlanProToPlus(db); err != nil {
		return err
	}

	mylog.Infof("Migration completed successfully")

	mylog.Infof("Adding feedback indexes...")
	if err := AddFeedbackIndexes(db); err != nil {
		return err
	}

	mylog.Infof("Adding feedback constraints...")
	if err := AddFeedbackConstraints(db); err != nil {
		return err
	}

	mylog.Infof("Adding jelajah profesi constraints...")
	if err := AddJelajahProfesiConstraints(db); err != nil {
		return err
	}

	mylog.Infof("Adding realtime outbox...")
	if err := AddRealtimeOutbox(db); err != nil {
		return err
	}

	mylog.Infof("Adding push tables...")
	if err := AddPushTables(db); err != nil {
		return err
	}

	mylog.Infof("Adding AI reports...")
	if err := AddAIReports(db); err != nil {
		return err
	}

	mylog.Infof("Adding account deletions...")
	if err := AddAccountDeletions(db); err != nil {
		return err
	}

	mylog.Infof("Adding photo deletions...")
	if err := AddPhotoDeletions(db); err != nil {
		return err
	}

	return nil
}
