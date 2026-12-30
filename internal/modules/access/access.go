// Package access decides which features a user's plan opens.
//
// Nothing is locked by default. A feature asks for a plan only after an admin
// turns `enforced` on for its entitlement and maps that entitlement to at
// least one plan duration. Token prices stay with the features themselves:
// this package never charges anything.
package access

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/middleware"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// PlanRequired is the error code of a request the user's plan does not cover.
const PlanRequired = "plan_required"

// Entitlement keys, written {feature}.{sub feature}.{action} as in the RFS
// "Daftar Hak Akses" so an admin can create them with the existing screens.
const (
	KenaliDiriStart  = "kenali_diri.career_profile.start.execute"
	CVDraft          = "cv_generator.draft.create"
	CVReview         = "cv_generator.quality.execute"
	CVJobCheck       = "cv_generator.job_check.execute"
	CVTailored       = "cv_generator.tailored.create"
	ActivityReview   = "portofolio.activity_quality.execute"
	PublicProfile    = "portofolio.public_profile.publish"
	CareerPlanCreate = "rencana_karier.plan.create"
	ActivityTrack    = "eksplorasi.activity.create"
)

type Feature struct {
	Key  string
	Name string
}

// Features are all features that can ask for a plan.
var Features = []Feature{
	{KenaliDiriStart, "Tes Kenali Diri"},
	{CVDraft, "Draf CV"},
	{CVReview, "Penilaian AI untuk CV"},
	{CVJobCheck, "Cek kecocokan lowongan"},
	{CVTailored, "CV yang disesuaikan dengan lowongan"},
	{ActivityReview, "Penilaian AI untuk kegiatan"},
	{PublicProfile, "Profil publik"},
	{CareerPlanCreate, "Rencana Karier baru"},
	{ActivityTrack, "Pantau Kegiatan baru"},
}

// Routes are the requests that use a feature. Only starting something new is
// listed: reading, changing and deleting one's own data never needs a plan.
// Publishing the public profile is checked in its handler, because the same
// route also stops sharing.
var Routes = map[string]string{
	"POST /api/v1/career-profile/recommendation/start":          KenaliDiriStart,
	"POST /api/v1/career-profile/fit-check/start":               KenaliDiriStart,
	"POST /api/v1/cv-documents":                                 CVDraft,
	"POST /api/v1/cv-documents/:id/score":                       CVReview,
	"POST /api/v1/cv-documents/:id/job-checks":                  CVJobCheck,
	"POST /api/v1/cv-documents/:id/job-checks/:check_id/tailor": CVTailored,
	"POST /api/v1/portfolio/activities/:id/quality":             ActivityReview,
	"POST /api/v1/career-plans":                                 CareerPlanCreate,
	"POST /api/v1/exploration/activities":                       ActivityTrack,
}

// State is the answer for one feature. Plans are the plans on sale that open
// it, cheapest first; it is empty while the feature is open.
type State struct {
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Allowed bool     `json:"allowed"`
	Plans   []string `json:"plans"`
	Message string   `json:"message"`
}

type Gate struct{ db *gorm.DB }

func New(db *gorm.DB) *Gate { return &Gate{db: db} }

// States answers for every feature.
func (g *Gate) States(ctx context.Context, userID uuid.UUID) ([]State, error) {
	return g.states(ctx, userID, Features)
}

func (g *Gate) Check(ctx context.Context, userID uuid.UUID, key string) (State, error) {
	for _, f := range Features {
		if f.Key == key {
			list, err := g.states(ctx, userID, []Feature{f})
			if err != nil {
				return State{}, err
			}
			return list[0], nil
		}
	}
	return State{}, errors.New("unknown feature " + key)
}

func (g *Gate) states(ctx context.Context, userID uuid.UUID, features []Feature) ([]State, error) {
	keys := make([]string, 0, len(features))
	for _, f := range features {
		keys = append(keys, f.Key)
	}
	db := g.db.WithContext(ctx)
	// One row per plan duration an enforced feature is mapped to. A feature
	// without a row is open, so turning it on before mapping locks nobody out.
	var rows []struct {
		Key, PlanName string
		Restriction   entity.RestrictionType
		DurationID    uuid.UUID
		OnSale        bool
	}
	if err := db.Raw(`SELECT e.key, e.restriction_type AS restriction, d.id AS duration_id, p.plan_name,
			d.is_active AND p.status = ? AS on_sale
		FROM entitlements e
		JOIN duration_access_mappings m ON m.entitlement_id = e.id AND m.status = ?
		JOIN plan_durations d ON d.id = m.plan_duration_id
		JOIN membership_plans p ON p.id = d.plan_id
		WHERE e.key IN ? AND e.enforced AND e.status = ?
		ORDER BY p.base_price1_m, p.plan_name, d.duration_months`,
		entity.PlanStatusActive, entity.MappingStatusActive, keys, entity.EntitlementStatusActive).Scan(&rows).Error; err != nil {
		return nil, err
	}
	// In the grace week a plan can be renewed but no longer used.
	var mine []uuid.UUID
	if len(rows) > 0 {
		if err := db.Model(&entity.Memberships{}).Where("user_id = ? AND is_active AND duration_id IS NOT NULL AND (expired_at > NOW() OR expired_at IS NULL)", userID).
			Pluck("duration_id", &mine).Error; err != nil {
			return nil, err
		}
	}
	out := make([]State, 0, len(features))
	for _, f := range features {
		st := State{Key: f.Key, Name: f.Name, Allowed: true, Plans: []string{}}
		for _, r := range rows {
			if r.Key != f.Key {
				continue
			}
			if r.Restriction != entity.RestrictionLocked {
				if slices.Contains(mine, r.DurationID) {
					st.Allowed = true
					break
				}
				if r.OnSale && !slices.Contains(st.Plans, r.PlanName) {
					st.Plans = append(st.Plans, r.PlanName)
				}
			}
			st.Allowed = false
		}
		if st.Allowed {
			st.Plans = []string{}
		} else {
			st.Message = planMessage(f.Name, st.Plans)
		}
		out = append(out, st)
	}
	return out, nil
}

func InitModule(server *gin.Engine, db *gorm.DB, m middleware.Middleware) {
	g := New(db)
	server.GET("/api/v1/access", m.Authenticate(), func(ctx *gin.Context) {
		uid, err := userID(ctx)
		if err != nil {
			response.NewFailed("failed get user id from context", myerror.InvalidRequest(err)).Send(ctx)
			return
		}
		list, err := g.States(ctx, uid)
		if err != nil {
			response.NewFailed("failed get access", myerror.DatabaseError(err)).Send(ctx)
			return
		}
		response.NewSuccess("success get access", list).Send(ctx)
	})
}

func userID(ctx *gin.Context) (uuid.UUID, error) {
	id, err := utils.GetUserIdFromCtx(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Parse(id)
}

// Guard refuses requests in Routes that the user's plan does not cover. It
// runs after Authenticate and lets every other route through.
func Guard(db *gorm.DB) gin.HandlerFunc {
	g := New(db)
	return func(ctx *gin.Context) {
		key, gated := Routes[ctx.Request.Method+" "+ctx.FullPath()]
		if !gated {
			return
		}
		uid, err := userID(ctx)
		if err != nil {
			err = myerror.InvalidRequest(err)
		} else {
			err = g.Require(ctx, uid, key)
		}
		if err != nil {
			response.NewFailed(err.Error(), err).SendWithAbort(ctx)
		}
	}
}

// Require returns a 403 with the plans to choose from when the user's plan
// does not cover the feature.
func (g *Gate) Require(ctx context.Context, userID uuid.UUID, key string) error {
	st, err := g.Check(ctx, userID, key)
	if err != nil {
		return myerror.DatabaseError(err)
	}
	if !st.Allowed {
		return myerror.Error{StatusCode: http.StatusForbidden, ErrorCode: PlanRequired, Message: st.Message, Detail: st.Message}
	}
	return nil
}

func planMessage(name string, plans []string) string {
	switch n := len(plans); n {
	case 0:
		return name + " belum dibuka untuk paketmu."
	case 1:
		return name + " tersedia di paket " + plans[0] + "."
	case 2:
		return name + " tersedia di paket " + plans[0] + " dan " + plans[1] + "."
	default:
		return name + " tersedia di paket " + strings.Join(plans[:n-1], ", ") + ", dan " + plans[n-1] + "."
	}
}
