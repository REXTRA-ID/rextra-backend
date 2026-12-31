package main

import (
	"fmt"
	"os"
	"rextra-backend/cmd"
	"rextra-backend/db"
	"rextra-backend/db/migrations"
	seeders "rextra-backend/db/seeder"
	"rextra-backend/internal/config"
	myjwt "rextra-backend/internal/pkg/jwt"
	mylog "rextra-backend/internal/pkg/logger"

	"github.com/joho/godotenv"
)

const ENV_FILE = ".env.dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--health" {
		if err := config.Healthy(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	mylog.MaskOutput()
	_ = godotenv.Load(ENV_FILE)

	if err := myjwt.CheckConfig(); err != nil {
		panic(err)
	}

	// Jika dipanggil dengan flag (CLI mode)
	if len(os.Args) > 1 {
		if err := cmd.Commands(); err != nil {
			panic("Failed Get Commands: " + err.Error())
		}
		return
	}

	// Mode API Server: Jalankan auto-migrate & seeder di Dev Mode
	if os.Getenv("APP_MODE") == "development" {
		database := db.New()
		mylog.Infof("[AUTO] Running auto migration...")
		_ = migrations.Migrate(database)
		mylog.Infof("[AUTO] Running auto seeder...")
		_ = seeders.Seeding(database)
	}

	// Deploys without a separate migration step (Coolify): a server that cannot
	// prepare its database stops here and never becomes healthy.
	if os.Getenv("MIGRATE_ON_START") == "true" {
		database := db.New()
		if err := migrations.Migrate(database); err != nil {
			panic("migration failed: " + err.Error())
		}
		if err := seeders.SeedingIfEmpty(database); err != nil {
			panic("seeding failed: " + err.Error())
		}
		if pool, err := database.DB(); err == nil {
			pool.Close()
		}
	}

	RestApi := config.NewRest()
	RestApi.Start()
}
