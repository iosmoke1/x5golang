package main

import (
	"context"
	"database/sql"
	"flag"
	"log"
	"os"
	"time"

	"example.com/order-service/migrations"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func main() {
	up := flag.Bool("up", false, "apply migrations")
	down := flag.Bool("down", false, "revert one migration")
	status := flag.Bool("status", false, "migration status")
	flag.Parse()
	if !*up && !*down && !*status {
		log.Fatal("use -up, -down or -status")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		log.Fatal(err)
	}
	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		log.Fatal(err)
	}
	switch {
	case *up:
		err = goose.UpContext(ctx, db, ".")
	case *down:
		err = goose.DownContext(ctx, db, ".")
	case *status:
		err = goose.StatusContext(ctx, db, ".")
	}
	if err != nil {
		log.Fatal(err)
	}
}
