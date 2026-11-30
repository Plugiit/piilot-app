package repository

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/plugiit/piilot-app/api/migrations"
)

// SchemaAheadError signale une base migree par une version plus recente que
// le binaire qui demarre : l'image deployee est plus ancienne que la base.
//
// Sans ce controle, golang-migrate repond « no migration found for version
// N », qui ne dit ni la cause ni quoi faire. C'est l'incident du 2026-11-30 :
// `latest` pointait sur la 1.5.0 alors que la 1.6.0 avait deja migre la base,
// et le service redemarrait en boucle sur cette erreur.
type SchemaAheadError struct {
	// DatabaseVersion est la version enregistree dans schema_migrations.
	DatabaseVersion uint
	// LatestKnown est la derniere migration embarquee dans ce binaire.
	LatestKnown uint
}

func (e *SchemaAheadError) Error() string {
	return fmt.Sprintf(
		"la base est a la migration %d, mais cette image ne connait les migrations que jusqu'a la %d : "+
			"image plus ancienne que la base. Verifier PIILOT_TAG ou le tag latest de l'image, "+
			"puis deployer une version au moins aussi recente que celle qui a migre la base "+
			"(ne pas forcer la version du schema a la main)",
		e.DatabaseVersion, e.LatestKnown)
}

// Migrate applique les migrations en attente au demarrage.
//
// golang-migrate prend un verrou consultatif Postgres : si Coolify demarre
// plusieurs replicas en meme temps, un seul migre et les autres attendent, au
// lieu d'appliquer le meme DDL en concurrence.
//
// Une base plus avancee que les migrations embarquees arrete le demarrage avec
// une *SchemaAheadError, avant tout le reste : le code de cette image ne
// connait pas le schema en place.
func Migrate(databaseURL string, log *slog.Logger) error {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("lecture des migrations embarquees : %w", err)
	}

	latest, err := latestVersion(src)
	if err != nil {
		return fmt.Errorf("derniere migration embarquee : %w", err)
	}

	// Le driver pgx/v5 attend un DSN en schema pgx5://.
	m, err := migrate.NewWithSourceInstance("iofs", src, pgxDSN(databaseURL))
	if err != nil {
		return fmt.Errorf("initialisation du migrateur : %w", err)
	}
	defer func() {
		if sourceErr, dbErr := m.Close(); sourceErr != nil || dbErr != nil {
			log.Warn("fermeture du migrateur", "source_error", sourceErr, "db_error", dbErr)
		}
	}()

	before, dirty, err := m.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
		return fmt.Errorf("lecture de la version courante : %w", err)
	}

	// Avant le controle dirty : une base dirty au-dela des migrations connues
	// a ete laissee par une version plus recente, c'est elle qui doit reprendre.
	if before > latest {
		return &SchemaAheadError{DatabaseVersion: before, LatestKnown: latest}
	}

	if dirty {
		return fmt.Errorf("schema en etat dirty a la version %d : intervention manuelle requise", before)
	}

	if err := m.Up(); err != nil {
		if errors.Is(err, migrate.ErrNoChange) {
			log.Info("schema a jour", "version", before)
			return nil
		}
		return fmt.Errorf("application des migrations : %w", err)
	}

	after, _, err := m.Version()
	if err != nil {
		return fmt.Errorf("lecture de la version finale : %w", err)
	}

	log.Info("migrations appliquees", "from", before, "to", after)

	return nil
}

// latestVersion renvoie la plus haute version de migration de la source.
func latestVersion(src source.Driver) (uint, error) {
	v, err := src.First()
	if err != nil {
		return 0, err
	}
	for {
		next, err := src.Next(v)
		if errors.Is(err, fs.ErrNotExist) {
			return v, nil
		}
		if err != nil {
			return 0, err
		}
		v = next
	}
}

// pgxDSN convertit postgres://... en pgx5://... attendu par le driver.
func pgxDSN(databaseURL string) string {
	for _, prefix := range []string{"postgresql://", "postgres://"} {
		if len(databaseURL) > len(prefix) && databaseURL[:len(prefix)] == prefix {
			return "pgx5://" + databaseURL[len(prefix):]
		}
	}
	return databaseURL
}

// assertion de compilation : le driver pgx/v5 doit etre enregistre.
var _ = pgx.Postgres{}
