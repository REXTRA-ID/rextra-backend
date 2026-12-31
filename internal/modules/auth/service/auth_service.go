package service

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"
	"fmt"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	authen "rextra-backend/internal/modules/auth/repository"
	membership "rextra-backend/internal/modules/membership/repository"
	user "rextra-backend/internal/modules/user/repository"
	mailer "rextra-backend/internal/pkg/email"
	myerror "rextra-backend/internal/pkg/error"
	myjwt "rextra-backend/internal/pkg/jwt"
	"rextra-backend/internal/utils"

	"os"
	"time"

	"firebase.google.com/go/v4/auth"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const verificationSubject = "Verifikasi akun REXTRA"

// claimPasswordPrint holds passwordFingerprint in a reset-password token.
const claimPasswordPrint = "pwd"

// SessionDuration is the lifetime of a login session (access token and its
// refresh session). The frontend keeps its cookies for the same time.
const SessionDuration = 7 * 24 * time.Hour

type (
	AuthService interface {
		Register(ctx context.Context, req dto_request.RegisterRequest) (dto_response.RegisterResponse, error)
		Login(ctx context.Context, req dto_request.LoginRequest) (dto_response.LoginResponse, error)
		Verify(ctx context.Context, authtoken string) error
		ForgetPassword(ctx context.Context, req dto_request.ForgetPasswordRequest) error
		ChangePassword(ctx context.Context, req dto_request.ChangePasswordRequest) error
		GetMe(ctx context.Context, userId string) (dto_response.GetMe, error)
		UpdateStudy(ctx context.Context, userId string, req dto_request.UpdateStudyRequest) (dto_response.GetMe, error)
		SetBirthDate(ctx context.Context, userId string, req dto_request.SetBirthDateRequest) (dto_response.GetMe, error)
		SendVerificationEmail(ctx context.Context, email string) error
		// CheckResetLink reports whether a reset link still works, without using it.
		CheckResetLink(ctx context.Context, token string) error
		// Logout ends one login of the user; its access token stops working.
		Logout(ctx context.Context, userID, sessionID, refreshToken string) error
		LoginWithGoogle(ctx context.Context, idToken string) (dto_response.LoginResponse, error)
	}

	authService struct {
		userRepository           user.UserRepository
		membershipRepository     membership.UserMembershipRepository
		membershipPlanRepository membership.MembershipPlanRepository
		sessionRepository        authen.SessionRepository
		mailService              mailer.Mailer
		google                   googleVerifier
		db                       *gorm.DB
	}

	// googleVerifier is the part of the Firebase auth client Google login uses.
	googleVerifier interface {
		VerifyIDToken(ctx context.Context, idToken string) (*auth.Token, error)
		GetUser(ctx context.Context, uid string) (*auth.UserRecord, error)
	}
)

func NewAuth(userRepository user.UserRepository,
	membershipRepository membership.UserMembershipRepository,
	membershipPlanRepository membership.MembershipPlanRepository,
	sessionRepository authen.SessionRepository,
	mailService mailer.Mailer,
	firebaseClient *auth.Client,
	db *gorm.DB) AuthService {
	s := &authService{
		userRepository:           userRepository,
		membershipRepository:     membershipRepository,
		membershipPlanRepository: membershipPlanRepository,
		sessionRepository:        sessionRepository,
		mailService:              mailService,
		db:                       db,
	}
	// A nil *auth.Client stored in the interface would not compare equal to nil.
	if firebaseClient != nil {
		s.google = firebaseClient
	}
	return s
}

func (s *authService) Register(ctx context.Context, req dto_request.RegisterRequest) (dto_response.RegisterResponse, error) {
	_, err := s.userRepository.GetByEmail(ctx, nil, req.Email)
	if err == nil {
		return dto_response.RegisterResponse{}, myerror.New("user with this email already exist", myerror.Error_RecordAlreadyExist)
	}

	hashPassword, err := utils.HashPassword(req.Password)
	if err != nil {
		return dto_response.RegisterResponse{}, myerror.ProcessingError(err)
	}

	userCreation, err := registerUser(req, hashPassword)
	if err != nil {
		return dto_response.RegisterResponse{}, err
	}

	createResult, err := s.userRepository.Create(ctx, nil, userCreation)
	if err != nil {
		return dto_response.RegisterResponse{}, err
	}

	token, err := myjwt.GenerateToken(map[string]string{
		"user_id":          createResult.ID.String(),
		"email":            createResult.Email,
		myjwt.ClaimPurpose: myjwt.PurposeVerifyEmail,
	}, 24*time.Hour)
	if err != nil {
		return dto_response.RegisterResponse{}, err
	}

	token = fmt.Sprintf("%s/auth/verify?token=%s", os.Getenv("APP_URL"), token)
	if err := s.mailService.MakeMail("./internal/pkg/email/template/verification_email.html", map[string]any{
		"Fullname": createResult.Fullname,
		"Verify":   token,
	}).Send(createResult.Email, verificationSubject).Error; err != nil {
		return dto_response.RegisterResponse{}, err
	}

	return dto_response.RegisterResponse{
		ID:          createResult.ID.String(),
		Fullname:    createResult.Fullname,
		Email:       createResult.Email,
		PhoneNumber: createResult.PhoneNumber,
		Role:        string(createResult.Role),
	}, nil
}

// registerUser builds the new user from the request, checking the optional
// study info the mobile sign-up form sends.
func registerUser(req dto_request.RegisterRequest, passwordHash string) (entity.User, error) {
	institution := strings.TrimSpace(req.Institution)
	if utf8.RuneCountInString(institution) > 150 {
		return entity.User{}, myerror.InvalidRequest(errors.New("institution: at most 150 characters"))
	}
	switch req.StudyStatus {
	case "", entity.StudyStatusUniversity:
	case entity.StudyStatusStudent:
		if req.Semester != nil {
			return entity.User{}, myerror.InvalidRequest(errors.New("semester is only for mahasiswa"))
		}
	default:
		return entity.User{}, myerror.InvalidRequest(errors.New("study_status: must be siswa or mahasiswa"))
	}
	if req.Semester != nil && !validSemester(*req.Semester) {
		return entity.User{}, myerror.InvalidRequest(errors.New("semester: must be between 1 and 14"))
	}
	born, err := parseBirthDate(req.BirthDate, time.Now())
	if err != nil {
		return entity.User{}, myerror.InvalidRequest(err)
	}
	return entity.User{
		Fullname:    req.Fullname,
		Email:       req.Email,
		Password:    passwordHash,
		BirthDate:   born,
		PhoneNumber: req.PhoneNumber,
		Institution: institution,
		Semester:    req.Semester,
		StudyStatus: req.StudyStatus,
	}, nil
}

func (s *authService) Verify(ctx context.Context, token string) error {
	payloadToken, err := myjwt.GetPayloadForPurpose(token, myjwt.PurposeVerifyEmail)
	if err != nil { return myerror.InvalidToken() }

	user, err := s.userRepository.GetByEmail(ctx, nil, payloadToken["email"])
	// The account was deleted after the email was sent.
	if errors.Is(err, gorm.ErrRecordNotFound) { return myerror.InvalidToken() }
	if err != nil { return err }

	if err := s.grantStandardMembership(ctx, user.ID); err != nil {
		return err
	}

	user.IsVerified = true
	_, err = s.userRepository.Update(ctx, nil, user)
	return err
}

func (s *authService) ForgetPassword(ctx context.Context, req dto_request.ForgetPasswordRequest) error {
	user, err := s.userRepository.GetByEmail(ctx, nil, req.Email)
	if err != nil { return err }
	if !user.IsVerified { return errors.New("user not verified") }

	token, err := myjwt.GenerateToken(map[string]string{
		"user_id":          user.ID.String(),
		"email":            user.Email,
		myjwt.ClaimPurpose: myjwt.PurposeResetPassword,
		claimPasswordPrint: passwordFingerprint(user.Password),
	}, 24*time.Hour)
	if err != nil { return err }

	token = fmt.Sprintf("%s/auth/reset?token=%s", os.Getenv("APP_URL"), token)
	if err := s.mailService.MakeMail("./internal/pkg/email/template/forget_password_email.html", map[string]any{
		"Fullname": user.Fullname,
		"Link":     token,
	}).Send(user.Email, "Buat kata sandi baru REXTRA").Error; err != nil { return err }
	return nil
}

// passwordFingerprint ties a reset token to the password hash it was issued
// for: once the password changes, every earlier reset link stops working, so a
// link can only be used once.
func passwordFingerprint(passwordHash string) string {
	sum := sha256.Sum256([]byte(passwordHash))
	return hex.EncodeToString(sum[:])[:32]
}

func (s *authService) CheckResetLink(ctx context.Context, token string) error {
	_, err := s.resetUser(ctx, token)
	return err
}

// resetUser returns the account a reset link still works for.
func (s *authService) resetUser(ctx context.Context, token string) (entity.User, error) {
	payload, err := myjwt.GetPayloadForPurpose(token, myjwt.PurposeResetPassword)
	if err != nil { return entity.User{}, myerror.InvalidToken() }

	user, err := s.userRepository.GetById(ctx, nil, payload["user_id"])
	if errors.Is(err, gorm.ErrRecordNotFound) { return entity.User{}, myerror.InvalidToken() }
	if err != nil { return entity.User{}, myerror.DatabaseError(err) }

	if subtle.ConstantTimeCompare(
		[]byte(payload[claimPasswordPrint]),
		[]byte(passwordFingerprint(user.Password)),
	) != 1 {
		return entity.User{}, myerror.InvalidToken()
	}
	return user, nil
}

func (s *authService) ChangePassword(ctx context.Context, req dto_request.ChangePasswordRequest) error {
	user, err := s.resetUser(ctx, req.Token)
	if err != nil { return err }

	hashedPassword, err := utils.HashPassword(req.NewPassword)
	if err != nil { return err }
	user.Password = hashedPassword

	// Together: a new password that leaves old logins alive would lock nobody out.
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := s.userRepository.Update(ctx, tx, user); err != nil {
			return err
		}
		return s.sessionRepository.EndAll(ctx, tx, user.ID.String())
	})
	if err != nil {
		return myerror.DatabaseError(err)
	}
	return nil
}

func (s *authService) Login(ctx context.Context, req dto_request.LoginRequest) (dto_response.LoginResponse, error) {
	user, err := s.userRepository.GetByEmail(ctx, nil, req.Email)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) { return dto_response.LoginResponse{}, myerror.InvalidCreds() }
		return dto_response.LoginResponse{}, err
	}

	if !user.IsVerified { 
		return dto_response.LoginResponse{}, myerror.New("user is not verify", myerror.Error_Unauthorized) 
	}

	checkPassword, err := utils.CheckPassword(user.Password, []byte(req.Password))
	if !checkPassword || err != nil { 
		return dto_response.LoginResponse{}, myerror.InvalidCreds() 
	}

	sessionID := uuid.NewString()
	accessToken, err := myjwt.GenerateToken(map[string]string{
		"user_id": user.ID.String(),
		"email":   user.Email,
		"role":    string(user.Role),
		myjwt.ClaimPurpose: myjwt.PurposeAccess,
		myjwt.ClaimSession: sessionID,
	}, SessionDuration)
	if err != nil { 
		return dto_response.LoginResponse{}, err 
	}

	token, err := utils.RandomData(32)
	if err != nil { return dto_response.LoginResponse{}, myerror.ProcessingError(err) }

	if s.sessionRepository == nil {
		return dto_response.LoginResponse{}, errors.New("internal server error: session repository nil")
	}

	refreshToken, err := s.sessionRepository.Create(ctx, nil, entity.SessionToken{
		ID: sessionID, UserID: user.ID.String(), Token: token, ExpiresAt: time.Now().Add(SessionDuration),
		IsActive: true, AuthProvider: "local", DeviceInfo: nil,
	})
	if err != nil { 
		return dto_response.LoginResponse{}, myerror.DatabaseError(err) 
	}

	return dto_response.LoginResponse{AccessToken: accessToken, RefreshToken: refreshToken.Token, Role: string(user.Role)}, nil
}

func (s *authService) GetMe(ctx context.Context, userId string) (dto_response.GetMe, error) {
	user, err := s.userRepository.GetById(ctx, nil, userId)
	if err != nil { return dto_response.GetMe{}, err }
	return meOf(user), nil
}

func (s *authService) SendVerificationEmail(ctx context.Context, email string) error {
	user, err := s.userRepository.GetByEmail(ctx, nil, email)
	if err == gorm.ErrRecordNotFound || err != nil { return err }
	token, err := myjwt.GenerateToken(map[string]string{
		"user_id":          user.ID.String(),
		"email":            user.Email,
		myjwt.ClaimPurpose: myjwt.PurposeVerifyEmail,
	}, 24*time.Hour)
	if err != nil { return err }
	token = fmt.Sprintf("%s/auth/verify?token=%s", os.Getenv("APP_URL"), token)
	if err := s.mailService.MakeMail("./internal/pkg/email/template/verification_email.html", map[string]any{"Fullname": user.Fullname, "Verify": token}).Send(user.Email, verificationSubject).Error; err != nil { return err }
	return nil
}

func (s *authService) Logout(ctx context.Context, userID, sessionID, refreshToken string) error {
	if err := s.sessionRepository.End(ctx, userID, sessionID, refreshToken); err != nil {
		return myerror.DatabaseError(err)
	}
	return nil
}

// grantStandardMembership gives a newly verified user the free Standard plan.
// It does nothing when the user already has a membership.
func (s *authService) grantStandardMembership(ctx context.Context, userID uuid.UUID) error {
	if _, err := s.membershipRepository.GetByUserID(ctx, nil, userID); err == nil {
		return nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return myerror.DatabaseError(err)
	}
	// Initialize membership with Standard plan
	standardPlan, err := s.membershipPlanRepository.GetByPlanName(ctx, nil, entity.PlanName(entity.PLANSTANDARD))
	if err != nil { return err }

	userMembership := entity.NewMembership(userID, entity.PlanName(entity.PLANSTANDARD))
	userMembership.PlanID = &standardPlan.ID
	
	// Try to find default 1 month duration for Standard benefits
	standardDurations, err := s.membershipPlanRepository.GetDurationsByPlanID(ctx, nil, standardPlan.ID)
	if err == nil {
		for _, d := range standardDurations {
			if d.DurationMonths == 1 {
				userMembership.DurationID = &d.ID
				userMembership.DurationMonths = &d.DurationMonths
				break
			}
		}
	}

	userMembership.IsActive = true
	userMembership.HasClaimedStarter = false
	userMembership.ExpiredAt = nil // Standard is unlimited

	_, err = s.membershipRepository.Create(ctx, nil, userMembership)
	return err

}

func (s *authService) LoginWithGoogle(ctx context.Context, idToken string) (dto_response.LoginResponse, error) {
	if s.google == nil {
		return dto_response.LoginResponse{}, myerror.ProcessingError(errors.New("google login is not configured"))
	}

	authToken, err := s.google.VerifyIDToken(ctx, idToken)
	if err != nil {
		return dto_response.LoginResponse{}, myerror.InvalidToken()
	}

	record, err := s.google.GetUser(ctx, authToken.UID)
	if err != nil {
		return dto_response.LoginResponse{}, myerror.ProcessingError(err)
	}
	if record.Email == "" || !record.EmailVerified {
		return dto_response.LoginResponse{}, myerror.InvalidToken()
	}

	user, err := s.userRepository.GetByEmail(ctx, nil, record.Email)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// Created unverified so a failed membership grant is retried below on the next login.
		user, err = s.userRepository.Create(ctx, nil, entity.User{
			Fullname:    record.DisplayName,
			Email:       record.Email,
			PhoneNumber: record.PhoneNumber,
			Role:        entity.RoleUser,
		})
	}
	if err != nil {
		return dto_response.LoginResponse{}, myerror.DatabaseError(err)
	}

	if !user.IsVerified {
		// Google has confirmed the address. Any password set before that came from
		// someone who never proved they own it, so replace it with one nobody knows;
		// the owner can set a password through forgot-password.
		password, err := utils.HashPassword(uuid.NewString())
		if err != nil {
			return dto_response.LoginResponse{}, myerror.ProcessingError(err)
		}
		if err := s.grantStandardMembership(ctx, user.ID); err != nil {
			return dto_response.LoginResponse{}, err
		}
		user.Password = password
		user.IsVerified = true
		if user, err = s.userRepository.Update(ctx, nil, user); err != nil {
			return dto_response.LoginResponse{}, myerror.DatabaseError(err)
		}
	}

	sessionID := uuid.NewString()
	accessToken, err := myjwt.GenerateToken(map[string]string{
		"user_id":          user.ID.String(),
		"email":            user.Email,
		"role":             string(user.Role),
		myjwt.ClaimPurpose: myjwt.PurposeAccess,
		myjwt.ClaimSession: sessionID,
	}, SessionDuration)
	if err != nil {
		return dto_response.LoginResponse{}, err
	}

	token, err := utils.RandomData(32)
	if err != nil {
		return dto_response.LoginResponse{}, myerror.ProcessingError(err)
	}
	session, err := s.sessionRepository.Create(ctx, nil, entity.SessionToken{
		ID:           sessionID,
		UserID:       user.ID.String(),
		Token:        token,
		ExpiresAt:    time.Now().Add(SessionDuration),
		IsActive:     true,
		AuthProvider: authToken.Firebase.SignInProvider,
	})
	if err != nil {
		return dto_response.LoginResponse{}, myerror.DatabaseError(err)
	}

	return dto_response.LoginResponse{AccessToken: accessToken, RefreshToken: session.Token, Role: string(user.Role)}, nil
}
