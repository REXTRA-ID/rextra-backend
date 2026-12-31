package dto_response

type (
	GetMe struct {
		PersonalInfo PersonalInfo `json:"personal_info"`
	}

	PersonalInfo struct {
		ID          string `json:"id"`
		Fullname    string `json:"username"`
		Email       string `json:"email"`
		PhoneNumber string `json:"phone_number"`
		Role        string `json:"role"`
		Institution string `json:"institution"`
		Semester    *int   `json:"semester"`

		StudyStatus string `json:"study_status"`
		SchoolType  string `json:"school_type"`
		Grade       *int   `json:"grade"`
		Major       string `json:"major"`
		// False while the app still has to ask for study data.
		StudyComplete bool `json:"study_complete"`

		BirthDate string `json:"birth_date"` // YYYY-MM-DD, "" when unknown
		// allowed | birth_date_required | age_restricted | consent_required
		AIAccess string `json:"ai_access"`
	}
)
