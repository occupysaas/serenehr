//go:build ignore

// Writes down that somebody began to write a review, which the interface can't yet. For the
// browser tests: go run e2e/begin.go ROUND EMPLOYEE KIND WRITER
package main

import (
	"context"
	"log"
	"os"

	"github.com/jackc/pgx/v5"
)

func main() {
	ctx := context.Background()
	db, err := pgx.Connect(ctx, os.Getenv("SERENEHR_DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO review_papers (round_id, employee_id, kind, writer_id) VALUES ($1::text::bigint, $2::text::bigint, $3, $4::text::bigint)", os.Args[1], os.Args[2], os.Args[3], os.Args[4]); err != nil {
		log.Fatal(err)
	}
}
