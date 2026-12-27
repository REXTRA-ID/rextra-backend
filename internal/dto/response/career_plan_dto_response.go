package dto_response

import "time"

type CareerPlan struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	StudyProgram    string    `json:"study_program"`
	Level           string    `json:"level"`
	GraduationYear  int       `json:"graduation_year"`
	GoalTerm        string    `json:"goal_term"`
	CareerFields    []string  `json:"career_fields"`
	TargetPositions []string  `json:"target_positions"`
	Skills          []string  `json:"skills"`
	Industries      []string  `json:"industries"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}
