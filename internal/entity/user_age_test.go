package entity

import (
	"testing"
	"time"
)

func TestAgeAccess(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	noon := "T05:00:00Z"
	for name, c := range map[string]struct {
		born, now string
		want      AIAccess
	}{
		"unknown":               {"", "2026-12-30" + noon, AIBirthDateRequired},
		"day before 18":         {"2008-12-31", "2026-12-30" + noon, AIAgeRestricted},
		"18th birthday":         {"2008-12-30", "2026-12-30" + noon, AIAllowed},
		"17 is not enough":      {"2009-06-01", "2026-12-30" + noon, AIAgeRestricted},
		"birthday by WIB clock": {"2008-12-30", "2026-12-29T17:00:00Z", AIAllowed},
		"still the 29th in WIB": {"2008-12-30", "2026-12-29T16:59:59Z", AIAgeRestricted},
		"leap day, 28 Feb":      {"2008-02-29", "2026-02-28" + noon, AIAgeRestricted},
		"leap day, 1 Mar":       {"2008-02-29", "2026-03-01" + noon, AIAllowed},
	} {
		u := User{}
		if c.born != "" {
			b, _ := time.Parse(time.DateOnly, c.born)
			u.BirthDate = &b
		}
		if got := u.AgeAccess(at(c.now)); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// Age comes first: someone too young is never asked for consent.
func TestAIAccessNeedsConsent(t *testing.T) {
	now := time.Date(2026, 12, 30, 5, 0, 0, 0, time.UTC)
	adult, minor := now.AddDate(-20, 0, 0), now.AddDate(-17, 0, 0)
	for name, c := range map[string]struct {
		born, consent *time.Time
		want          AIAccess
	}{
		"adult, not asked":     {&adult, nil, AIConsentRequired},
		"adult, agreed":        {&adult, &now, AIAllowed},
		"minor, agreed":        {&minor, &now, AIAgeRestricted},
		"unknown age, agreed":  {nil, &now, AIBirthDateRequired},
		"unknown age, nothing": {nil, nil, AIBirthDateRequired},
	} {
		u := User{BirthDate: c.born, AIConsentAt: c.consent}
		if got := u.AIAccess(now); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
