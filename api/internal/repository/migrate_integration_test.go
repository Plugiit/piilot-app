//go:build integration

package repository

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Une image plus ancienne que la base refuse de demarrer avec un message qui
// dit quoi faire, au lieu du « no migration found for version N » brut de
// golang-migrate, et sans toucher au schema.
//
// Le test travaille dans une base jetable : migrer puis avancer la version de
// la base partagee casserait les autres tests.
func TestUneImagePlusAncienneQueLaBaseRefuseDeDemarrer(t *testing.T) {
	ctx := context.Background()
	databaseURL := scratchDatabase(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Base vide : toutes les migrations embarquees passent.
	if err := Migrate(databaseURL, log); err != nil {
		t.Fatalf("migration d'une base vide : %v", err)
	}

	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })

	var latest uint
	if err := conn.QueryRow(ctx, `SELECT version FROM schema_migrations`).Scan(&latest); err != nil {
		t.Fatal(err)
	}

	// Une version plus recente de l'application a migre la base depuis.
	ahead := latest + 3
	if _, err := conn.Exec(ctx, `UPDATE schema_migrations SET version = $1`, ahead); err != nil {
		t.Fatal(err)
	}

	err = Migrate(databaseURL, log)

	var schemaAhead *SchemaAheadError
	if !errors.As(err, &schemaAhead) {
		t.Fatalf("erreur = %v, attendu une *SchemaAheadError", err)
	}
	if schemaAhead.DatabaseVersion != ahead || schemaAhead.LatestKnown != latest {
		t.Fatalf("versions = base %d, connue %d ; attendu base %d, connue %d",
			schemaAhead.DatabaseVersion, schemaAhead.LatestKnown, ahead, latest)
	}
	for _, want := range []string{
		fmt.Sprintf("migration %d", ahead),
		fmt.Sprintf("jusqu'a la %d", latest),
		"image plus ancienne que la base",
		"PIILOT_TAG",
		"latest",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message %q : %q manquant", err.Error(), want)
		}
	}

	// Le schema n'a pas bouge : ni rejeu, ni marque dirty.
	var version uint
	var dirty bool
	if err := conn.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty); err != nil {
		t.Fatal(err)
	}
	if version != ahead || dirty {
		t.Fatalf("schema_migrations = %d (dirty %v), attendu %d intact", version, dirty, ahead)
	}
}

// scratchDatabase cree une base vide a cote de TEST_DATABASE_URL, supprimee
// en fin de test, et renvoie son URL.
func scratchDatabase(t *testing.T) string {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Fatal("TEST_DATABASE_URL est obligatoire")
	}
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })

	name := fmt.Sprintf("piilot_migrate_%d", time.Now().UnixNano())
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+ident); err != nil {
		t.Fatalf("creation de la base jetable : %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), `DROP DATABASE IF EXISTS `+ident+` WITH (FORCE)`); err != nil {
			t.Errorf("suppression de la base jetable %s : %v", name, err)
		}
	})

	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}
