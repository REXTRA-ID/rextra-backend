package service

import (
	"context"
	"errors"
	"strings"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"
)

const (
	minTypedAge = 5   // younger is a typo
	maxTypedAge = 100 // older is a typo
)

// parseBirthDate returns nil for an empty value: older clients send none. It
// does not apply the age limit, which is User.AgeAccess.
func parseBirthDate(value string, now time.Time) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	born, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return nil, errors.New("birth_date: must be YYYY-MM-DD")
	}
	today := entity.Today(now)
	if born.After(today.AddDate(-minTypedAge, 0, 0)) || born.Before(today.AddDate(-maxTypedAge, 0, 0)) {
		return nil, errors.New("birth_date: age must be 5 to 100")
	}
	return &born, nil
}

// SetBirthDate saves the birth date once. It decides who may use REXTRA, so a
// user cannot move it later; support corrects a wrong date. A date under 18 is
// saved too: refusing it would only invite a second try with an older one.
func (s *authService) SetBirthDate(ctx context.Context, userId string, req dto_request.SetBirthDateRequest) (dto_response.GetMe, error) {
	born, err := parseBirthDate(req.BirthDate, time.Now())
	if err != nil {
		return dto_response.GetMe{}, myerror.InvalidRequest(err)
	}
	if born == nil {
		return dto_response.GetMe{}, myerror.InvalidRequest(errors.New("birth_date: required"))
	}
	user, err := s.userRepository.GetById(ctx, nil, userId)
	if err != nil {
		return dto_response.GetMe{}, err
	}
	if user.BirthDate != nil {
		// The same date again is a retry after a lost answer.
		if user.BirthDate.Format(time.DateOnly) != born.Format(time.DateOnly) {
			return dto_response.GetMe{}, myerror.RecordAlreadyExist("birth date")
		}
		return meOf(user), nil
	}
	user.BirthDate = born
	if user, err = s.userRepository.Update(ctx, nil, user); err != nil {
		return dto_response.GetMe{}, err
	}
	return meOf(user), nil
}
