package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/modules/cv"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxSteps     = 60
	maxStepRunes = 120

	SkillShown   = "shown"   // a portfolio activity names or tags it
	SkillClaimed = "claimed" // the user says so, without proof yet
	SkillMissing = "missing"
)

type (
	ProfessionOption struct {
		Name   string   `json:"name"`
		Skills []string `json:"skills"`
	}

	SkillState struct {
		Name     string `json:"name"`
		Priority string `json:"priority"`
		Status   string `json:"status"`
		Evidence string `json:"evidence"` // the user's own sentence, empty for a tag
		Activity string `json:"activity"`
	}

	// Target is one target position. Profession is empty when Kamus Karier
	// does not know it, so there is nothing to compare with.
	Target struct {
		Position   string       `json:"position"`
		Profession string       `json:"profession"`
		Skills     []SkillState `json:"skills"`
	}

	Step struct {
		ID          string     `json:"id"`
		Title       string     `json:"title"`
		Skill       string     `json:"skill"`
		TargetMonth string     `json:"target_month"`
		DoneAt      *time.Time `json:"done_at"`
		Late        bool       `json:"late"`
	}

	StepRequest struct {
		Title       string `json:"title"`
		TargetMonth string `json:"target_month"`
		Done        bool   `json:"done"`
	}

	Roadmap struct {
		Targets []Target `json:"targets"`
		Basis   string   `json:"basis"`   // semester, kelas or waktu
		Earlier []Step   `json:"earlier"` // before the first period
		Periods []Period `json:"periods"`
		Total   int      `json:"total"`
		Done    int      `json:"done"`
		Late    int      `json:"late"`
	}

	professionSkill struct {
		ProfessionID int64
		Name         string
		Priority     string
	}
)

// skillsOf lists the skills and tools of professions, required ones first.
// Without ids it lists them for every profession.
func skillsOf(db *gorm.DB, ids ...int64) ([]professionSkill, error) {
	var rows []professionSkill
	q := db.Table(`(SELECT r.profession_id, s.name, r.priority FROM profession_skill_rels r JOIN skills s ON s.id = r.skill_id
		UNION SELECT r.profession_id, t.name, CASE r.usage_type WHEN 'wajib' THEN 'wajib' ELSE 'dianjurkan' END
			FROM profession_tool_rels r JOIN tools t ON t.id = r.tool_id) k`)
	if len(ids) > 0 {
		q = q.Where("profession_id IN ?", ids)
	}
	err := q.Order("profession_id, priority DESC, name").Scan(&rows).Error
	return rows, err
}

func (s *careerPlanService) Options(ctx context.Context) ([]ProfessionOption, error) {
	db := s.db.WithContext(ctx)
	var professions []entity.Profession
	if err := db.Select("id", "name").Order("name").Find(&professions).Error; err != nil {
		return nil, myerror.DatabaseError(err)
	}
	rows, err := skillsOf(db)
	if err != nil {
		return nil, myerror.DatabaseError(err)
	}
	skills := map[int64][]string{}
	for _, r := range rows {
		skills[r.ProfessionID] = append(skills[r.ProfessionID], r.Name)
	}
	out := make([]ProfessionOption, 0, len(professions))
	for _, p := range professions {
		list := skills[p.ID]
		if list == nil {
			list = []string{}
		}
		out = append(out, ProfessionOption{Name: p.Name, Skills: list})
	}
	return out, nil
}

// targets compares the plan with Kamus Karier. A skill counts as shown only
// when an activity names or tags it; the plan's own list and finished steps are the
// user's claim.
func targets(db *gorm.DB, plan entity.CareerPlan, steps []entity.CareerPlanStep) ([]Target, error) {
	var activities []entity.PortfolioActivity
	if err := db.Where("user_id = ?", plan.UserID).Order("start_date DESC").Find(&activities).Error; err != nil {
		return nil, err
	}
	claimed := map[string]bool{}
	for _, v := range fromJSON(plan.Skills) {
		claimed[strings.ToLower(v)] = true
	}
	for _, st := range steps {
		if st.Skill != "" && st.DoneAt != nil {
			claimed[strings.ToLower(st.Skill)] = true
		}
	}
	out := []Target{}
	for _, position := range fromJSON(plan.TargetPositions) {
		id, name, err := cv.FindProfession(db, position)
		if err != nil {
			return nil, err
		}
		t := Target{Position: position, Profession: name, Skills: []SkillState{}}
		if name != "" {
			rows, err := skillsOf(db, id)
			if err != nil {
				return nil, err
			}
			for _, r := range rows {
				t.Skills = append(t.Skills, state(r, claimed, activities))
			}
		}
		out = append(out, t)
	}
	return out, nil
}

func state(r professionSkill, claimed map[string]bool, activities []entity.PortfolioActivity) SkillState {
	st := SkillState{Name: r.Name, Priority: r.Priority, Status: SkillMissing}
	for _, a := range activities {
		evidence, shown := cv.ActivitySkill(a, r.Name)
		// A sentence says more than a tag, so it wins over an earlier tag.
		if shown && (st.Status != SkillShown || evidence != "") {
			st.Status, st.Evidence, st.Activity = SkillShown, evidence, a.Name
		}
		if evidence != "" {
			return st
		}
	}
	if st.Status == SkillShown {
		return st
	}
	if claimed[strings.ToLower(r.Name)] {
		st.Status = SkillClaimed
	}
	return st
}

func (s *careerPlanService) toStep(e entity.CareerPlanStep) Step {
	return Step{ID: e.ID.String(), Title: e.Title, Skill: e.Skill, TargetMonth: e.TargetMonth.Format(monthLayout), DoneAt: e.DoneAt,
		Late: e.DoneAt == nil && e.TargetMonth.Before(firstOfMonth(s.now()))}
}

func ongoingStudy(db *gorm.DB, uid uuid.UUID) (*entity.UserEducation, error) {
	var e entity.UserEducation
	err := db.Where("user_id = ? AND status = ?", uid, entity.EducationOngoing).Take(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &e, err
}

func (s *careerPlanService) build(db *gorm.DB, plan entity.CareerPlan) (Roadmap, error) {
	out := Roadmap{Earlier: []Step{}}
	var steps []entity.CareerPlanStep
	if err := db.Where("plan_id = ?", plan.ID).Order("target_month, created_at, title").Find(&steps).Error; err != nil {
		return out, err
	}
	study, err := ongoingStudy(db, plan.UserID)
	if err != nil {
		return out, err
	}
	if out.Targets, err = targets(db, plan, steps); err != nil {
		return out, err
	}
	out.Basis, out.Periods = periods(study, plan.GoalTerm, s.now())
	for _, e := range steps {
		st := s.toStep(e)
		out.Total++
		if st.DoneAt != nil {
			out.Done++
		}
		if st.Late {
			out.Late++
		}
		at := -1
		for i, p := range out.Periods {
			if !e.TargetMonth.Before(p.start) {
				at = i
			}
		}
		if at < 0 {
			out.Earlier = append(out.Earlier, st)
		} else {
			out.Periods[at].Steps = append(out.Periods[at].Steps, st)
		}
	}
	return out, nil
}

func (s *careerPlanService) Roadmap(ctx context.Context, userID, id string) (Roadmap, error) {
	plan, err := s.find(ctx, userID, id)
	if err != nil {
		return Roadmap{}, err
	}
	out, err := s.build(s.db.WithContext(ctx), plan)
	return out, dbError(err)
}

func dbError(err error) error {
	var known myerror.Error
	if err == nil || errors.As(err, &known) {
		return err
	}
	return myerror.DatabaseError(err)
}

// withPlan locks the plan, so two taps cannot both add the same steps.
func (s *careerPlanService) withPlan(ctx context.Context, userID, id string, fn func(tx *gorm.DB, plan entity.CareerPlan) error) error {
	found, err := s.find(ctx, userID, id)
	if err != nil {
		return err
	}
	return dbError(s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var plan entity.CareerPlan
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&plan, "id = ?", found.ID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return myerror.RecordNotFound("career plan")
		}
		if err != nil {
			return err
		}
		return fn(tx, plan)
	}))
}

// SuggestSteps spreads the skills that are still missing over the periods
// before graduation, one step per skill, and returns how many it added.
func (s *careerPlanService) SuggestSteps(ctx context.Context, userID, id string) (int, error) {
	created := 0
	err := s.withPlan(ctx, userID, id, func(tx *gorm.DB, plan entity.CareerPlan) error {
		road, err := s.build(tx, plan)
		if err != nil {
			return err
		}
		planned := map[string]bool{}
		for _, list := range append([]Period{{Steps: road.Earlier}}, road.Periods...) {
			for _, st := range list.Steps {
				planned[strings.ToLower(st.Skill)] = true
			}
		}
		missing := []string{}
		for _, t := range road.Targets {
			for _, sk := range t.Skills {
				if key := strings.ToLower(sk.Name); sk.Status == SkillMissing && !planned[key] {
					planned[key] = true
					missing = append(missing, sk.Name)
				}
			}
		}
		now := firstOfMonth(s.now())
		var ends []time.Time
		for _, p := range road.Periods {
			if !p.end.IsZero() && !p.end.Before(now) {
				ends = append(ends, p.end)
			}
		}
		if len(ends) == 0 {
			ends = []time.Time{now.AddDate(0, 5, 0)}
		}
		if room := maxSteps - road.Total; len(missing) > room {
			missing = missing[:max(room, 0)]
		}
		rows := make([]entity.CareerPlanStep, 0, len(missing))
		for i, name := range missing {
			rows = append(rows, entity.CareerPlanStep{PlanID: plan.ID, UserID: plan.UserID, Title: "Pelajari " + name, Skill: name,
				TargetMonth: ends[i*len(ends)/len(missing)]})
		}
		created = len(rows)
		if created == 0 {
			return nil
		}
		return tx.Create(&rows).Error
	})
	if err != nil {
		return 0, err
	}
	return created, nil
}

// fillStep writes the request onto e.
func (s *careerPlanService) fillStep(e *entity.CareerPlanStep, req StepRequest) error {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return invalid("langkah wajib diisi")
	}
	if utf8.RuneCountInString(title) > maxStepRunes {
		return invalid("langkah maksimal %d karakter", maxStepRunes)
	}
	target, err := time.Parse(monthLayout, req.TargetMonth)
	if err != nil || target.Year() < 2000 || target.Year() > 2100 {
		return invalid("target bulan harus berformat YYYY-MM")
	}
	e.Title, e.TargetMonth = title, target
	switch {
	case !req.Done:
		e.DoneAt = nil
	case e.DoneAt == nil:
		now := s.now().UTC()
		e.DoneAt = &now
	}
	return nil
}

func (s *careerPlanService) AddStep(ctx context.Context, userID, id string, req StepRequest) (Step, error) {
	var out Step
	err := s.withPlan(ctx, userID, id, func(tx *gorm.DB, plan entity.CareerPlan) error {
		e := entity.CareerPlanStep{PlanID: plan.ID, UserID: plan.UserID}
		if err := s.fillStep(&e, req); err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&entity.CareerPlanStep{}).Where("plan_id = ?", plan.ID).Count(&n).Error; err != nil {
			return err
		}
		if n >= maxSteps {
			return invalid("langkah maksimal %d per rencana", maxSteps)
		}
		if err := tx.Create(&e).Error; err != nil {
			return err
		}
		out = s.toStep(e)
		return nil
	})
	return out, err
}

func findStep(tx *gorm.DB, plan entity.CareerPlan, stepID string) (entity.CareerPlanStep, error) {
	var e entity.CareerPlanStep
	sid, err := uuid.Parse(stepID)
	if err != nil {
		return e, myerror.RecordNotFound("step")
	}
	err = tx.Where("id = ? AND plan_id = ?", sid, plan.ID).Take(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return e, myerror.RecordNotFound("step")
	}
	return e, err
}

func (s *careerPlanService) UpdateStep(ctx context.Context, userID, id, stepID string, req StepRequest) (Step, error) {
	var out Step
	err := s.withPlan(ctx, userID, id, func(tx *gorm.DB, plan entity.CareerPlan) error {
		e, err := findStep(tx, plan, stepID)
		if err != nil {
			return err
		}
		if err := s.fillStep(&e, req); err != nil {
			return err
		}
		out = s.toStep(e)
		return tx.Save(&e).Error
	})
	return out, err
}

func (s *careerPlanService) DeleteStep(ctx context.Context, userID, id, stepID string) error {
	return s.withPlan(ctx, userID, id, func(tx *gorm.DB, plan entity.CareerPlan) error {
		e, err := findStep(tx, plan, stepID)
		if err != nil {
			return err
		}
		return tx.Delete(&e).Error
	})
}

// Gaps compares every target position of the user's plans with their
// portfolio, each position once and the newest plan first. hasPlan tells an
// empty result apart from having no plan at all.
func Gaps(db *gorm.DB, userID uuid.UUID) (out []Target, hasPlan bool, err error) {
	var plans []entity.CareerPlan
	if err := db.Where("user_id = ?", userID).Order("updated_at DESC").Find(&plans).Error; err != nil {
		return nil, false, err
	}
	seen := map[string]bool{}
	for _, plan := range plans {
		list, err := targets(db, plan, nil)
		if err != nil {
			return nil, false, err
		}
		for _, t := range list {
			if key := strings.ToLower(t.Position); !seen[key] {
				seen[key] = true
				out = append(out, t)
			}
		}
	}
	return out, len(plans) > 0, nil
}

// NeededSkills maps each skill (lower case) that the user's plans call for to
// the target positions that need it.
func NeededSkills(db *gorm.DB, userID uuid.UUID) (map[string][]string, error) {
	var plans []entity.CareerPlan
	if err := db.Where("user_id = ?", userID).Order("updated_at DESC").Find(&plans).Error; err != nil {
		return nil, err
	}
	out, seen := map[string][]string{}, map[string]bool{}
	for _, plan := range plans {
		for _, position := range fromJSON(plan.TargetPositions) {
			if key := strings.ToLower(position); seen[key] {
				continue
			} else {
				seen[key] = true
			}
			id, name, err := cv.FindProfession(db, position)
			if err != nil {
				return nil, err
			}
			if name == "" {
				continue
			}
			rows, err := skillsOf(db, id)
			if err != nil {
				return nil, err
			}
			for _, r := range rows {
				key := strings.ToLower(r.Name)
				out[key] = append(out[key], position)
			}
		}
	}
	return out, nil
}
