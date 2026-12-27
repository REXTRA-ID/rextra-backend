package service

import (
	"fmt"
	"strings"
)

// FitLevel is the Kamus Karier "Cek Kecocokan Profesi" category.
type FitLevel string

const (
	FitHigh   FitLevel = "high"
	FitMedium FitLevel = "medium"
	FitLow    FitLevel = "low"
)

// FitCondition says which rule of RFS Kamus Karier §2.2 B decided the level,
// so clients can explain the result.
type FitCondition string

const (
	FitIdentical          FitCondition = "identical"           // high: same code
	FitSameComposition    FitCondition = "same_composition"    // high: same dominant, same letters, other order
	FitSameDominant       FitCondition = "same_dominant"       // medium A: same dominant, different letters
	FitAdjacentDominant   FitCondition = "adjacent_dominant"   // medium B: same letters, dominants adjacent
	FitDominantFar        FitCondition = "dominant_far"        // low: dominants two or three steps apart
	FitCompositionDiffers FitCondition = "composition_differs" // low: dominants adjacent but letters differ
)

// riasecHexagon is Holland's order; the last letter is next to the first.
const riasecHexagon = "RIASEC"

// RiasecFit is the outcome of comparing a student's RIASEC code with a
// profession's.
type RiasecFit struct {
	Level              FitLevel
	Condition          FitCondition
	UserCode           string
	ProfessionCode     string
	UserDominant       string
	ProfessionDominant string
	// DominantDistance is the number of hexagon steps between the dominants:
	// 0 same, 1 adjacent, 2 alternate, 3 opposite.
	DominantDistance int
	// UserOnly and ProfessionOnly are the letters found in one code only, in
	// the order they appear in that code.
	UserOnly       []string
	ProfessionOnly []string
}

// MatchRiasec applies the RFS rule to codes as they are (one to three
// letters, as Kenali Diri and the profession data produce them): the first
// letter is the dominant interest and the letter set is the composition.
//   - High: same dominant and same composition.
//   - Medium: same dominant with a different composition, or the same
//     composition with adjacent dominants.
//   - Low: anything else.
func MatchRiasec(userCode, professionCode string) (RiasecFit, error) {
	user, err := normalizeRiasec(userCode)
	if err != nil {
		return RiasecFit{}, fmt.Errorf("user code: %w", err)
	}
	prof, err := normalizeRiasec(professionCode)
	if err != nil {
		return RiasecFit{}, fmt.Errorf("profession code: %w", err)
	}

	fit := RiasecFit{
		UserCode:           user,
		ProfessionCode:     prof,
		UserDominant:       user[:1],
		ProfessionDominant: prof[:1],
		DominantDistance:   hexDistance(user[0], prof[0]),
		UserOnly:           lettersMissingFrom(user, prof),
		ProfessionOnly:     lettersMissingFrom(prof, user),
	}
	sameComposition := len(fit.UserOnly) == 0 && len(fit.ProfessionOnly) == 0

	switch {
	case user == prof:
		fit.Level, fit.Condition = FitHigh, FitIdentical
	case fit.DominantDistance == 0 && sameComposition:
		fit.Level, fit.Condition = FitHigh, FitSameComposition
	case fit.DominantDistance == 0:
		fit.Level, fit.Condition = FitMedium, FitSameDominant
	case fit.DominantDistance == 1 && sameComposition:
		fit.Level, fit.Condition = FitMedium, FitAdjacentDominant
	case fit.DominantDistance == 1:
		fit.Level, fit.Condition = FitLow, FitCompositionDiffers
	default:
		fit.Level, fit.Condition = FitLow, FitDominantFar
	}
	return fit, nil
}

func normalizeRiasec(code string) (string, error) {
	c := strings.ToUpper(strings.TrimSpace(code))
	if len(c) < 1 || len(c) > 3 {
		return "", fmt.Errorf("%q must have 1 to 3 letters", code)
	}
	for i := 0; i < len(c); i++ {
		if !strings.ContainsRune(riasecHexagon, rune(c[i])) {
			return "", fmt.Errorf("%q has a letter outside RIASEC", code)
		}
		if strings.IndexByte(c[:i], c[i]) >= 0 {
			return "", fmt.Errorf("%q repeats a letter", code)
		}
	}
	return c, nil
}

func hexDistance(a, b byte) int {
	d := strings.IndexByte(riasecHexagon, a) - strings.IndexByte(riasecHexagon, b)
	if d < 0 {
		d = -d
	}
	if d > 3 {
		d = 6 - d
	}
	return d
}

func lettersMissingFrom(code, other string) []string {
	out := []string{}
	for i := 0; i < len(code); i++ {
		if strings.IndexByte(other, code[i]) < 0 {
			out = append(out, code[i:i+1])
		}
	}
	return out
}
