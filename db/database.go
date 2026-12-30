package db

import (
	"fmt"
	mylog "rextra-backend/internal/pkg/logger"

	"os"
	"strconv"
	"strings"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func dsn() string {
	DBHost := os.Getenv("DB_HOST")
	if DBHost == "" {
		DBHost = "db" // Default fallback
	}
	DBUser := os.Getenv("DB_USER")
	DBPassword := os.Getenv("DB_PASS")
	DBName := os.Getenv("DB_NAME")
	DBPort := os.Getenv("DB_PORT")

	if DBPort == "" {
		DBPort = "5432"
	}

	quote := func(v string) string {
		return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(v) + "'"
	}
	return fmt.Sprintf(
		"host=%s user=%s password=%s dbname=%s port=%s",
		quote(DBHost), quote(DBUser), quote(DBPassword), quote(DBName), quote(DBPort),
	)
}

func New() *gorm.DB {

	fmt.Println(mylog.ColorizeInfo("\n=========== Setup Database ==========="))
	mylog.Infof("Connecting to database...")

	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN:                  dsn(),
		PreferSimpleProtocol: true,
	}), &gorm.Config{})
	if err != nil {
		mylog.Errorf("Failed connect to database")
		mylog.Panicf("Failed connect to database")
	}

	// A small database accepts few connections in total. Unset: no limit.
	if n, err := strconv.Atoi(os.Getenv("DB_MAX_CONNS")); err == nil && n > 0 {
		if pool, err := db.DB(); err == nil {
			pool.SetMaxOpenConns(n)
			pool.SetMaxIdleConns(min(n, 5))
		}
	}

	mylog.Infof("Success connect to database\n")
	return db
}
