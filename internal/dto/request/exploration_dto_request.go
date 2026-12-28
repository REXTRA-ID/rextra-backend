package dto_request

type ExplorationStageRequest struct {
	Name   string `json:"name"`
	Date   string `json:"date"` // YYYY-MM-DD, optional
	Status string `json:"status"`
}

// ExplorationActivityRequest creates or replaces an activity. Stages nil on
// create, for an activity with a selection, gets the suggested stages.
type ExplorationActivityRequest struct {
	Name         string                     `json:"name"`
	Type         string                     `json:"type"`
	Organizer    string                     `json:"organizer"`
	HasSelection bool                       `json:"has_selection"`
	Status       string                     `json:"status"`
	StartDate    string                     `json:"start_date"` // YYYY-MM-DD, optional
	EndDate      string                     `json:"end_date"`   // YYYY-MM-DD, optional
	Link         string                     `json:"link"`
	Notes        string                     `json:"notes"`
	Stages       *[]ExplorationStageRequest `json:"stages"`
	// CatalogItemID, on create only, links the activity to a Jelajah
	// Kegiatan item.
	CatalogItemID string `json:"catalog_item_id"`
}

// ExplorationCatalogQuery filters Jelajah Kegiatan. Label values are the
// internal ones (online, on_site, stipend, ...).
type ExplorationCatalogQuery struct {
	Group        string `form:"group"`
	Type         string `form:"type"`
	Mode         string `form:"mode"`
	WorkScheme   string `form:"work_scheme"`
	Compensation string `form:"compensation"`
	Cost         string `form:"cost"`
	Duration     string `form:"duration"`
	City         string `form:"city"`
	Search       string `form:"search"`
	Page         int    `form:"page"`
	Limit        int    `form:"limit"`
}

// ExplorationToPortfolioRequest saves a finished activity as a portfolio entry.
type ExplorationToPortfolioRequest struct {
	SemesterID string `json:"semester_id"`
	PortfolioActivityRequest
}
