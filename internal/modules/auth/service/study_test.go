package service

import (
	"context"
	"strings"
	"testing"

	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/entity"

	"github.com/google/uuid"
)

func studyService(u entity.User) (*authService, fakeUsers, string) {
	u.ID = uuid.New()
	users := fakeUsers{u.ID.String(): u}
	return &authService{userRepository: users}, users, u.ID.String()
}

func TestRegisterCarriesStudyStatus(t *testing.T) {
	u, err := registerUser(dto_request.RegisterRequest{Fullname: "Ani", StudyStatus: "siswa", Institution: "SMAN 1"}, "h")
	if err != nil {
		t.Fatal(err)
	}
	if u.StudyStatus != entity.StudyStatusStudent || u.Institution != "SMAN 1" {
		t.Fatalf("got %+v", u)
	}
	if _, err := registerUser(dto_request.RegisterRequest{StudyStatus: "guru"}, "h"); err == nil {
		t.Fatal("unknown status must be refused")
	}
	if _, err := registerUser(dto_request.RegisterRequest{StudyStatus: "siswa", Semester: intPtr(3)}, "h"); err == nil {
		t.Fatal("a school student has no semester")
	}
}

func TestUpdateStudyAcceptsEachKind(t *testing.T) {
	for name, req := range map[string]dto_request.UpdateStudyRequest{
		"mahasiswa":   {StudyStatus: "mahasiswa", Institution: " UGM ", Semester: intPtr(5)},
		"sma":         {StudyStatus: "siswa", SchoolType: "sma", Institution: "SMAN 1", Grade: intPtr(11), Major: " IPA "},
		"smk 4 tahun": {StudyStatus: "siswa", SchoolType: "smk", Institution: "SMKN 2", Grade: intPtr(13), Major: "TKJ"},
	} {
		s, users, id := studyService(entity.User{Email: "a@x.id", Password: "hash"})
		me, err := s.UpdateStudy(context.Background(), id, req)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		p := me.PersonalInfo
		if !p.StudyComplete || p.StudyStatus != req.StudyStatus || p.SchoolType != req.SchoolType ||
			p.Major != strings.TrimSpace(req.Major) || p.Institution != strings.TrimSpace(req.Institution) {
			t.Errorf("%s: %+v", name, p)
		}
		if users[id].Password != "hash" {
			t.Errorf("%s: other fields must survive", name)
		}
	}
}

func TestUpdateStudyRefusesIncompleteOrMixedData(t *testing.T) {
	long := strings.Repeat("a", 151)
	for name, req := range map[string]dto_request.UpdateStudyRequest{
		"no status":           {Institution: "UGM", Semester: intPtr(1)},
		"no institution":      {StudyStatus: "mahasiswa", Institution: " ", Semester: intPtr(1)},
		"long institution":    {StudyStatus: "mahasiswa", Institution: long, Semester: intPtr(1)},
		"no semester":         {StudyStatus: "mahasiswa", Institution: "UGM"},
		"semester 15":         {StudyStatus: "mahasiswa", Institution: "UGM", Semester: intPtr(15)},
		"mahasiswa + kelas":   {StudyStatus: "mahasiswa", Institution: "UGM", Semester: intPtr(1), Grade: intPtr(10)},
		"no school type":      {StudyStatus: "siswa", Institution: "X", Grade: intPtr(10), Major: "IPA"},
		"unknown school type": {StudyStatus: "siswa", SchoolType: "smp", Institution: "X", Grade: intPtr(10), Major: "IPA"},
		"no grade":            {StudyStatus: "siswa", SchoolType: "sma", Institution: "X", Major: "IPA"},
		"sma kelas 13":        {StudyStatus: "siswa", SchoolType: "sma", Institution: "X", Grade: intPtr(13), Major: "IPA"},
		"kelas 9":             {StudyStatus: "siswa", SchoolType: "smk", Institution: "X", Grade: intPtr(9), Major: "TKJ"},
		"no major":            {StudyStatus: "siswa", SchoolType: "smk", Institution: "X", Grade: intPtr(10), Major: " "},
		"long major":          {StudyStatus: "siswa", SchoolType: "smk", Institution: "X", Grade: intPtr(10), Major: long[:101]},
		"siswa + semester":    {StudyStatus: "siswa", SchoolType: "sma", Institution: "X", Grade: intPtr(10), Major: "IPA", Semester: intPtr(1)},
	} {
		s, users, id := studyService(entity.User{Institution: "lama"})
		if _, err := s.UpdateStudy(context.Background(), id, req); err == nil {
			t.Errorf("%s: expected an error", name)
		}
		if users[id].Institution != "lama" {
			t.Errorf("%s: refused data must not be saved", name)
		}
	}
}

// Moving from school to campus must not leave the old class behind.
func TestUpdateStudyClearsTheOtherKind(t *testing.T) {
	s, users, id := studyService(entity.User{StudyStatus: "siswa", SchoolType: "sma", Grade: intPtr(12), Major: "IPA"})
	if _, err := s.UpdateStudy(context.Background(), id, dto_request.UpdateStudyRequest{
		StudyStatus: "mahasiswa", Institution: "UI", Semester: intPtr(1)}); err != nil {
		t.Fatal(err)
	}
	if u := users[id]; u.SchoolType != "" || u.Grade != nil || u.Major != "" {
		t.Fatalf("left over: %+v", u)
	}
}

// Accounts from the old form have a semester but never said what they are.
func TestGetMeOldAccountIsNotComplete(t *testing.T) {
	s, _, id := studyService(entity.User{Institution: "UGM", Semester: intPtr(3)})
	me, err := s.GetMe(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if me.PersonalInfo.StudyComplete {
		t.Fatal("old account must be asked once")
	}
}
