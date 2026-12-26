package service

import (
	"context"
	"errors"
	"testing"

	"rextra-backend/internal/entity"
	authrepo "rextra-backend/internal/modules/auth/repository"
	membership "rextra-backend/internal/modules/membership/repository"
	myjwt "rextra-backend/internal/pkg/jwt"
	"rextra-backend/internal/utils"

	"firebase.google.com/go/v4/auth"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type fakeGoogle struct {
	token *auth.Token
	user  *auth.UserRecord
	err   error
}

func (f fakeGoogle) VerifyIDToken(context.Context, string) (*auth.Token, error) {
	return f.token, f.err
}

func (f fakeGoogle) GetUser(context.Context, string) (*auth.UserRecord, error) {
	return f.user, nil
}

// Unused interface methods panic through the nil embedded interface.
type fakeMemberships struct {
	membership.UserMembershipRepository
	byUser     map[uuid.UUID]entity.Memberships
	failCreate int // number of Create calls that fail before succeeding
}

func (f *fakeMemberships) GetByUserID(_ context.Context, _ *gorm.DB, id uuid.UUID) (entity.Memberships, error) {
	m, ok := f.byUser[id]
	if !ok {
		return entity.Memberships{}, gorm.ErrRecordNotFound
	}
	return m, nil
}

func (f *fakeMemberships) Create(_ context.Context, _ *gorm.DB, m entity.Memberships) (entity.Memberships, error) {
	if f.failCreate > 0 {
		f.failCreate--
		return entity.Memberships{}, errors.New("db down")
	}
	if _, dup := f.byUser[m.UserID]; dup {
		return entity.Memberships{}, errors.New("duplicate key value violates unique constraint")
	}
	f.byUser[m.UserID] = m
	return m, nil
}

type fakePlans struct {
	membership.MembershipPlanRepository
}

func (fakePlans) GetByPlanName(context.Context, *gorm.DB, entity.PlanName) (entity.MembershipPlans, error) {
	return entity.MembershipPlans{ID: uuid.New()}, nil
}

func (fakePlans) GetDurationsByPlanID(context.Context, *gorm.DB, uuid.UUID) ([]entity.PlanDuration, error) {
	return nil, nil
}

type fakeSessions struct {
	authrepo.SessionRepository
}

func (fakeSessions) Create(_ context.Context, _ *gorm.DB, s entity.SessionToken) (entity.SessionToken, error) {
	return s, nil
}

func googleService(users fakeUsers, members *fakeMemberships, g googleVerifier) *authService {
	return &authService{
		userRepository:           users,
		membershipRepository:     members,
		membershipPlanRepository: fakePlans{},
		sessionRepository:        fakeSessions{},
		google:                   g,
	}
}

func signedInWithGoogle(email string, verified bool) fakeGoogle {
	tok := &auth.Token{UID: "uid-1"}
	tok.Firebase.SignInProvider = "google.com"
	return fakeGoogle{
		token: tok,
		user: &auth.UserRecord{
			UserInfo:      &auth.UserInfo{UID: "uid-1", Email: email, DisplayName: "Siswa Baru"},
			EmailVerified: verified,
		},
	}
}

func TestGoogleLoginCreatesVerifiedUserWithStandardMembership(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	users, members := fakeUsers{}, &fakeMemberships{byUser: map[uuid.UUID]entity.Memberships{}}
	s := googleService(users, members, signedInWithGoogle("new@example.com", true))

	res, err := s.LoginWithGoogle(context.Background(), "id-token")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	u, err := users.GetByEmail(context.Background(), nil, "new@example.com")
	if err != nil {
		t.Fatalf("user not created: %v", err)
	}
	if !u.IsVerified || u.Role != entity.RoleUser {
		t.Fatalf("user = %+v, want verified USER", u)
	}
	if u.Password == "" || len(u.Password) < 50 {
		t.Fatalf("password should be a bcrypt hash, got %q", u.Password)
	}
	if _, ok := members.byUser[u.ID]; !ok {
		t.Fatal("new Google user has no Standard membership")
	}
	if _, err := myjwt.GetPayloadForPurpose(res.AccessToken, myjwt.PurposeAccess); err != nil {
		t.Fatalf("access token: %v", err)
	}

	// A second login must not try to create the membership again.
	if _, err := s.LoginWithGoogle(context.Background(), "id-token"); err != nil {
		t.Fatalf("second login: %v", err)
	}
}

func TestGoogleLoginVerifiesExistingUnverifiedUser(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	users, members := fakeUsers{}, &fakeMemberships{byUser: map[uuid.UUID]entity.Memberships{}}
	existing := newUser(t, users, "Password.1")
	existing.IsVerified = false
	users[existing.ID.String()] = existing
	s := googleService(users, members, signedInWithGoogle(existing.Email, true))

	if _, err := s.LoginWithGoogle(context.Background(), "id-token"); err != nil {
		t.Fatalf("login: %v", err)
	}
	if !users[existing.ID.String()].IsVerified {
		t.Fatal("existing user should be verified after Google login")
	}
	if _, ok := members.byUser[existing.ID]; !ok {
		t.Fatal("existing user should get a Standard membership")
	}
	// Whoever registered the unverified account must not keep a working password.
	if ok, _ := utils.CheckPassword(users[existing.ID.String()].Password, []byte("Password.1")); ok {
		t.Fatal("password set before Google verified the email still works")
	}
}

func TestGoogleLoginRetriesMembershipAfterFailure(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	users := fakeUsers{}
	members := &fakeMemberships{byUser: map[uuid.UUID]entity.Memberships{}, failCreate: 1}
	s := googleService(users, members, signedInWithGoogle("retry@example.com", true))

	if _, err := s.LoginWithGoogle(context.Background(), "id-token"); err == nil {
		t.Fatal("first login should fail when the membership cannot be created")
	}
	if _, err := s.LoginWithGoogle(context.Background(), "id-token"); err != nil {
		t.Fatalf("second login: %v", err)
	}
	u, _ := users.GetByEmail(context.Background(), nil, "retry@example.com")
	if _, ok := members.byUser[u.ID]; !ok || !u.IsVerified {
		t.Fatalf("after retry: verified=%v, membership=%v", u.IsVerified, ok)
	}
}

func TestGoogleLoginRejects(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	cases := map[string]googleVerifier{
		"bad id token":        fakeGoogle{err: errors.New("bad token")},
		"unverified email":    signedInWithGoogle("x@example.com", false),
		"firebase not set up": nil,
	}
	for name, g := range cases {
		t.Run(name, func(t *testing.T) {
			s := googleService(fakeUsers{}, &fakeMemberships{byUser: map[uuid.UUID]entity.Memberships{}}, g)
			if _, err := s.LoginWithGoogle(context.Background(), "id-token"); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}
