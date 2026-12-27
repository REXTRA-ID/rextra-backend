package service

import (
	"reflect"
	"testing"
)

// Cases come from RFS Kamus Karier §2.2 B (examples per category), plus the
// 1–2 letter codes the current data actually has.
func TestMatchRiasec(t *testing.T) {
	cases := []struct {
		user, prof string
		level      FitLevel
		cond       FitCondition
	}{
		// B.1 Tinggi
		{"IRC", "IRC", FitHigh, FitIdentical},
		{"IRC", "ICR", FitHigh, FitSameComposition},
		{"EAS", "ESA", FitHigh, FitSameComposition},
		// B.2 Sedang, kondisi A (dominan sama, komposisi beda)
		{"IRC", "IRE", FitMedium, FitSameDominant},
		{"RAS", "RIC", FitMedium, FitSameDominant},
		// B.2 Sedang, kondisi B (komposisi sama, dominan bertetangga)
		{"IRC", "RIC", FitMedium, FitAdjacentDominant},
		{"CEA", "ECA", FitMedium, FitAdjacentDominant},
		// B.3 Rendah
		{"IRC", "EAS", FitLow, FitDominantFar},
		{"SAE", "RIC", FitLow, FitDominantFar},
		// Kode 1–2 huruf (data saat ini)
		{"I", "I", FitHigh, FitIdentical},
		{"RI", "RI", FitHigh, FitIdentical},
		{"I", "IC", FitMedium, FitSameDominant},
		{"IC", "I", FitMedium, FitSameDominant},
		{"RI", "IR", FitMedium, FitAdjacentDominant},
		{"CR", "RC", FitMedium, FitAdjacentDominant}, // C—R bertetangga (heksagon melingkar)
		// Dominan bertetangga tapi komposisi beda: Rendah
		{"RI", "IA", FitLow, FitCompositionDiffers},
		// Komposisi sama tapi dominan tidak bertetangga: Rendah
		{"RAS", "SAR", FitLow, FitDominantFar},
		// Huruf kecil dan spasi dinormalkan
		{" irc ", "ICR", FitHigh, FitSameComposition},
	}
	for _, c := range cases {
		got, err := MatchRiasec(c.user, c.prof)
		if err != nil {
			t.Fatalf("%s vs %s: %v", c.user, c.prof, err)
		}
		if got.Level != c.level || got.Condition != c.cond {
			t.Errorf("%s vs %s = %s/%s, want %s/%s", c.user, c.prof, got.Level, got.Condition, c.level, c.cond)
		}
	}
}

func TestMatchRiasec_Details(t *testing.T) {
	got, err := MatchRiasec("IRC", "IRE")
	if err != nil {
		t.Fatal(err)
	}
	want := RiasecFit{
		Level: FitMedium, Condition: FitSameDominant,
		UserCode: "IRC", ProfessionCode: "IRE",
		UserDominant: "I", ProfessionDominant: "I", DominantDistance: 0,
		UserOnly: []string{"C"}, ProfessionOnly: []string{"E"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}

	got, _ = MatchRiasec("IRC", "EAS")
	if got.DominantDistance != 3 {
		t.Fatalf("I→E distance = %d, want 3 (opposite)", got.DominantDistance)
	}
	if !reflect.DeepEqual(got.UserOnly, []string{"I", "R", "C"}) || !reflect.DeepEqual(got.ProfessionOnly, []string{"E", "A", "S"}) {
		t.Fatalf("only = %v / %v", got.UserOnly, got.ProfessionOnly)
	}
}

func TestMatchRiasec_InvalidCodes(t *testing.T) {
	for _, c := range [][2]string{{"", "IRC"}, {"IRC", ""}, {"IXC", "IRC"}, {"IRCA", "IRC"}, {"IIR", "IRC"}} {
		if _, err := MatchRiasec(c[0], c[1]); err == nil {
			t.Errorf("%q vs %q: want error", c[0], c[1])
		}
	}
}
