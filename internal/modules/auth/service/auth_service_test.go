package service

import (
	"context"
	"errors"
	"testing"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"
	myjwt "rextra-backend/internal/pkg/jwt"
	"rextra-backend/internal/utils"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// fakeUsers is an in-memory UserRepository keyed by user id.
type fakeUsers map[string]entity.User

func (f fakeUsers) Create(_ context.Context, _ *gorm.DB, u entity.User) (entity.User, error) {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	f[u.ID.String()] = u
	return u, nil
}

func (f fakeUsers) GetById(_ context.Context, _ *gorm.DB, id string) (entity.User, error) {
	u, ok := f[id]
	if !ok {
		return entity.User{}, gorm.ErrRecordNotFound
	}
	return u, nil
}

func (f fakeUsers) GetByIDs(_ context.Context, _ *gorm.DB, ids []uuid.UUID) (map[uuid.UUID]entity.User, error) {
	out := map[uuid.UUID]entity.User{}
	for _, id := range ids {
		if u, ok := f[id.String()]; ok {
			out[id] = u
		}
	}
	return out, nil
}

func (f fakeUsers) GetByEmail(_ context.Context, _ *gorm.DB, email string) (entity.User, error) {
	for _, u := range f {
		if u.Email == email {
			return u, nil
		}
	}
	return entity.User{}, gorm.ErrRecordNotFound
}

func (f fakeUsers) Update(_ context.Context, _ *gorm.DB, u entity.User) (entity.User, error) {
	f[u.ID.String()] = u
	return u, nil
}

func newUser(t *testing.T, users fakeUsers, password string) entity.User {
	t.Helper()
	hash, err := utils.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	u := entity.User{ID: uuid.New(), Email: "student@example.com", Password: hash, IsVerified: true}
	users[u.ID.String()] = u
	return u
}

func resetToken(t *testing.T, u entity.User) string {
	t.Helper()
	tok, err := myjwt.GenerateToken(map[string]string{
		"user_id":          u.ID.String(),
		"email":            u.Email,
		myjwt.ClaimPurpose: myjwt.PurposeResetPassword,
		claimPasswordPrint: passwordFingerprint(u.Password),
	}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestChangePasswordResetLinkWorksOnce(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	users := fakeUsers{}
	u := newUser(t, users, "OldPassword1")
	svc := &authService{userRepository: users}
	link := resetToken(t, u)

	if err := svc.ChangePassword(context.Background(), dto_request.ChangePasswordRequest{Token: link, NewPassword: "NewPassword1"}); err != nil {
		t.Fatalf("first use: %v", err)
	}
	if ok, _ := utils.CheckPassword(users[u.ID.String()].Password, []byte("NewPassword1")); !ok {
		t.Fatal("password was not changed")
	}

	if err := svc.ChangePassword(context.Background(), dto_request.ChangePasswordRequest{Token: link, NewPassword: "Hijacked123"}); err == nil {
		t.Fatal("second use of the same reset link was accepted")
	}
}

func TestChangePasswordRejectsLoginToken(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	users := fakeUsers{}
	u := newUser(t, users, "OldPassword1")
	svc := &authService{userRepository: users}

	access, err := myjwt.GenerateToken(map[string]string{
		"user_id":          u.ID.String(),
		"email":            u.Email,
		myjwt.ClaimPurpose: myjwt.PurposeAccess,
	}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.ChangePassword(context.Background(), dto_request.ChangePasswordRequest{Token: access, NewPassword: "Hijacked123"}); err == nil {
		t.Fatal("login token was accepted as a reset link")
	}
}

func TestCheckResetLinkDoesNotUseItUp(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	users := fakeUsers{}
	u := newUser(t, users, "OldPassword1")
	svc := &authService{userRepository: users}
	link := resetToken(t, u)

	for range 2 {
		if err := svc.CheckResetLink(context.Background(), link); err != nil {
			t.Fatalf("a fresh link: %v", err)
		}
	}
	if err := svc.ChangePassword(context.Background(), dto_request.ChangePasswordRequest{Token: link, NewPassword: "NewPassword1"}); err != nil {
		t.Fatal(err)
	}
	var e myerror.Error
	if err := svc.CheckResetLink(context.Background(), link); !errors.As(err, &e) || e.StatusCode != 401 {
		t.Errorf("a used link: %v, want 401", err)
	}
}
