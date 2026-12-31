package config

import (
	"context"
	"errors"
	"net/http"
	"os/signal"
	"syscall"
	"time"
	"rextra-backend/db"

	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/ai_report"
	"rextra-backend/internal/modules/account"
	"rextra-backend/internal/modules/access"
	"rextra-backend/internal/modules/access_check"
	"rextra-backend/internal/modules/token/expiry"
	action_category "rextra-backend/internal/modules/action_category"
	"rextra-backend/internal/modules/auth"
	"rextra-backend/internal/modules/checkout"
	"rextra-backend/internal/modules/entitlement"
	"rextra-backend/internal/modules/feature"
	"rextra-backend/internal/modules/jejak_studi"
	jelajahprofesi "rextra-backend/internal/modules/jelajah_profesi"
	kenalidiri "rextra-backend/internal/modules/kenali_diri"
	"rextra-backend/internal/modules/membership"
	membershipRepository "rextra-backend/internal/modules/membership/repository"
	"rextra-backend/internal/modules/payment"
	"rextra-backend/internal/modules/pengaturan"
	"rextra-backend/internal/modules/career_plan"
	"rextra-backend/internal/modules/persona"
	"rextra-backend/internal/modules/photo"
	"rextra-backend/internal/modules/exploration"
	"rextra-backend/internal/modules/portfolio"
	"rextra-backend/internal/modules/portfolio_profile"
	"rextra-backend/internal/modules/profile_link"
	"rextra-backend/internal/modules/cv"
	"rextra-backend/internal/modules/poin"
	"rextra-backend/internal/modules/promo"
	"rextra-backend/internal/modules/push"
	"rextra-backend/internal/modules/realtime"
	promoRepo "rextra-backend/internal/modules/promo/repository"
	promoService "rextra-backend/internal/modules/promo/service"
	"rextra-backend/internal/modules/subscription"
	"rextra-backend/internal/modules/token"
	tokenRepo "rextra-backend/internal/modules/token/repository"
	"rextra-backend/internal/modules/transaction_history"
	"rextra-backend/internal/modules/user"
	"rextra-backend/internal/modules/voucher"
	careerprofile "rextra-backend/internal/modules/career_profile"
	"rextra-backend/internal/modules/user_entitlement"
	"rextra-backend/internal/pkg/cache"
	mailer "rextra-backend/internal/pkg/email"
	"rextra-backend/internal/pkg/export"
	"rextra-backend/internal/pkg/monitor"
	"rextra-backend/internal/pkg/xendit"

	"log"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type RestConfig struct {
	server *gin.Engine
}

func NewRest() RestConfig {
	db := db.New()
	monitor.Start()
	server := NewRouter(newEngine())
	server.GET("/api/siap", ready(db))
	middleware := middleware.New(db)
	gateway := xendit.NewFromEnv()

	var (
		mailerService mailer.Mailer = mailer.New()
	)

	// 1. Initialize Base & Master Data Modules
	auth.InitModule(server, db, middleware, mailerService)
	user.InitModule(server, db, middleware)
	action_category.InitModule(server, db, middleware)
	feature.InitModule(server, db, middleware)
	entitlement.InitModule(server, db, middleware)
	
	// 2. Initialize Shared Logic Modules
	token.InitModule(server, db, middleware)
	poin.InitModule(server, db, middleware)
	
	// 3. Initialize Settings & Promo
	pengaturan.InitModule(server, db, middleware)
	promo.InitModule(server, db, middleware)
	voucher.InitModule(server, db, middleware)
	careerprofile.InitModule(server, db, middleware)

	// 4. Initialize Core Business Modules
	membership.InitModule(server, db, middleware)
	paymentService := payment.InitModule(server, db, middleware, gateway)
	account.InitModule(server, db, middleware, paymentService)
	ai_report.InitModule(server, db, middleware)
	subscription.InitModule(server, db, middleware)
	
	// Membership tokens end with their period; reads also expire them, this
	// catches users who do not open the app.
	go func() {
		for {
			_ = expiry.SweepDue(context.Background(), db, time.Now().UTC())
			if err := account.Purge(context.Background(), db); err != nil { log.Printf("[ACCOUNT] purge: %v", err); monitor.Report("purge", err) }
			time.Sleep(time.Hour)
		}
	}()

	// 5. Initialize User Services
	access_check.NewAccessCheckService(db, tokenRepo.NewTokenWalletRepository(db), tokenRepo.NewTokenLedgerRepository(db))
	
	discountRepository := promoRepo.NewDiscountRepository(db)
	redemptionRepository := promoRepo.NewDiscountRedemptionRepository(db)
	
	// Adapter for PromoService to read plan duration
	planDurationRepo := membershipRepository.NewPlanDurationRepository(db)
	planDurationPromoAdapter := &planDurationPromoAdapter{repo: planDurationRepo}
	_ = promoService.NewDiscountService(discountRepository, redemptionRepository, planDurationPromoAdapter, db)

	checkout.InitModule(server, db, middleware, gateway, paymentService)
	transaction_history.InitModule(server, db, middleware)
	user_entitlement.InitModule(server, db, middleware)

	// 6. Career modules: persona, Kenali Diri, Jelajah Profesi
	cacheService := cache.New()
	var exportService export.ExportService = export.New()
	persona.InitModule(server, db, middleware)
	access.InitModule(server, db, middleware)
	career_plan.InitModule(server, db, middleware)
	jejak_studi.InitModule(server, db, middleware)
	portfolio.InitModule(server, db, middleware)
	portfolio_profile.InitModule(server, db, middleware)
	profile_link.InitModule(server, db, middleware)
	photos := photo.Start(context.Background(), db)
	photo.InitModule(server, photos, middleware)
	cv.InitModule(server, db, middleware, photos)
	exploration.InitModule(server, db, middleware)
	kenalidiri.InitModule(server, db, middleware, cacheService, exportService)
	jelajahprofesi.InitModule(server, db, middleware)
	realtime.InitModule(server, db, middleware)
	push.InitModule(server, db, middleware)

	return RestConfig{
		server: server,
	}
}

type planDurationPromoAdapter struct {
	repo membershipRepository.PlanDurationRepository
}

func (a *planDurationPromoAdapter) GetByID(ctx context.Context, tx *gorm.DB, id uuid.UUID) (promoService.PlanDurationInfo, error) {
	duration, err := a.repo.GetByID(ctx, tx, id)
	if err != nil { return promoService.PlanDurationInfo{}, err }
	planName := ""
	if duration.Plan != nil { planName = string(duration.Plan.PlanName) }
	return promoService.PlanDurationInfo{
		ID:             duration.ID,
		PlanID:         duration.PlanID,
		PlanName:       planName,
		FinalPrice:     duration.FinalPrice,
		DurationMonths: duration.DurationMonths,
	}, nil
}

// address prefers APP_PORT; Cloud Run gives PORT.
func address() string {
	port := os.Getenv("APP_PORT")
	if port == "" {
		port = os.Getenv("PORT")
	}
	if port == "" {
		port = "8000"
	}
	return os.Getenv("APP_HOST") + ":" + port
}

func (ap *RestConfig) Start() {
	srv := &http.Server{Addr: address(), Handler: ap.server}
	stop, done := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer done()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		<-stop.Done()
		// Cloud Run kills the process 10 seconds after asking it to stop.
		ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	log.Printf("[SYSTEM] REXTRA Backend is running on %s", srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Panicf("failed to start server: %s", err)
	}
	<-finished
	monitor.Flush()
}
