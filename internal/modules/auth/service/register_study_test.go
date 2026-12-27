package service

import (
	"strings"
	"testing"

	dto_request "rextra-backend/internal/dto/request"
)

func intPtr(v int) *int { return &v }

func TestRegisterUserCarriesStudyInfo(t *testing.T) {
	u, err := registerUser(dto_request.RegisterRequest{
		Fullname: "Budi", Email: "b@x.id", PhoneNumber: "0812",
		Institution: "  Universitas Gadjah Mada ", Semester: intPtr(3),
	}, "hash")
	if err != nil {
		t.Fatal(err)
	}
	if u.Institution != "Universitas Gadjah Mada" {
		t.Fatalf("institution = %q", u.Institution)
	}
	if u.Semester == nil || *u.Semester != 3 {
		t.Fatalf("semester = %v", u.Semester)
	}
	if u.Password != "hash" {
		t.Fatal("password hash not set")
	}
}

func TestRegisterUserWithoutStudyInfoStaysEmpty(t *testing.T) {
	u, err := registerUser(dto_request.RegisterRequest{Fullname: "Budi", Email: "b@x.id"}, "hash")
	if err != nil {
		t.Fatal(err)
	}
	if u.Institution != "" || u.Semester != nil {
		t.Fatalf("got institution=%q semester=%v", u.Institution, u.Semester)
	}
}

func TestRegisterUserRejectsBadStudyInfo(t *testing.T) {
	for name, req := range map[string]dto_request.RegisterRequest{
		"semester 0":       {Semester: intPtr(0)},
		"semester 15":      {Semester: intPtr(15)},
		"institution long": {Institution: strings.Repeat("a", 151)},
	} {
		if _, err := registerUser(req, "hash"); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}
