package service

import (
	"context"
	"testing"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/entity"
)

func TestSetBirthDateOnce(t *testing.T) {
	s, users, id := studyService(entity.User{Email: "a@x.id", Password: "hash", Institution: "UGM"})
	set := func(v string) (string, string, error) {
		me, err := s.SetBirthDate(context.Background(), id, dto_request.SetBirthDateRequest{BirthDate: v})
		return me.PersonalInfo.BirthDate, me.PersonalInfo.AIAccess, err
	}
	if me, _ := s.GetMe(context.Background(), id); me.PersonalInfo.BirthDate != "" || me.PersonalInfo.AIAccess != "birth_date_required" {
		t.Fatalf("before: %+v", me.PersonalInfo)
	}
	for _, bad := range []string{"", "31-12-2000", "2001-02-30", time.Now().Format(time.DateOnly), "1900-01-01"} {
		if _, _, err := set(bad); err == nil || users[id].BirthDate != nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	for range 2 { // the second is a retry
		if d, access, err := set("2000-01-31"); err != nil || d != "2000-01-31" || access != "consent_required" {
			t.Fatalf("%q %q %v", d, access, err)
		}
	}
	if _, _, err := set("2001-01-31"); err == nil || users[id].BirthDate.Year() != 2000 {
		t.Fatal("a saved date must stay")
	}
	if users[id].Password != "hash" || users[id].Institution != "UGM" {
		t.Fatal("other fields must survive")
	}
	// Saving study data keeps the date.
	if _, err := s.UpdateStudy(context.Background(), id, dto_request.UpdateStudyRequest{StudyStatus: "mahasiswa", Institution: "UI", Semester: intPtr(3)}); err != nil || users[id].BirthDate == nil {
		t.Fatalf("study: %v, %v", err, users[id].BirthDate)
	}
}

func TestAMinorIsToldApart(t *testing.T) {
	s, _, id := studyService(entity.User{})
	born := time.Now().AddDate(-17, 0, 0).Format(time.DateOnly)
	me, err := s.SetBirthDate(context.Background(), id, dto_request.SetBirthDateRequest{BirthDate: born})
	if err != nil || me.PersonalInfo.AIAccess != "age_restricted" {
		t.Fatalf("%+v %v", me.PersonalInfo, err)
	}
}

func TestMinimumAgeIs13(t *testing.T) {
	now := time.Date(2027, 1, 2, 5, 0, 0, 0, time.UTC)
	if _, err := parseBirthDate("2014-01-02", now); err != nil {
		t.Errorf("13 today must be accepted: %v", err)
	}
	if _, err := parseBirthDate("2014-01-03", now); err == nil {
		t.Error("13 tomorrow must be refused")
	}
}

func TestRegisterCarriesBirthDate(t *testing.T) {
	u, err := registerUser(dto_request.RegisterRequest{BirthDate: "2005-03-04"}, "h")
	if err != nil || u.BirthDate == nil || u.BirthDate.Format(time.DateOnly) != "2005-03-04" {
		t.Fatalf("%+v %v", u.BirthDate, err)
	}
	if u, err := registerUser(dto_request.RegisterRequest{}, "h"); err != nil || u.BirthDate != nil {
		t.Fatalf("older clients send none: %v %v", u.BirthDate, err)
	}
	if _, err := registerUser(dto_request.RegisterRequest{BirthDate: "besok"}, "h"); err == nil {
		t.Fatal("a bad date must be refused")
	}
}
