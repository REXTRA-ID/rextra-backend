package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"
)

// UpdateStudy replaces the user's study profile and returns the new profile.
func (s *authService) UpdateStudy(ctx context.Context, userId string, req dto_request.UpdateStudyRequest) (dto_response.GetMe, error) {
	req.Institution = strings.TrimSpace(req.Institution)
	req.Major = strings.TrimSpace(req.Major)
	if err := checkStudy(req); err != nil {
		return dto_response.GetMe{}, myerror.InvalidRequest(err)
	}
	user, err := s.userRepository.GetById(ctx, nil, userId)
	if err != nil {
		return dto_response.GetMe{}, err
	}
	user.StudyStatus, user.SchoolType = req.StudyStatus, req.SchoolType
	user.Institution, user.Major = req.Institution, req.Major
	user.Semester, user.Grade = req.Semester, req.Grade
	user, err = s.userRepository.Update(ctx, nil, user)
	if err != nil {
		return dto_response.GetMe{}, err
	}
	return meOf(user), nil
}

func checkStudy(req dto_request.UpdateStudyRequest) error {
	if req.Institution == "" {
		return errors.New("institution: required")
	}
	if utf8.RuneCountInString(req.Institution) > 150 {
		return errors.New("institution: at most 150 characters")
	}
	switch req.StudyStatus {
	case entity.StudyStatusUniversity:
		if req.SchoolType != "" || req.Grade != nil || req.Major != "" {
			return errors.New("school_type, grade and major are only for siswa")
		}
		if req.Semester == nil || !validSemester(*req.Semester) {
			return errors.New("semester: must be between 1 and 14")
		}
	case entity.StudyStatusStudent:
		if req.Semester != nil {
			return errors.New("semester is only for mahasiswa")
		}
		// Some SMK programmes take four years.
		last := 12
		switch req.SchoolType {
		case entity.SchoolTypeSMA:
		case entity.SchoolTypeSMK:
			last = 13
		default:
			return errors.New("school_type: must be sma or smk")
		}
		if req.Grade == nil || *req.Grade < 10 || *req.Grade > last {
			return errors.New("grade: must be 10 to 12, or up to 13 for smk")
		}
		if req.Major == "" {
			return errors.New("major: required")
		}
		if utf8.RuneCountInString(req.Major) > 100 {
			return errors.New("major: at most 100 characters")
		}
	default:
		return errors.New("study_status: must be siswa or mahasiswa")
	}
	return nil
}

func validSemester(n int) bool { return n >= 1 && n <= 14 }

func meOf(user entity.User) dto_response.GetMe {
	born := ""
	if user.BirthDate != nil {
		born = user.BirthDate.Format(time.DateOnly)
	}
	return dto_response.GetMe{PersonalInfo: dto_response.PersonalInfo{
		ID:            user.ID.String(),
		Fullname:      user.Fullname,
		Email:         user.Email,
		PhoneNumber:   user.PhoneNumber,
		Role:          string(user.Role),
		Institution:   user.Institution,
		Semester:      user.Semester,
		StudyStatus:   user.StudyStatus,
		SchoolType:    user.SchoolType,
		Grade:         user.Grade,
		Major:         user.Major,
		StudyComplete: user.StudyComplete(),
		BirthDate:     born,
		AIAccess:      string(user.AIAccess(time.Now())),
	}}
}
