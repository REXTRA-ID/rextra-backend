package service

import (
	"context"
	"testing"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/entity"

	"github.com/gin-gonic/gin/binding"
)

func TestAIConsentCanBeGivenAndWithdrawn(t *testing.T) {
	born := time.Date(2000, 1, 31, 0, 0, 0, 0, time.UTC)
	s, users, id := studyService(entity.User{Password: "hash", BirthDate: &born})
	set := func(agree bool) string {
		t.Helper()
		me, err := s.SetAIConsent(context.Background(), id, dto_request.SetAIConsentRequest{Agree: &agree})
		if err != nil {
			t.Fatal(err)
		}
		return me.PersonalInfo.AIAccess
	}
	if got := set(true); got != "allowed" || users[id].AIConsentAt == nil {
		t.Fatalf("agree: %s", got)
	}
	first := *users[id].AIConsentAt
	if set(true); !users[id].AIConsentAt.Equal(first) {
		t.Error("agreeing again must keep the first time")
	}
	for range 2 {
		if got := set(false); got != "consent_required" || users[id].AIConsentAt != nil {
			t.Fatalf("withdraw: %s", got)
		}
	}
	if got := set(true); got != "allowed" || users[id].Password != "hash" {
		t.Fatalf("agree after withdrawing: %s", got)
	}
}

func TestAIConsentIsNotAskedFromMinors(t *testing.T) {
	young := time.Now().AddDate(-17, 0, 0)
	yes, no := true, false
	for name, born := range map[string]*time.Time{"unknown age": nil, "minor": &young} {
		s, users, id := studyService(entity.User{BirthDate: born})
		if _, err := s.SetAIConsent(context.Background(), id, dto_request.SetAIConsentRequest{Agree: &yes}); err == nil || users[id].AIConsentAt != nil {
			t.Errorf("%s: agreeing must be refused", name)
		}
		if _, err := s.SetAIConsent(context.Background(), id, dto_request.SetAIConsentRequest{Agree: &no}); err != nil {
			t.Errorf("%s: withdrawing always works: %v", name, err)
		}
	}
}

// A plain bool with "required" would refuse false, so nobody could withdraw.
func TestAIConsentBody(t *testing.T) {
	for body, ok := range map[string]bool{`{"agree":true}`: true, `{"agree":false}`: true, `{}`: false, `{"agree":null}`: false} {
		var req dto_request.SetAIConsentRequest
		if err := binding.JSON.BindBody([]byte(body), &req); (err == nil) != ok {
			t.Errorf("%s: %v", body, err)
		}
	}
}
