package service

import (
	"context"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"
)

// SetAIConsent records or withdraws the user's consent to sending their
// answers and texts to the AI provider. Withdrawing always works.
func (s *authService) SetAIConsent(ctx context.Context, userId string, req dto_request.SetAIConsentRequest) (dto_response.GetMe, error) {
	user, err := s.userRepository.GetById(ctx, nil, userId)
	if err != nil {
		return dto_response.GetMe{}, err
	}
	agree, now := *req.Agree, time.Now()
	if agree {
		switch user.AgeAccess(now) {
		case entity.AIBirthDateRequired:
			return dto_response.GetMe{}, myerror.New("Isi tanggal lahirmu dulu untuk memakai fitur AI.", myerror.Error_RoleNotAllowed)
		case entity.AIAgeRestricted:
			return dto_response.GetMe{}, myerror.New("Fitur AI hanya untuk usia 18 tahun ke atas.", myerror.Error_RoleNotAllowed)
		}
	}
	if agree == (user.AIConsentAt != nil) {
		return meOf(user), nil
	}
	user.AIConsentAt = nil
	if agree {
		user.AIConsentAt = &now
	}
	if user, err = s.userRepository.Update(ctx, nil, user); err != nil {
		return dto_response.GetMe{}, err
	}
	return meOf(user), nil
}
