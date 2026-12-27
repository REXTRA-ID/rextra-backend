package seeds

import (
	"os"
	"testing"

	"rextra-backend/internal/entity"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// The seeder runs on every backend start. It must never remove rows that
// reference riasec_codes (professions, riasec_results, ...).
func TestSeederRiasecCodesKeepsReferencingRows(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	if err := os.Chdir("../../.."); err != nil { // seeder reads ./db/seeder/data
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&entity.RiasecCode{}); err != nil {
		t.Fatal(err)
	}
	db.Exec(`DROP TABLE IF EXISTS seeder_ref_probe`)
	if err := db.Exec(`CREATE TABLE seeder_ref_probe (code_id bigint REFERENCES riasec_codes(id))`).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec(`DROP TABLE IF EXISTS seeder_ref_probe`) })

	if err := SeederRiasecCodes(db); err != nil {
		t.Fatal(err)
	}
	db.Exec(`UPDATE riasec_codes SET riasec_title = 'stale' WHERE id = 1`)
	if err := db.Exec(`INSERT INTO seeder_ref_probe VALUES (1)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := SeederRiasecCodes(db); err != nil {
		t.Fatal(err)
	}

	var refs, codes int64
	db.Raw(`SELECT count(*) FROM seeder_ref_probe`).Scan(&refs)
	db.Raw(`SELECT count(*) FROM riasec_codes`).Scan(&codes)
	if refs != 1 {
		t.Fatalf("referencing row removed by the seeder (rows left: %d)", refs)
	}
	if codes != 156 {
		t.Fatalf("riasec_codes: %d", codes)
	}
	var title string
	db.Raw(`SELECT riasec_title FROM riasec_codes WHERE id = 1`).Scan(&title)
	if title == "stale" {
		t.Fatal("seed content not refreshed")
	}
}
