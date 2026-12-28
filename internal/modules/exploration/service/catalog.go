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

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type option = dto_response.CatalogOption

// Label values from the RFS Eksplorasi table.
var (
	modeOptions = []option{{Value: "online", Label: "Daring"}, {Value: "offline", Label: "Luring"}, {Value: "hybrid", Label: "Hybrid"}}
	workOptions = []option{{Value: "on_site", Label: "WFO (On-site)"}, {Value: "remote", Label: "WFH (Remote)"},
		{Value: "hybrid", Label: "Hybrid"}, {Value: "flexible", Label: "Fleksibel/Belum ditentukan"}}
	costOptions = []option{{Value: "free", Label: "Gratis"}, {Value: "paid", Label: "Berbayar"}, {Value: "freemium", Label: "Freemium"}}
	payOptions  = []option{{Value: "paid", Label: "Berbayar"}, {Value: "stipend", Label: "Uang saku"},
		{Value: "volunteer", Label: "Sukarela"}, {Value: "unpaid", Label: "Tidak berbayar"}, {Value: "prize", Label: "Hadiah"}}
	durationOptions = []option{{Value: "1_4_weeks", Label: "1–4 Minggu"}, {Value: "1_3_months", Label: "1–3 Bulan"},
		{Value: "3_6_months", Label: "3–6 Bulan"}, {Value: "6_months_plus", Label: "6+ Bulan"}, {Value: "self_paced", Label: "Self-paced"}}

	labelTitles = map[string]string{"mode": "Mode Pelaksanaan", "work_scheme": "Skema Kerja", "city": "Lokasi",
		"compensation": "Kompensasi Program", "cost": "Biaya Program", "duration": "Durasi"}

	// Label group of each type. The RFS table names Kursus, Pelatihan,
	// Sertifikasi, Organisasi, Kompetisi and Magang; the other types follow
	// the closest group.
	typeLabelGroup = map[string]string{
		"Kursus": "learning", "Pelatihan": "learning", "Bootcamp": "learning", "Sertifikasi": "learning",
		"Organisasi": "campus", "Kepanitiaan": "campus", "Relawan": "campus", "Proyek": "campus",
		"Kompetisi": "competition",
		"Magang/KP": "placement", "Program Fresh Graduate": "placement",
	}
)

func pick(all []option, values ...string) []option {
	out := []option{}
	for _, v := range values {
		for _, o := range all {
			if o.Value == v {
				out = append(out, o)
			}
		}
	}
	return out
}

func lbl(key string, opts []option) dto_response.CatalogLabel {
	if opts == nil {
		opts = []option{}
	}
	return dto_response.CatalogLabel{Key: key, Title: labelTitles[key], Options: opts}
}

// labelsFor is the RFS row for one label group, in display order.
func labelsFor(group string) []dto_response.CatalogLabel {
	switch group {
	case "learning":
		return []dto_response.CatalogLabel{lbl("mode", modeOptions), lbl("cost", costOptions), lbl("city", nil), lbl("duration", durationOptions)}
	case "campus":
		return []dto_response.CatalogLabel{lbl("mode", modeOptions), lbl("city", nil),
			lbl("compensation", pick(payOptions, "volunteer", "unpaid", "stipend", "paid")),
			lbl("duration", pick(durationOptions, "1_3_months", "3_6_months", "6_months_plus"))}
	case "competition":
		return []dto_response.CatalogLabel{lbl("mode", modeOptions), lbl("cost", pick(costOptions, "free", "paid")), lbl("city", nil),
			lbl("compensation", pick(payOptions, "prize")),
			lbl("duration", pick(durationOptions, "1_4_weeks", "1_3_months", "3_6_months"))}
	case "placement":
		return []dto_response.CatalogLabel{lbl("work_scheme", workOptions), lbl("city", nil),
			lbl("compensation", pick(payOptions, "paid", "stipend", "unpaid")),
			lbl("duration", pick(durationOptions, "1_3_months", "3_6_months", "6_months_plus"))}
	}
	return nil
}

func (s *explorationService) catalogLabels() map[string][]dto_response.CatalogLabel {
	out := map[string][]dto_response.CatalogLabel{}
	for _, t := range activityTypes {
		out[t.Name] = labelsFor(typeLabelGroup[t.Name])
	}
	return out
}

func typeInfo(name string) (dto_response.ExplorationType, bool) {
	for _, t := range activityTypes {
		if t.Name == name {
			return t, true
		}
	}
	return dto_response.ExplorationType{}, false
}

func (s *explorationService) CatalogFilters(ctx context.Context) (dto_response.ExplorationCatalogFilters, error) {
	out := dto_response.ExplorationCatalogFilters{Groups: []string{}, Types: []dto_response.CatalogType{}, Cities: []string{}}
	labels := s.catalogLabels()
	for _, t := range activityTypes {
		if len(out.Groups) == 0 || out.Groups[len(out.Groups)-1] != t.Group {
			out.Groups = append(out.Groups, t.Group)
		}
		out.Types = append(out.Types, dto_response.CatalogType{Name: t.Name, Group: t.Group, Labels: labels[t.Name]})
	}
	if err := s.db.WithContext(ctx).Model(&entity.ExplorationCatalogItem{}).
		Where("is_published AND city <> ''").Distinct("city").Order("city").Pluck("city", &out.Cities).Error; err != nil {
		return out, myerror.DatabaseError(err)
	}
	return out, nil
}

// today is the calendar date in Indonesia's western time zone, where a
// registration deadline still counts as open on its own day.
func (s *explorationService) today() time.Time {
	t := s.now().In(time.FixedZone("WIB", 7*3600))
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func known(field, v string, opts []option) error {
	if v == "" {
		return nil
	}
	for _, o := range opts {
		if o.Value == v {
			return nil
		}
	}
	return invalid("%s: unknown value", field)
}

func (s *explorationService) Catalog(ctx context.Context, userID string, q dto_request.ExplorationCatalogQuery) (dto_response.ExplorationCatalogPage, error) {
	out := dto_response.ExplorationCatalogPage{Items: []dto_response.ExplorationCatalogItem{}}
	for _, c := range []struct {
		field, v string
		opts     []option
	}{{"mode", q.Mode, modeOptions}, {"work_scheme", q.WorkScheme, workOptions}, {"cost", q.Cost, costOptions},
		{"compensation", q.Compensation, payOptions}, {"duration", q.Duration, durationOptions}} {
		if err := known(c.field, c.v, c.opts); err != nil {
			return out, err
		}
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.Limit < 1 || q.Limit > 50 {
		q.Limit = 20
	}
	db := s.db.WithContext(ctx).Model(&entity.ExplorationCatalogItem{}).
		Where("is_published").
		Where("registration_deadline IS NULL OR registration_deadline >= ?", s.today().Format(dateLayout))
	if q.Group != "" {
		names := []string{}
		for _, t := range activityTypes {
			if t.Group == q.Group {
				names = append(names, t.Name)
			}
		}
		db = db.Where("type IN ?", names)
	}
	for col, v := range map[string]string{"type": q.Type, "mode": q.Mode, "work_scheme": q.WorkScheme,
		"cost": q.Cost, "compensation": q.Compensation, "duration": q.Duration} {
		if v != "" {
			db = db.Where(col+" = ?", v)
		}
	}
	if city := strings.TrimSpace(q.City); city != "" {
		db = db.Where("LOWER(city) = LOWER(?)", city)
	}
	if search := strings.TrimSpace(q.Search); search != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(search) + "%"
		db = db.Where("title ILIKE ? OR organizer ILIKE ?", like, like)
	}
	var rows []entity.ExplorationCatalogItem
	if err := db.Order("registration_deadline ASC NULLS LAST").Order("created_at DESC").Order("id").
		Offset((q.Page - 1) * q.Limit).Limit(q.Limit + 1).Find(&rows).Error; err != nil {
		return out, myerror.DatabaseError(err)
	}
	out.Page, out.HasMore = q.Page, len(rows) > q.Limit
	if out.HasMore {
		rows = rows[:q.Limit]
	}
	tracked, err := s.trackedIDs(ctx, userID, rows)
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		out.Items = append(out.Items, s.catalogResponse(r, tracked[r.ID]))
	}
	return out, nil
}

func (s *explorationService) trackedIDs(ctx context.Context, userID string, rows []entity.ExplorationCatalogItem) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	var acts []entity.ExplorationActivity
	if err := s.db.WithContext(ctx).Select("id", "catalog_item_id").
		Where("user_id = ? AND catalog_item_id IN ?", userID, ids).Find(&acts).Error; err != nil {
		return nil, myerror.DatabaseError(err)
	}
	for _, a := range acts {
		out[*a.CatalogItemID] = a.ID.String()
	}
	return out, nil
}

func optionOf(v *string, all []option) *option {
	if v == nil {
		return nil
	}
	for _, o := range all {
		if o.Value == *v {
			o := o
			return &o
		}
	}
	return nil
}

func (s *explorationService) catalogResponse(r entity.ExplorationCatalogItem, tracked string) dto_response.ExplorationCatalogItem {
	t, _ := typeInfo(r.Type)
	out := dto_response.ExplorationCatalogItem{
		ID: r.ID.String(), Title: r.Title, Type: r.Type, Group: t.Group, HasSelection: t.HasSelection,
		Organizer: r.Organizer, Description: r.Description, Link: r.Link,
		Mode: optionOf(r.Mode, modeOptions), WorkScheme: optionOf(r.WorkScheme, workOptions),
		City: r.City, Province: r.Province,
		Compensation: optionOf(r.Compensation, payOptions), Cost: optionOf(r.Cost, costOptions),
		Duration:             optionOf(r.Duration, durationOptions),
		RegistrationDeadline: dateString(r.RegistrationDeadline), StartDate: dateString(r.StartDate), EndDate: dateString(r.EndDate),
		IsClosed: r.RegistrationDeadline != nil && r.RegistrationDeadline.Before(s.today()),
	}
	if tracked != "" {
		out.TrackedActivityID = &tracked
	}
	return out
}

func (s *explorationService) publishedItem(ctx context.Context, id string) (entity.ExplorationCatalogItem, error) {
	var r entity.ExplorationCatalogItem
	iid, err := uuid.Parse(id)
	if err != nil {
		return r, myerror.RecordNotFound("catalog item")
	}
	if err := s.db.WithContext(ctx).Where("id = ? AND is_published", iid).First(&r).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return r, myerror.RecordNotFound("catalog item")
		}
		return r, myerror.DatabaseError(err)
	}
	return r, nil
}

func (s *explorationService) CatalogItem(ctx context.Context, userID, id string) (dto_response.ExplorationCatalogItem, error) {
	r, err := s.publishedItem(ctx, id)
	if err != nil {
		return dto_response.ExplorationCatalogItem{}, err
	}
	tracked, err := s.trackedIDs(ctx, userID, []entity.ExplorationCatalogItem{r})
	if err != nil {
		return dto_response.ExplorationCatalogItem{}, err
	}
	return s.catalogResponse(r, tracked[r.ID]), nil
}

// trackable checks that the user can start tracking a catalog item.
func (s *explorationService) trackable(ctx context.Context, userID uuid.UUID, id string) (*entity.ExplorationCatalogItem, error) {
	r, err := s.publishedItem(ctx, id)
	if err != nil {
		return nil, err
	}
	var n int64
	if err := s.db.WithContext(ctx).Model(&entity.ExplorationActivity{}).
		Where("user_id = ? AND catalog_item_id = ?", userID, r.ID).Count(&n).Error; err != nil {
		return nil, myerror.DatabaseError(err)
	}
	if n > 0 {
		return nil, myerror.New("kegiatan ini sudah ada di Pantau Kegiatan", myerror.Error_RecordAlreadyExist)
	}
	return &r, nil
}
