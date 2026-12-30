package dto_response

type ExplorationType struct {
	Name              string  `json:"name"`
	Group             string  `json:"group"`
	HasSelection      bool    `json:"has_selection"`
	PortfolioCategory *string `json:"portfolio_category"`
}

type ExplorationStage struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Date   *string `json:"date"`
	Status string  `json:"status"`
}

type ExplorationActivity struct {
	ID                  string             `json:"id"`
	Name                string             `json:"name"`
	Type                string             `json:"type"`
	Organizer           string             `json:"organizer"`
	HasSelection        bool               `json:"has_selection"`
	Status              string             `json:"status"`
	StartDate           *string            `json:"start_date"`
	EndDate             *string            `json:"end_date"`
	Link                string             `json:"link"`
	Notes               string             `json:"notes"`
	Stages              []ExplorationStage `json:"stages"`
	PortfolioActivityID *string            `json:"portfolio_activity_id"`
	CatalogItemID       *string            `json:"catalog_item_id"`
	UpdatedAt           string             `json:"updated_at"`
}

// CatalogOption is one label value: the internal value and its display text.
type CatalogOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// CatalogLabel is a label that applies to a type, with the values allowed
// for it. Key "city" has no options: cities come from CatalogFilters.Cities.
type CatalogLabel struct {
	Key     string          `json:"key"`
	Title   string          `json:"title"`
	Options []CatalogOption `json:"options"`
}

type CatalogType struct {
	Name   string         `json:"name"`
	Group  string         `json:"group"`
	Labels []CatalogLabel `json:"labels"`
}

type ExplorationCatalogFilters struct {
	Groups []string      `json:"groups"`
	Types  []CatalogType `json:"types"`
	Cities []string      `json:"cities"`
}

type ExplorationCatalogItem struct {
	ID                   string         `json:"id"`
	Title                string         `json:"title"`
	Type                 string         `json:"type"`
	Group                string         `json:"group"`
	HasSelection         bool           `json:"has_selection"`
	Organizer            string         `json:"organizer"`
	Description          string         `json:"description"`
	Link                 string         `json:"link"`
	Mode                 *CatalogOption `json:"mode"`
	WorkScheme           *CatalogOption `json:"work_scheme"`
	City                 string         `json:"city"`
	Province             string         `json:"province"`
	Compensation         *CatalogOption `json:"compensation"`
	Cost                 *CatalogOption `json:"cost"`
	Duration             *CatalogOption `json:"duration"`
	RegistrationDeadline *string        `json:"registration_deadline"`
	StartDate            *string        `json:"start_date"`
	EndDate              *string        `json:"end_date"`
	IsClosed             bool           `json:"is_closed"`
	TrackedActivityID    *string        `json:"tracked_activity_id"`
}

type ExplorationCatalogPage struct {
	Items   []ExplorationCatalogItem `json:"items"`
	Page    int                      `json:"page"`
	HasMore bool                     `json:"has_more"`
}

// ExplorationRecommendation is an open catalog item that names a skill the
// user's portfolio does not show yet, or one of their target positions.
type ExplorationRecommendation struct {
	ExplorationCatalogItem
	Skills    []string `json:"skills"`
	Positions []string `json:"positions"`
}

// ExplorationRecommendations explains itself: without a plan, or with
// positions Kamus Karier does not know, there is little to match on.
type ExplorationRecommendations struct {
	HasPlan          bool                        `json:"has_plan"`
	Positions        []string                    `json:"positions"`
	UnknownPositions []string                    `json:"unknown_positions"`
	MissingSkills    []string                    `json:"missing_skills"`
	Items            []ExplorationRecommendation `json:"items"`
}
