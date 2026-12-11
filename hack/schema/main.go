// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

// Generate versioned SQL against an explicitly supplied disposable development DB.
package main

import (
	"ariga.io/atlas/sql/migrate"
	"ariga.io/atlas/sql/sqltool"
	"context"
	"entgo.io/ent/dialect/sql/schema"
	"flag"
	_ "github.com/go-sql-driver/mysql"
	entmigrate "github.com/jraddaoui/provenant/internal/persistence/ent/db/migrate"
	"log"
)

func main() {
	url := flag.String("url", "", "disposable MySQL development URL")
	name := flag.String("name", "information_package", "migration name")
	flag.Parse()
	if *url == "" {
		log.Fatal("supply a disposable MySQL URL")
	}
	dir, err := migrate.NewLocalDir("internal/db/migrations")
	if err != nil {
		log.Fatal(err)
	}
	if err = entmigrate.NamedDiff(context.Background(), *url, *name, schema.WithDir(dir), schema.WithFormatter(sqltool.GolangMigrateFormatter)); err != nil {
		log.Fatal(err)
	}
}
