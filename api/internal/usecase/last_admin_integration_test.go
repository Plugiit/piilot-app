//go:build integration

package usecase_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/plugiit/piilot-app/api/internal/repository"
	"github.com/plugiit/piilot-app/api/internal/storage"
	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// Le dernier admin actif survit a deux retraits simultanes, desactivation,
// retrogradation ou demande d'effacement, dans n'importe quelle paire : les
// admins actifs sont verrouilles dans la transaction qui en retire un, le
// second retrait attend le premier, puis compte ce qu'il a laisse.
//
// Le test tourne dans une base jetable : il lui faut exactement deux admins
// actifs, ce qu'une base partagee avec les autres paquets ne garantit pas, et
// ses admins y feraient echouer au hasard les tests qui les comptent.
func TestDeuxRetraitsSimultanesLaissentUnAdmin(t *testing.T) {
	ctx := context.Background()
	pool := scratchPool(t)
	files, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	accounts := usecase.NewAccountService(pool, "https://piilot.test", false)
	erasures := usecase.NewRgpdErasureService(pool, files,
		usecase.NewDiscordService(pool, []byte("test-secret-test-secret-test-secret")),
		720*time.Hour, 0, slog.New(slog.NewJSONHandler(io.Discard, nil)))

	actor, _ := createUser(t, pool, "team")
	a, _ := createUser(t, pool, "admin")
	b, _ := createUser(t, pool, "admin")

	retraits := []struct {
		name string
		do   func(id uuid.UUID) error
	}{
		{"desactivation", func(id uuid.UUID) error { return accounts.Disable(ctx, actor, id) }},
		{"retrogradation", func(id uuid.UUID) error { return accounts.SetRole(ctx, actor, id, "team") }},
		{"effacement", func(id uuid.UUID) error {
			_, err := erasures.Request(ctx, &actor, usecase.RgpdSubjectUser, id)
			return err
		}},
	}
	for _, first := range retraits {
		for _, second := range retraits {
			t.Run(first.name+" et "+second.name, func(t *testing.T) {
				for round := range 10 {
					restoreAdmins(t, pool, a, b)

					start := make(chan struct{})
					errs := make([]error, 2)
					var wg sync.WaitGroup
					wg.Go(func() { <-start; errs[0] = first.do(a) })
					wg.Go(func() { <-start; errs[1] = second.do(b) })
					close(start)
					wg.Wait()

					var done, refused int
					for _, err := range errs {
						switch {
						case err == nil:
							done++
						case errors.Is(err, usecase.ErrLastAdmin):
							refused++
						default:
							t.Fatalf("tour %d : %v", round, err)
						}
					}
					if left := activeAdmins(t, pool); done != 1 || refused != 1 || left != 1 {
						t.Fatalf("tour %d : %d retrait(s), %d refus, %d admin(s) actif(s) ; attendu 1, 1 et 1",
							round, done, refused, left)
					}
				}
			})
		}
	}
}

// restoreAdmins remet les comptes en admins actifs, sans effacement en
// attente.
func restoreAdmins(t *testing.T, pool *pgxpool.Pool, ids ...uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DELETE FROM rgpd_erasures WHERE subject_id = ANY($1)`, ids); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET role = 'admin', disabled_at = NULL WHERE id = ANY($1)`, ids); err != nil {
		t.Fatal(err)
	}
}

func activeAdmins(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM users WHERE role = 'admin' AND disabled_at IS NULL AND deleted_at IS NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// scratchPool ouvre une base jetable, migree, supprimee avec le test.
func scratchPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Fatal("TEST_DATABASE_URL est obligatoire : ces tests exigent une vraie base (make up, puis make test-integration)")
	}
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })

	name := fmt.Sprintf("piilot_usecase_%d", time.Now().UnixNano())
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
	if err := repository.Migrate(u.String(), slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatalf("migration de la base jetable : %v", err)
	}

	pool, err := repository.NewPool(ctx, u.String(), repository.DefaultPoolConfig())
	if err != nil {
		t.Fatalf("ouverture du pool : %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}
