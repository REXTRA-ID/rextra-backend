package seeds

import (
	"encoding/json"
	"errors"
	"os"

	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"rextra-backend/internal/entity"
	mylog "rextra-backend/internal/pkg/logger"
)

const riasecCodesJSONPath = "./db/seeder/data/riasec_codes.json"

type riasecCodeSeed struct {
	ID                 int64    `json:"id"`
	RiasecCode         string   `json:"riasec_code"`
	RiasecTitle        string   `json:"riasec_title"`
	RiasecDescription  *string  `json:"riasec_description"`
	Strengths          []string `json:"strengths"`
	Challenges         []string `json:"challenges"`
	Strategies         []string `json:"strategies"`
	WorkEnvironments   []string `json:"work_environments"`
	InteractionStyles  []string `json:"interaction_styles"`
}

func SeederRiasecCodes(db *gorm.DB) error {
	mylog.Infof("[PROCESS] Seeding riasec_codes from JSON...")

	jsonBytes, err := os.ReadFile(riasecCodesJSONPath)
	if err != nil {
		return err
	}

	var seeds []riasecCodeSeed
	if err := json.Unmarshal(jsonBytes, &seeds); err != nil {
		return err
	}

	if len(seeds) == 0 {
		return errors.New("riasec_codes.json is empty; please provide seed data")
	}

	// Runs on every start: upsert by id, never truncate. TRUNCATE ... CASCADE
	// here wiped every table referencing riasec_codes (professions, results).
	for _, seed := range seeds {
		strengthsJSON, err := json.Marshal(seed.Strengths)
		if err != nil {
			return err
		}
		challengesJSON, err := json.Marshal(seed.Challenges)
		if err != nil {
			return err
		}
		strategiesJSON, err := json.Marshal(seed.Strategies)
		if err != nil {
			return err
		}
		workEnvJSON, err := json.Marshal(seed.WorkEnvironments)
		if err != nil {
			return err
		}
		interactionJSON, err := json.Marshal(seed.InteractionStyles)
		if err != nil {
			return err
		}

		record := entity.RiasecCode{
			ID:                seed.ID,
			RiasecCode:        seed.RiasecCode,
			RiasecTitle:       seed.RiasecTitle,
			RiasecDescription: seed.RiasecDescription,
			Strengths:         datatypes.JSON(strengthsJSON),
			Challenges:        datatypes.JSON(challengesJSON),
			Strategies:        datatypes.JSON(strategiesJSON),
			WorkEnvironments:  datatypes.JSON(workEnvJSON),
			InteractionStyles: datatypes.JSON(interactionJSON),
		}

		upsert := clause.OnConflict{
			Columns: []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"riasec_code", "riasec_title", "riasec_description", "strengths",
				"challenges", "strategies", "work_environments", "interaction_styles",
			}),
		}
		if err := db.Clauses(upsert).Create(&record).Error; err != nil {
			return err
		}
	}

	mylog.Infof("[COMPLETE] Seeding riasec_codes completed")
	return nil
}
