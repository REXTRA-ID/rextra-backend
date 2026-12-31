package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"

	"rextra-backend/internal/modules/account"
	membershipRepo "rextra-backend/internal/modules/membership/repository"
	userRepo "rextra-backend/internal/modules/user/repository"
	entitlementRepo "rextra-backend/internal/modules/user_entitlement/repository"
	tokenRepo "rextra-backend/internal/modules/token/repository"
	personaRepo "rextra-backend/internal/modules/persona/repository"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type (
	UserMembershipService interface {
		GetAll(ctx context.Context, req dto_request.UserMembershipFilterRequest) (dto_response.PaginatedUserMembershipResponse, error)
		GetById(ctx context.Context, membershipID string) (dto_response.GetUserMembershipResponse, error)
		GetMyMembership(ctx context.Context, userID string) (dto_response.GetUserMembershipResponse, error)
		ClaimStarter(ctx context.Context, userID string) error
		GetDashboard(ctx context.Context, userID string) (dto_response.MembershipDashboardResponse, error)
	}

	userMembershipService struct {
		membershipRepo     membershipRepo.UserMembershipRepository
		membershipPlanRepo membershipRepo.MembershipPlanRepository
		userRepo           userRepo.UserRepository
		entitlementRepo    entitlementRepo.UserEntitlementRepository
		tokenRepo          tokenRepo.TokenWalletRepository
		personaRepo        personaRepo.PersonaRepository
		db                 *gorm.DB
	}
)

func NewUserMembershipService(
	membershipRepo membershipRepo.UserMembershipRepository,
	membershipPlanRepo membershipRepo.MembershipPlanRepository,
	userRepo userRepo.UserRepository,
	entitlementRepo entitlementRepo.UserEntitlementRepository,
	tokenRepo tokenRepo.TokenWalletRepository,
	personaRepo personaRepo.PersonaRepository,
	db *gorm.DB,
) UserMembershipService {
	return &userMembershipService{
		membershipRepo:     membershipRepo,
		membershipPlanRepo: membershipPlanRepo,
		userRepo:           userRepo,
		entitlementRepo:    entitlementRepo,
		tokenRepo:          tokenRepo,
		personaRepo:        personaRepo,
		db:                 db,
	}
}

func (s *userMembershipService) GetAll(ctx context.Context, req dto_request.UserMembershipFilterRequest) (dto_response.PaginatedUserMembershipResponse, error) {
	page := req.Page; if page == 0 { page = 1 }
	pageSize := req.PageSize; if pageSize == 0 { pageSize = 10 }
	offset := (page - 1) * pageSize

	models, total, err := s.membershipRepo.GetAllPaginated(ctx, nil, offset, pageSize, req.PlanName, req.Search, req.IsActive)
	if err != nil { return dto_response.PaginatedUserMembershipResponse{}, myerror.DatabaseError(err) }

	var data []dto_response.GetUserMembershipListResponse
	for _, m := range models { data = append(data, toListResponse(m)) }

	return dto_response.PaginatedUserMembershipResponse{
		Data: data, Total: int(total), Page: page, PageSize: pageSize, TotalPages: int(math.Ceil(float64(total) / float64(pageSize))),
	}, nil
}

func (s *userMembershipService) GetById(ctx context.Context, membershipID string) (dto_response.GetUserMembershipResponse, error) {
	parsedID, err := uuid.Parse(membershipID)
	if err != nil { return dto_response.GetUserMembershipResponse{}, myerror.InvalidRequest(err) }
	membership, err := s.membershipRepo.GetByID(ctx, nil, parsedID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) { return dto_response.GetUserMembershipResponse{}, myerror.RecordNotFound("membership") }
		return dto_response.GetUserMembershipResponse{}, myerror.DatabaseError(err)
	}
	return toDetailResponse(membership), nil
}

func (s *userMembershipService) GetMyMembership(ctx context.Context, userID string) (dto_response.GetUserMembershipResponse, error) {
	parsedUserID, err := uuid.Parse(userID)
	if err != nil { return dto_response.GetUserMembershipResponse{}, myerror.InvalidRequest(err) }
	membership, err := s.currentMembership(ctx, parsedUserID)
	if err != nil { return dto_response.GetUserMembershipResponse{}, err }
	resp := toDetailResponse(membership)
	if resp.StarterTrialDays, err = s.trialDays(ctx, userID); err != nil { return dto_response.GetUserMembershipResponse{}, err }
	return resp, nil
}

// starterTrialDays is the Starter Plan (free trial) length fixed by the
// Rextra Club RFS: 30 days from the moment the user claims it. Someone whose
// account was deleted less than a month ago gets returningTrialDays (user's
// decision, 2026-12-31).
const (
	starterTrialDays   = 30
	returningTrialDays = 7
)

func (s *userMembershipService) trialDays(ctx context.Context, userID string) (int, error) {
	user, err := s.userRepo.GetById(ctx, nil, userID)
	if err != nil { return 0, myerror.DatabaseError(err) }
	returning, err := account.RecentlyDeleted(ctx, s.db, user.Email)
	if err != nil { return 0, myerror.DatabaseError(err) }
	if returning { return returningTrialDays, nil }
	return starterTrialDays, nil
}

// currentMembership returns the user's membership row, creating the default
// Standard row for users who have none yet (new accounts only get a row from
// a payment otherwise) and moving an ended Starter trial or paid plan back
// to Standard.
func (s *userMembershipService) currentMembership(ctx context.Context, userID uuid.UUID) (entity.Memberships, error) {
	membership, err := s.membershipRepo.GetByUserID(ctx, nil, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row := entity.NewMembership(userID, entity.PlanNameStandard)
		if standard, perr := s.membershipPlanRepo.GetByPlanName(ctx, nil, entity.PlanNameStandard); perr == nil {
			row.PlanID = &standard.ID
		}
		// A create error is usually a parallel request that inserted the row
		// first (user_id is unique), so read the row back either way.
		_, _ = s.membershipRepo.Create(ctx, nil, row)
		membership, err = s.membershipRepo.GetByUserID(ctx, nil, userID)
	}
	if err != nil { return entity.Memberships{}, myerror.DatabaseError(err) }

	// A Starter trial falls back to Standard once it has ended, a paid
	// Rextra Club plan once its 7-day grace is over; paid history is kept.
	ended := membership.ExpiredAt != nil && !time.Now().Before(*membership.ExpiredAt)
	if grace := membership.GraceEndsAt(); grace != nil {
		ended = !time.Now().Before(*grace)
	}
	if membership.PlanName != entity.PlanNameStandard && ended {
		membership.PlanName = entity.PlanNameStandard
		membership.PlanID = nil
		if standard, perr := s.membershipPlanRepo.GetByPlanName(ctx, nil, entity.PlanNameStandard); perr == nil {
			membership.PlanID = &standard.ID
		}
		membership.DurationID, membership.DurationMonths = nil, nil
		membership.StartedAt, membership.ExpiredAt = nil, nil
		membership.IsActive = true
		membership.Plan, membership.Duration = nil, nil
		membership.UpdatedAt = time.Now().UTC()
		if membership, err = s.membershipRepo.Update(ctx, nil, membership); err != nil {
			return entity.Memberships{}, myerror.DatabaseError(err)
		}
	}
	return membership, nil
}

func (s *userMembershipService) ClaimStarter(ctx context.Context, userID string) error {
	parsedUserID, err := uuid.Parse(userID)
	if err != nil { return myerror.InvalidRequest(err) }

	if _, found, perr := s.personaRepo.GetByUserID(ctx, nil, userID); perr != nil {
		return myerror.DatabaseError(perr)
	} else if !found {
		return myerror.New("selesaikan persona terlebih dahulu untuk mengklaim starter plan", myerror.Error_InvalidRequest)
	}

	membership, err := s.currentMembership(ctx, parsedUserID)
	if err != nil { return err }

	if membership.HasClaimedStarter {
		return myerror.New("anda sudah pernah mengklaim starter plan", myerror.Error_InvalidRequest)
	}
	if membership.PaidCycleCount > 0 || (membership.PlanName != entity.PlanNameStandard && membership.PlanName != entity.PlanNameStarter) {
		return myerror.New("starter plan hanya untuk pengguna yang belum pernah berlangganan rextra club", myerror.Error_InvalidRequest)
	}

	starterPlan, err := s.membershipPlanRepo.GetByPlanName(ctx, nil, entity.PlanNameStarter)
	if err != nil { return myerror.RecordNotFound("starter plan") }

	days, err := s.trialDays(ctx, userID)
	if err != nil { return err }
	now := time.Now().UTC()
	expiredAt := now.AddDate(0, 0, days)

	membership.PlanID = &starterPlan.ID
	membership.PlanName = starterPlan.PlanName
	membership.Plan, membership.Duration = nil, nil

	// Link the 1-month Starter duration so the plan's benefits resolve.
	starterDurations, err := s.membershipPlanRepo.GetDurationsByPlanID(ctx, nil, starterPlan.ID)
	if err == nil {
		for _, d := range starterDurations {
			if d.DurationMonths == 1 {
				membership.DurationID = &d.ID
				mDur := 1
				membership.DurationMonths = &mDur
				break
			}
		}
	}

	membership.StartedAt = &now
	membership.ExpiredAt = &expiredAt
	membership.IsActive = true
	membership.HasClaimedStarter = true
	membership.UpdatedAt = now

	if _, err = s.membershipRepo.Update(ctx, nil, membership); err != nil { return myerror.DatabaseError(err) }
	return nil
}

func (s *userMembershipService) GetDashboard(ctx context.Context, userID string) (dto_response.MembershipDashboardResponse, error) {
	parsedUserID, err := uuid.Parse(userID)
	if err != nil { return dto_response.MembershipDashboardResponse{}, myerror.InvalidRequest(err) }

	// 1. Get Active Membership
	membership, err := s.currentMembership(ctx, parsedUserID)
	if err != nil { return dto_response.MembershipDashboardResponse{}, err }

	// 2. Get Plan Details (for visual assets)
	var tierLabel, emblemKey string
	planBenefits := []string{}
	if membership.PlanID != nil {
		plan, err := s.membershipPlanRepo.GetByID(ctx, nil, *membership.PlanID)
		if err == nil {
			tierLabel = plan.TierLabel
			emblemKey = plan.EmblemKey
			if b, err := plan.GetBenefits(); err == nil && b != nil { planBenefits = b }
		}
	}

	// 3. Get Real Token Balance
	_ = s.tokenRepo.SyncExpiry(ctx, parsedUserID)
	wallet, _ := s.tokenRepo.GetOrCreateByUserID(ctx, nil, parsedUserID)

	// 4. Construct Dashboard Response
	remainingDays := membership.RemainingDays()
	// Only a dated paid plan can run out; Standard has no end date.
	isNearExpiry := membership.IsActive && membership.ExpiredAt != nil && remainingDays <= 7 &&
		membership.PlanName != entity.PlanNameStarter && membership.PlanName != entity.PlanNameStandard
	
	activeUntil := ""
	if membership.ExpiredAt != nil { activeUntil = membership.ExpiredAt.Format("02 January 2006") }

	statusLabel := "REXTRA CLUB"
	if membership.PlanName == entity.PlanName(entity.PLANSTARTER) || membership.PlanName == entity.PlanName(entity.PLANSTANDARD) {
		statusLabel = "REXTRA NON CLUB"
	}

	resp := dto_response.MembershipDashboardResponse{
		Membership: dto_response.MembershipStatusInfo{
			PlanName: string(membership.PlanName), TierLabel: tierLabel, EmblemKey: emblemKey, StatusLabel: statusLabel, ActiveUntil: &activeUntil, RemainingDays: remainingDays, PlanBenefits: planBenefits,
		},
		Wallet: dto_response.TokenWalletInfo{TokenBalance: wallet.Balance},
		UIState: dto_response.MembershipUIState{
			IsNearExpiry: isNearExpiry, IsExpired: !membership.IsActive, HasClaimedStarter: membership.HasClaimedStarter, ThemeColor: getThemeColor(membership.PlanName),
		},
	}

	// 5. Build Benefit Tree
	if membership.DurationID != nil {
		mappings, _ := s.entitlementRepo.GetEntitlementsByPlanDurationID(ctx, membership.DurationID)
		quotas, _ := s.entitlementRepo.GetQuotasByMembershipID(ctx, membership.ID)
		quotaMap := make(map[string]entity.UserEntitlementQuota)
		for _, q := range quotas { quotaMap[q.EntitlementKey] = q }

		// Grouping
		benefitGroups := make(map[uuid.UUID]*dto_response.FeatureBenefitGroup)
		var groupOrder []uuid.UUID

		for _, m := range mappings {
			e := m.Entitlement
			f := e.Feature
			
			if _, ok := benefitGroups[f.ID]; !ok {
				benefitGroups[f.ID] = &dto_response.FeatureBenefitGroup{
					FeatureName: f.Name, Description: f.Description, IconKey: f.Slug,
				}
				groupOrder = append(groupOrder, f.ID)
			}
			
			group := benefitGroups[f.ID]
			
			if f.Type == entity.FeatureTypeSingle {
				group.AccessType = string(e.RestrictionType)
				group.AccessLabel = getAccessLabel(e, quotaMap[e.Key])
			} else {
				group.AccessType = "varied"
				group.AccessLabel = "Bervariasi"
				
				sub := dto_response.SubFeatureBenefit{Name: e.Name, AccessType: string(e.RestrictionType), AccessLabel: getAccessLabel(e, quotaMap[e.Key])}
				if q, ok := quotaMap[e.Key]; ok && e.RestrictionType == entity.RestrictionFrequencyLimited {
					left := q.QuotaRemaining; sub.QuotaLeft = &left
				}
				group.SubFeatures = append(group.SubFeatures, sub)
			}
		}

		for _, id := range groupOrder { resp.Benefits = append(resp.Benefits, *benefitGroups[id]) }
	}

	return resp, nil
}

func getThemeColor(plan entity.PlanName) string {
	switch plan {
	case entity.PlanName(entity.PLANSTARTER): return "#E3F2FD" // Light Blue
	case entity.PlanName(entity.PLANBASIC): return "#E8F5E9"   // Green
	case entity.PlanName(entity.PLANPLUS): return "#F3E5F5"     // Purple
	case entity.PlanName(entity.PLANMAX): return "#FFF8E1"     // Gold/Amber
	default: return "#F5F5F5" // Grey
	}
}

func getAccessLabel(e entity.Entitlement, q entity.UserEntitlementQuota) string {
	switch e.RestrictionType {
	case entity.RestrictionUnlimited: return "Tanpa Batas"
	case entity.RestrictionTokenGated: return "Berbasis Token"
	case entity.RestrictionFrequencyLimited: 
		if q.ID != uuid.Nil { return fmt.Sprintf("%d Sisa Kuota", q.QuotaRemaining) }
		return "Kuota Terbatas"
	case entity.RestrictionLocked: return "Terkunci"
	default: return "Terbatas"
	}
}

func toDetailResponse(m entity.Memberships) dto_response.GetUserMembershipResponse {
	resp := dto_response.GetUserMembershipResponse{
		MembershipID: m.ID.String(), UserID: m.UserID.String(), PlanName: string(m.PlanName), IsActive: m.IsActive, AutoRenew: m.AutoRenew,
		RemainingDays: m.RemainingDays(), HasClaimedStarter: m.HasClaimedStarter, PaidCycleCount: m.PaidCycleCount, CurrentTokenBalance: m.CurrentTokenBalance, CurrentPoinBalance: m.CurrentPoinBalance, EntitlementCount: m.EntitlementCount, UpdatedAt: m.UpdatedAt.Format(time.RFC3339),
	}
	if m.PlanID != nil { resp.PlanID = m.PlanID.String() }
	if m.DurationID != nil { resp.DurationID = m.DurationID.String() }
	if m.DurationMonths != nil { resp.DurationMonths = m.DurationMonths }
	if m.StartedAt != nil { s := m.StartedAt.Format(time.RFC3339); resp.StartedAt = &s }
	if m.ExpiredAt != nil { e := m.ExpiredAt.Format(time.RFC3339); resp.ExpiredAt = &e }
	if m.InGrace(time.Now()) { g := m.GraceEndsAt().Format(time.RFC3339); resp.GraceUntil = &g }
	return resp
}

func toListResponse(m entity.Memberships) dto_response.GetUserMembershipListResponse {
	resp := dto_response.GetUserMembershipListResponse{
		MembershipID: m.ID.String(), UserID: m.UserID.String(), PlanName: string(m.PlanName), IsActive: m.IsActive,
		RemainingDays: m.RemainingDays(), PaidCycleCount: m.PaidCycleCount, UpdatedAt: m.UpdatedAt.Format(time.RFC3339),
	}
	if m.DurationMonths != nil { resp.DurationMonths = m.DurationMonths }
	if m.ExpiredAt != nil { e := m.ExpiredAt.Format(time.RFC3339); resp.ExpiredAt = &e }
	return resp
}
