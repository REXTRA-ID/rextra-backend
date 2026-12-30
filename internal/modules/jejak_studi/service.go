// Package jejak_studi keeps a user's formal education: what they study now,
// what they finished, and what they plan. It feeds the CV and career planning.
package jejak_studi

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxRecords = 30

// List is the whole Jejak Studi of a user, newest first.
type List struct {
	Ongoing   *Record  `json:"ongoing"`
	Completed []Record `json:"completed"`
	Planned   []Record `json:"planned"`
}

// Import results. Only invalid and conflict mean the phone still holds
// something the server does not.
const (
	Imported       = "imported"
	ImportExists   = "exists"
	ImportDeleted  = "deleted"
	ImportConflict = "conflict"
	ImportInvalid  = "invalid"
)

type ImportResult struct {
	ClientID string `json:"client_id"`
	Result   string `json:"result"`
	Message  string `json:"message,omitempty"`
}

type Service struct{ db *gorm.DB }

func NewService(db *gorm.DB) *Service { return &Service{db: db} }

var (
	errOngoing = conflict("sudah ada pendidikan yang sedang ditempuh")
	errDeleted = conflict("data pendidikan ini sudah dihapus")
)

func conflict(detail string) error {
	e := myerror.RecordAlreadyExist("education record")
	e.Detail = detail
	return e
}

func dbError(err error) error {
	var known myerror.Error
	if err == nil || errors.As(err, &known) {
		return err
	}
	return myerror.DatabaseError(err)
}

// locked runs fn in a transaction that holds the user's row, so two saves from
// two devices cannot both pass the checks.
func (s *Service) locked(ctx context.Context, userID string, fn func(tx *gorm.DB, uid uuid.UUID) error) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return myerror.InvalidRequest(err)
	}
	return dbError(s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var u entity.User
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Take(&u, "id = ?", uid).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return myerror.RecordNotFound("user")
		}
		if err != nil {
			return err
		}
		return fn(tx, uid)
	}))
}

func (s *Service) List(ctx context.Context, userID string) (List, error) {
	out := List{Completed: []Record{}, Planned: []Record{}}
	var rows []entity.UserEducation
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Order("end_month DESC, created_at DESC").Find(&rows).Error; err != nil {
		return out, myerror.DatabaseError(err)
	}
	for _, e := range rows {
		r := toRecord(e)
		switch e.Status {
		case entity.EducationOngoing:
			out.Ongoing = &r
		case entity.EducationCompleted:
			out.Completed = append(out.Completed, r)
		default:
			out.Planned = append(out.Planned, r)
		}
	}
	return out, nil
}

func hasOngoing(tx *gorm.DB, uid uuid.UUID) (bool, error) {
	var n int64
	err := tx.Model(&entity.UserEducation{}).Where("user_id = ? AND status = ?", uid, entity.EducationOngoing).Count(&n).Error
	return n > 0, err
}

func byClientID(tx *gorm.DB, uid uuid.UUID, clientID string) (*entity.UserEducation, error) {
	if clientID == "" {
		return nil, nil
	}
	var e entity.UserEducation
	err := tx.Where("user_id = ? AND client_id = ?", uid, clientID).Take(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &e, err
}

func wasDeleted(tx *gorm.DB, uid uuid.UUID, clientID string) (bool, error) {
	if clientID == "" {
		return false, nil
	}
	var n int64
	err := tx.Model(&entity.EducationLog{}).
		Where("user_id = ? AND client_id = ? AND event = ?", uid, clientID, entity.EducationEventDeleted).Count(&n).Error
	return n > 0, err
}

func writeLog(tx *gorm.DB, event string, before *entity.UserEducation, after entity.UserEducation) error {
	l := entity.EducationLog{UserID: after.UserID, EducationID: after.ID, ClientID: after.ClientID, Event: event,
		ToStatus: after.Status, ToPeriod: period(after)}
	if before != nil {
		l.FromStatus, l.FromPeriod = before.Status, period(*before)
	}
	if event == entity.EducationEventDeleted {
		l.ToStatus, l.ToPeriod = "", nil
	}
	return tx.Create(&l).Error
}

// add saves a new record inside a locked transaction.
func add(tx *gorm.DB, uid uuid.UUID, r Record, event string) (entity.UserEducation, error) {
	e := entity.UserEducation{UserID: uid, ClientID: r.ClientID}
	if utf8.RuneCountInString(r.ClientID) > maxClientID {
		return e, invalid("client_id terlalu panjang")
	}
	if err := fill(&e, r); err != nil {
		return e, err
	}
	if e.Status == entity.EducationOngoing {
		if busy, err := hasOngoing(tx, uid); err != nil {
			return e, err
		} else if busy {
			return e, errOngoing
		}
	}
	var n int64
	if err := tx.Model(&entity.UserEducation{}).Where("user_id = ?", uid).Count(&n).Error; err != nil {
		return e, err
	}
	if n >= maxRecords {
		return e, invalid("data pendidikan maksimal %d", maxRecords)
	}
	if err := tx.Create(&e).Error; err != nil {
		return e, err
	}
	return e, writeLog(tx, event, nil, e)
}

// Create saves a record once per client_id: a retry returns the saved one.
func (s *Service) Create(ctx context.Context, userID string, r Record) (Record, error) {
	var out Record
	r.ClientID = strings.TrimSpace(r.ClientID)
	err := s.locked(ctx, userID, func(tx *gorm.DB, uid uuid.UUID) error {
		old, err := byClientID(tx, uid, r.ClientID)
		if err != nil {
			return err
		}
		if old != nil {
			out = toRecord(*old)
			return nil
		}
		if gone, err := wasDeleted(tx, uid, r.ClientID); err != nil {
			return err
		} else if gone {
			return errDeleted
		}
		e, err := add(tx, uid, r, entity.EducationEventCreated)
		if err != nil {
			return err
		}
		out = toRecord(e)
		return syncProfile(tx, e)
	})
	return out, err
}

// change loads one record of the user, lets fn rewrite it, saves and logs it.
func (s *Service) change(ctx context.Context, userID, id string, fn func(tx *gorm.DB, e *entity.UserEducation) error) (Record, error) {
	var out Record
	err := s.locked(ctx, userID, func(tx *gorm.DB, uid uuid.UUID) error {
		e, err := find(tx, uid, id)
		if err != nil {
			return err
		}
		before := e
		if err := fn(tx, &e); err != nil {
			return err
		}
		event := ""
		if before.Status != e.Status {
			event = entity.EducationEventStatus
		} else if !samePeriod(period(before), period(e)) {
			event = entity.EducationEventPeriod
		}
		if event != "" {
			now := time.Now().UTC()
			e.LastTransitionAt = &now
		}
		if err := tx.Save(&e).Error; err != nil {
			return err
		}
		out = toRecord(e)
		if err := syncProfile(tx, e); err != nil || event == "" {
			return err
		}
		return writeLog(tx, event, &before, e)
	})
	return out, err
}

func find(tx *gorm.DB, uid uuid.UUID, id string) (entity.UserEducation, error) {
	var e entity.UserEducation
	eid, err := uuid.Parse(id)
	if err != nil {
		return e, myerror.RecordNotFound("education record")
	}
	err = tx.Where("id = ? AND user_id = ?", eid, uid).Take(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return e, myerror.RecordNotFound("education record")
	}
	return e, err
}

// Update edits a record without moving it to another status.
func (s *Service) Update(ctx context.Context, userID, id string, r Record) (Record, error) {
	return s.change(ctx, userID, id, func(_ *gorm.DB, e *entity.UserEducation) error {
		if r.Status != e.Status {
			return invalid("status tidak bisa diubah lewat edit")
		}
		return fill(e, r)
	})
}

// Complete turns the ongoing record into a finished one with its final data.
func (s *Service) Complete(ctx context.Context, userID, id string, r Record) (Record, error) {
	r.Status = entity.EducationCompleted
	return s.change(ctx, userID, id, func(_ *gorm.DB, e *entity.UserEducation) error {
		if e.Status != entity.EducationOngoing {
			return conflict("hanya pendidikan yang sedang ditempuh yang bisa diselesaikan")
		}
		return fill(e, r)
	})
}

// Start turns a plan into the ongoing record.
func (s *Service) Start(ctx context.Context, userID, id string, r Record) (Record, error) {
	r.Status = entity.EducationOngoing
	return s.change(ctx, userID, id, func(tx *gorm.DB, e *entity.UserEducation) error {
		if e.Status != entity.EducationPlanned {
			return conflict("hanya rencana pendidikan yang bisa dimulai")
		}
		if busy, err := hasOngoing(tx, e.UserID); err != nil {
			return err
		} else if busy {
			return errOngoing
		}
		return fill(e, r)
	})
}

func (s *Service) Delete(ctx context.Context, userID, id string) error {
	return s.locked(ctx, userID, func(tx *gorm.DB, uid uuid.UUID) error {
		e, err := find(tx, uid, id)
		if err != nil {
			return err
		}
		if err := tx.Delete(&e).Error; err != nil {
			return err
		}
		return writeLog(tx, entity.EducationEventDeleted, &e, e)
	})
}

// Import takes the records an older app version kept on the phone. Each record
// gets its own result, so one bad record does not hold back the rest, and the
// same batch can be sent again.
func (s *Service) Import(ctx context.Context, userID string, in []Record) ([]ImportResult, error) {
	if len(in) > maxRecords {
		return nil, invalid("data pendidikan maksimal %d", maxRecords)
	}
	var out []ImportResult
	err := s.locked(ctx, userID, func(tx *gorm.DB, uid uuid.UUID) error {
		out = make([]ImportResult, 0, len(in))
		for _, r := range in {
			r.ClientID = strings.TrimSpace(r.ClientID)
			res, err := importOne(tx, uid, r)
			if err != nil {
				return err
			}
			out = append(out, res)
		}
		return nil
	})
	return out, err
}

func importOne(tx *gorm.DB, uid uuid.UUID, r Record) (ImportResult, error) {
	res := ImportResult{ClientID: r.ClientID}
	if r.ClientID == "" {
		res.Result, res.Message = ImportInvalid, "client_id wajib diisi"
		return res, nil
	}
	if old, err := byClientID(tx, uid, r.ClientID); err != nil {
		return res, err
	} else if old != nil {
		res.Result = ImportExists
		return res, nil
	}
	if gone, err := wasDeleted(tx, uid, r.ClientID); err != nil {
		return res, err
	} else if gone {
		res.Result = ImportDeleted
		return res, nil
	}
	_, err := add(tx, uid, r, entity.EducationEventImport)
	var known myerror.Error
	switch {
	case err == nil:
		res.Result = Imported
	case errors.As(err, &known) && known.ErrorCode == myerror.Error_RecordAlreadyExist:
		res.Result, res.Message = ImportConflict, known.Detail
	case errors.As(err, &known):
		res.Result, res.Message = ImportInvalid, known.Detail
	default:
		return res, err
	}
	return res, nil
}
