package entity

import "time"

// AIMinAge is the age Google's Gemini API terms ask for (decided 30-12-2026). It
// is also the age for using REXTRA at all (decided 02-01-2027).
// REXTRA-AI has the same rule for Kenali Diri: app/core/age.py.
const AIMinAge = 18

// AIAccess says whether a user may use features that call the AI provider.
type AIAccess string

const (
	AIAllowed           AIAccess = "allowed"
	AIBirthDateRequired AIAccess = "birth_date_required"
	AIAgeRestricted     AIAccess = "age_restricted"
	AIConsentRequired   AIAccess = "consent_required"
)

var wib = time.FixedZone("WIB", 7*3600)

// Today is the calendar date in Jakarta, as midnight UTC.
func Today(now time.Time) time.Time {
	y, m, d := now.In(wib).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// AIAccess is the age rule, then the user's consent. It guards new work for the
// AI only: consent can be withdrawn, and older results must still open.
func (u *User) AIAccess(now time.Time) AIAccess {
	if access := u.AgeAccess(now); access != AIAllowed {
		return access
	}
	if u.AIConsentAt == nil {
		return AIConsentRequired
	}
	return AIAllowed
}

// AgeAccess compares the 18th birthday with today. Someone born on 29 February
// turns 18 on 1 March in a year without that day.
func (u *User) AgeAccess(now time.Time) AIAccess {
	if u.BirthDate == nil {
		return AIBirthDateRequired
	}
	y, m, d := u.BirthDate.Date()
	if time.Date(y+AIMinAge, m, d, 0, 0, 0, 0, time.UTC).After(Today(now)) {
		return AIAgeRestricted
	}
	return AIAllowed
}
