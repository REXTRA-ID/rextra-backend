package dto_request

type PortfolioSemesterRequest struct {
	Semester int    `json:"semester"`
	Status   string `json:"status"`
}

type PortfolioActivityRequest struct {
	Name       string `json:"name"`
	Category   string `json:"category"`
	IsFinished bool   `json:"is_finished"`
	StartDate  string `json:"start_date"` // YYYY-MM-DD
	EndDate    string `json:"end_date"`   // YYYY-MM-DD, required when finished
	Role       string `json:"role"`
	Activities string `json:"activities"`
	Outcomes   string `json:"outcomes"`
}
