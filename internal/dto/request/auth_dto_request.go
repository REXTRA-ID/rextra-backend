package dto_request

type (
	RegisterRequest struct {
		Fullname    string `json:"fullname" binding:"required"`
		Email       string `json:"email" binding:"required,email"`
		Password    string `json:"password" binding:"required"`
		PhoneNumber string `json:"phone_number" binding:"required"`
		// Optional so older clients (web) can still register.
		Institution string `json:"institution"`
		Semester    *int   `json:"semester"`
		StudyStatus string `json:"study_status"` // siswa | mahasiswa
		BirthDate   string `json:"birth_date"`   // YYYY-MM-DD
	}

	SetBirthDateRequest struct {
		BirthDate string `json:"birth_date"` // YYYY-MM-DD
	}

	// SetAIConsentRequest gives (true) or withdraws (false) consent to the use of AI.
	SetAIConsentRequest struct {
		Agree *bool `json:"agree" binding:"required"`
	}

	// UpdateStudyRequest replaces the whole study profile: semester belongs to
	// mahasiswa; school_type (sma | smk), grade and major belong to siswa.
	UpdateStudyRequest struct {
		StudyStatus string `json:"study_status"`
		SchoolType  string `json:"school_type"`
		Institution string `json:"institution"`
		Semester    *int   `json:"semester"`
		Grade       *int   `json:"grade"`
		Major       string `json:"major"`
	}

	LoginRequest struct {
		Email    string `json:"email" binding:"required,email"`
		Password string `json:"password" binding:"required"`
	}

	LoginWithGoogleRequest struct {
		IdToken string `json:"id_token" binding:"required"`
	}

	LogoutRequest struct {
		// Optional: the access token already names its session.
		RefreshToken string `json:"refresh_token"`
	}

	SendVerificationRequest struct {
		Email string `json:"email" form:"email" binding:"required,email"`
	}

	ForgetPasswordRequest struct {
		Email string `json:"email" binding:"required,email"`
	}

	ChangePasswordRequest struct {
		// Token is the reset-password token from the ?token= query string.
		Token       string `json:"-"`
		NewPassword string `json:"new_password" binding:"required,min=8,max=72"`
	}
)
