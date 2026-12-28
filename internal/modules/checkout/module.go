package checkout

import (
	"context"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/checkout/controller"
	"rextra-backend/internal/modules/checkout/repository"
	"rextra-backend/internal/modules/checkout/routes"
	"rextra-backend/internal/modules/checkout/service"
	"rextra-backend/internal/pkg/xendit"

	membershipRepo "rextra-backend/internal/modules/membership/repository"
	userRepo "rextra-backend/internal/modules/user/repository"

	"github.com/google/uuid"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type planRepoAdapter struct {
	repo membershipRepo.MembershipPlanRepository
}
func (a *planRepoAdapter) GetByIDWithDurations(ctx context.Context, tx *gorm.DB, id uuid.UUID) (entity.MembershipPlans, error) {
	return a.repo.GetByID(ctx, tx, id)
}

type userRepoAdapter struct {
	repo userRepo.UserRepository
}
func (a *userRepoAdapter) GetByID(ctx context.Context, tx *gorm.DB, id uuid.UUID) (entity.User, error) {
	return a.repo.GetById(ctx, tx, id.String())
}

func InitModule(server *gin.Engine, db *gorm.DB, mw middleware.Middleware, gateway xendit.Client, settler service.PaymentSettler) {
	ctrl := controller.NewCheckoutController(NewService(db, gateway, settler))
	routes.ServeCheckout(server, ctrl, mw)
}

// NewService builds the checkout service with its repository adapters.
func NewService(db *gorm.DB, gateway xendit.Client, settler service.PaymentSettler) service.CheckoutService {
	repo := repository.NewCheckoutRepository(db)
	planRepo := membershipRepo.NewMembershipPlanRepository(db)
	planAdapter := &planRepoAdapter{repo: planRepo}
	userAdapter := &userRepoAdapter{repo: userRepo.NewUserRepository(db)}
	return service.NewCheckoutService(repo, planAdapter, userAdapter, gateway, settler, db)
}
