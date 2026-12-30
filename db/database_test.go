package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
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
