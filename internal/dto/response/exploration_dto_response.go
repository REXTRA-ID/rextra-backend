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
	UpdatedAt           string             `json:"updated_at"`
}
