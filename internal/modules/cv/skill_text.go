package cv

import "gorm.io/gorm"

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

// SkillSentence is the sentence of text that names the skill, or "". It
// recognises a skill the way the CV score does.
func SkillSentence(text, skill string) string {
	return sentenceWhere(text, func(s string) bool { return mentionsKeyword(s, skill) })
}
