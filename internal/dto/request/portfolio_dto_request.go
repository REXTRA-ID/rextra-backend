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
	// Optional, used by the CV generator.
	// Omitted (nil) keeps the stored value; "" clears it.
	Organization *string `json:"organization"`
	Location     *string `json:"location"`
	ProofLink    *string `json:"proof_link"`
	// Skill tags; omitted keeps the stored ones, [] clears them.
	Skills *[]string `json:"skills"`
}
