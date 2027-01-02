package service

import (
	"context"
	"errors"
	"testing"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"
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

// The real date is kept, so a second try with an older one changes nothing.
func TestAMinorCannotTryAnotherDate(t *testing.T) {
	s, users, id := studyService(entity.User{})
	set := func(years int) error {
		_, err := s.SetBirthDate(context.Background(), id, dto_request.SetBirthDateRequest{
			BirthDate: time.Now().AddDate(-years, 0, -1).Format(time.DateOnly)})
		return err
	}
	if err := set(16); err != nil {
		t.Fatal(err)
	}
	err := set(20)
	u := users[id]
	if got := u.AgeAccess(time.Now()); err == nil || got != entity.AIAgeRestricted {
		t.Fatalf("still restricted expected, got %v, error %v", got, err)
	}
}

func TestBirthDateOfASmallChildIsATypo(t *testing.T) {
	now := time.Date(2027, 1, 2, 5, 0, 0, 0, time.UTC)
	if _, err := parseBirthDate("2022-01-02", now); err != nil {
		t.Errorf("5 today: %v", err)
	}
	if _, err := parseBirthDate("2022-01-03", now); err == nil {
		t.Error("4 years old must be refused")
	}
}

func TestRegisterIsForAdults(t *testing.T) {
	// A day's margin keeps the test right around midnight.
	minor := time.Now().AddDate(-18, 0, 2).Format(time.DateOnly)
	_, err := registerUser(dto_request.RegisterRequest{BirthDate: minor}, "h")
	var e myerror.Error
	if !errors.As(err, &e) || e.ErrorCode != myerror.Error_AgeRestricted || e.StatusCode != 403 {
		t.Fatalf("%+v", err)
	}
	adult := time.Now().AddDate(-18, 0, -2).Format(time.DateOnly)
	if _, err := registerUser(dto_request.RegisterRequest{BirthDate: adult}, "h"); err != nil {
		t.Fatal(err)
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
