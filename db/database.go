package db

import (
	"fmt"
	"io"
	"log"
	mylog "rextra-backend/internal/pkg/logger"

	"os"
	"strconv"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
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

// queryLog writes slow and failed queries with ? in place of their values, which
// can be names, email addresses or passwords. A row that is not there is not a
// failure.
func queryLog(w io.Writer) logger.Interface {
	return logger.New(log.New(mylog.Masked(w), "\r\n", log.LstdFlags), logger.Config{
		SlowThreshold:             200 * time.Millisecond,
		LogLevel:                  logger.Warn,
		IgnoreRecordNotFoundError: true,
		ParameterizedQueries:      true,
		Colorful:                  true,
	})
}

func New() *gorm.DB {

	fmt.Println(mylog.ColorizeInfo("\n=========== Setup Database ==========="))
	mylog.Infof("Connecting to database...")

	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN:                  dsn(),
		PreferSimpleProtocol: true,
	}), &gorm.Config{Logger: queryLog(os.Stdout)})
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
