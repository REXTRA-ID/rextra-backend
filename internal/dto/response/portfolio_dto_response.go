package dto_response

type PortfolioSemester struct {
	ID            string              `json:"id"`
	Semester      int                 `json:"semester"`
	Status        string              `json:"status"`
	ActivityCount int                 `json:"activity_count"`
	Activities    []PortfolioActivity `json:"activities,omitempty"`
}

type PortfolioActivity struct {
	ID           string   `json:"id"`
	SemesterID   string   `json:"semester_id"`
	Name         string   `json:"name"`
	Category     string   `json:"category"`
	IsFinished   bool     `json:"is_finished"`
	StartDate    string   `json:"start_date"`
	EndDate      *string  `json:"end_date"`
	Role         string   `json:"role"`
	Activities   string   `json:"activities"`
	Outcomes     string   `json:"outcomes"`
	Organization string   `json:"organization"`
	Location     string   `json:"location"`
	ProofLink    string   `json:"proof_link"`
	Skills       []string `json:"skills"`
}
