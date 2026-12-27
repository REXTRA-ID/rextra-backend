package dto_request

type CareerPlanRequest struct {
	Name            string   `json:"name"`
	StudyProgram    string   `json:"study_program"`
	Level           string   `json:"level"`
	GraduationYear  int      `json:"graduation_year"`
	GoalTerm        string   `json:"goal_term"`
	CareerFields    []string `json:"career_fields"`
	TargetPositions []string `json:"target_positions"`
	Skills          []string `json:"skills"`
	Industries      []string `json:"industries"`
}
