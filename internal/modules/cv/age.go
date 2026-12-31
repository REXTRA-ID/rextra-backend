package cv

import (
	"context"
	"net/http"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
)

// aiAllowed refuses, before anything is sent to the AI or paid, a user who is
// under 18, has not given a birth date or has not agreed to the use of AI.
func (s *Service) aiAllowed(ctx context.Context, userID uuid.UUID) error {
	var u entity.User
	if err := s.db.WithContext(ctx).Select("id", "birth_date", "ai_consent_at").Where("id = ?", userID).First(&u).Error; err != nil {
		return dbFailure(err)
	}
	switch access := u.AIAccess(s.now()); access {
	case entity.AIAllowed:
		return nil
	case entity.AIBirthDateRequired:
		return Failure{Status: http.StatusForbidden, Code: string(access),
			Message: "Isi tanggal lahirmu dulu untuk memakai fitur AI. Token tidak terpotong."}
	case entity.AIConsentRequired:
		return Failure{Status: http.StatusForbidden, Code: string(access),
			Message: "Setujui dulu pemakaian AI di Profil, bagian Fitur AI dan datamu. Token tidak terpotong."}
	default:
		return Failure{Status: http.StatusForbidden, Code: string(access),
			Message: "Fitur AI hanya untuk usia 18 tahun ke atas. Token tidak terpotong."}
	}
}
