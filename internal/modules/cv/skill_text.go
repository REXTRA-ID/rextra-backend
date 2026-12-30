package cv

import (
	"database/sql"
	"slices"
	"strings"

	"rextra-backend/internal/entity"

	"gorm.io/gorm"
)

// FindProfession is the Kamus Karier profession whose name or alias the
// position contains, preferring the longest: "Backend Engineer Intern" is a
// Backend Engineer. The name is empty when there is none.
func FindProfession(db *gorm.DB, position string) (int64, string, error) {
	var names []struct {
		ID    int64
		Name  string
		Label string
	}
	if err := db.Raw(`SELECT id, name, name AS label FROM professions
		UNION ALL SELECT p.id, p.name, a.alias_name FROM profession_aliases a JOIN professions p ON p.id = a.profession_id
		ORDER BY id, label`).Scan(&names).Error; err != nil {
		return 0, "", err
	}
	var id int64
	name, best := "", 0
	for _, n := range names {
		if len(n.Label) > best && mentions(position, n.Label) {
			id, name, best = n.ID, n.Name, len(n.Label)
		}
	}
	return id, name, nil
}

// ProfessionLabels are the names a profession goes by in Kamus Karier.
func ProfessionLabels(db *gorm.DB, profession string) ([]string, error) {
	labels := []string{}
	err := db.Raw(`SELECT name FROM professions WHERE name = @name
		UNION SELECT a.alias_name FROM profession_aliases a JOIN professions p ON p.id = a.profession_id WHERE p.name = @name
		ORDER BY 1`, sql.Named("name", profession)).Scan(&labels).Error
	return labels, err
}

// Names says whether text contains one of the labels as whole words.
func Names(text string, labels []string) bool {
	return slices.ContainsFunc(labels, func(l string) bool { return mentions(text, l) })
}

// SkillSentence is the sentence of text that names the skill, or "". It
// recognises a skill the way the CV score does.
func SkillSentence(text, skill string) string {
	return sentenceWhere(text, func(s string) bool { return mentionsKeyword(s, skill) })
}

// ActivitySkill says whether an activity shows the skill: a sentence names it
// (returned as evidence), or the user tagged it.
func ActivitySkill(a entity.PortfolioActivity, skill string) (evidence string, shown bool) {
	text := strings.Join([]string{a.Activities, a.Outcomes, a.Role, a.Name}, "\n")
	if evidence = SkillSentence(text, skill); evidence != "" {
		return evidence, true
	}
	for _, tag := range a.Skills {
		if strings.EqualFold(tag, skill) {
			return "", true
		}
	}
	return "", false
}
