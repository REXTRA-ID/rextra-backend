package db

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDSNKeepsSpecialCharacters(t *testing.T) {
	t.Setenv("DB_HOST", "/cloudsql/project:asia-southeast2:db")
	t.Setenv("DB_USER", "rextra")
	t.Setenv("DB_PASS", `a b'c\d=%`)
	t.Setenv("DB_NAME", "rextra")
	t.Setenv("DB_PORT", "")
	c, err := pgx.ParseConfig(dsn())
	if err != nil {
		t.Fatal(err)
	}
	if c.Host != "/cloudsql/project:asia-southeast2:db" || c.Password != `a b'c\d=%` || c.Port != 5432 || c.Database != "rextra" {
		t.Fatalf("%q %q %d %q", c.Host, c.Password, c.Port, c.Database)
	}
}

func TestFailedQueriesAreLoggedWithoutTheirValues(t *testing.T) {
	var out bytes.Buffer
	conn, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1 user=u dbname=d connect_timeout=1", PreferSimpleProtocol: true}),
		&gorm.Config{Logger: queryLog(&out), DisableAutomaticPing: true})
	if conn == nil {
		t.Fatal(err)
	}
	var id string
	conn.Raw("SELECT id FROM users WHERE email = ?", "rara@example.com").Scan(&id)
	if got := out.String(); !strings.Contains(got, "SELECT id FROM users") || strings.Contains(got, "rara") {
		t.Errorf("log: %s", got)
	}
}
