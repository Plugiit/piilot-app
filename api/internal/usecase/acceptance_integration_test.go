//go:build integration

// PV de recette : emission, reponse du client, reserves levees par leurs
// tickets, relances et recette tacite. Contre une vraie base : l'issue, la
// cloture et la garantie vivent dans des declencheurs.
package usecase_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/storage"
	"github.com/plugiit/piilot-app/api/internal/usecase"
)

const day = 24 * time.Hour

// clock est une horloge que le test avance a la main.
type clock struct{ at time.Time }

func (c *clock) now() time.Time { return c.at }

func newAcceptance(t *testing.T, pool *pgxpool.Pool) (*usecase.AcceptanceService, storage.Store, *clock) {
	t.Helper()
	files, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := usecase.NewAcceptanceService(pool, files, usecase.NewTicketService(pool, nil), nil)
	svc.SetMail("https://portail.piilot.test", true)
	c := &clock{at: time.Now().UTC().Truncate(time.Second)}
	svc.SetClock(c.now)
	return svc, files, c
}

// fileDeliverable depose un livrable dont la version courante est un fichier.
func fileDeliverable(t *testing.T, pool *pgxpool.Pool, files storage.Store, projectID uuid.UUID, title string, content []byte) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	key, size, err := files.Save(bytes.NewReader(content), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var attachmentID, deliverableID, versionID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO attachments (project_id, filename, content_type, size_bytes, storage_key)
		 VALUES ($1, 'maquette.pdf', 'application/pdf', $2, $3) RETURNING id`, projectID, size, key,
	).Scan(&attachmentID); err != nil {
		t.Fatalf("fichier du livrable : %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO deliverables (project_id, title) VALUES ($1, $2) RETURNING id`, projectID, title).Scan(&deliverableID); err != nil {
		t.Fatalf("livrable : %v", err)
	}
	if err := pool.QueryRow(ctx,
		// Un lien en plus du fichier : la suppression du projet emporte le
		// fichier, et une version sans l'un ni l'autre est refusee.
		`INSERT INTO deliverable_versions (deliverable_id, numero, attachment_id, url) VALUES ($1, 1, $2, 'https://preprod.exemple.test') RETURNING id`, deliverableID, attachmentID,
	).Scan(&versionID); err != nil {
		t.Fatalf("version du livrable : %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE deliverables SET current_version_id = $2 WHERE id = $1`, deliverableID, versionID); err != nil {
		t.Fatal(err)
	}
	return deliverableID
}

// issuedReport redige et emet un PV sur les livrables du projet.
func issuedReport(t *testing.T, svc *usecase.AcceptanceService, projectID, actor uuid.UUID) usecase.AcceptanceReportDetail {
	t.Helper()
	ctx := context.Background()
	draft, err := svc.Create(ctx, usecase.CreateAcceptanceInput{ProjectID: projectID, Actor: actor}, agency)
	if err != nil {
		t.Fatalf("brouillon du PV : %v", err)
	}
	if draft.Status != usecase.AcceptanceStatusDraft || draft.Numero != nil {
		t.Fatalf("le PV devait naitre en brouillon : %+v", draft)
	}
	issued, err := svc.Issue(ctx, draft.ID, actor, agency)
	if err != nil {
		t.Fatalf("emission du PV : %v", err)
	}
	return issued
}

// decideAsShown repond au PV comme le fait le portail : avec l'empreinte et
// la phrase qu'il a affichees.
func decideAsShown(t *testing.T, svc *usecase.AcceptanceService, userID, reportID uuid.UUID, outcome string, reservations []usecase.ReservationInput, reason string) (usecase.PortalAcceptanceReport, error) {
	t.Helper()
	page, err := svc.PortalGet(context.Background(), userID, reportID)
	if err != nil {
		t.Fatalf("lecture du PV : %v", err)
	}
	if page.Statements == nil {
		t.Fatal("le PV en attente doit porter ses phrases")
	}
	statement := map[string]string{
		usecase.AcceptanceWithout: page.Statements.Without,
		usecase.AcceptanceWith:    page.Statements.With,
		usecase.AcceptanceRefused: page.Statements.Refused,
	}[outcome]
	return svc.Decide(context.Background(), usecase.AcceptanceDecisionInput{
		UserID: userID, ReportID: reportID, Outcome: outcome, Reservations: reservations, Reason: reason,
		Sha256: page.Sha256, Statement: statement, IP: "203.0.113.9", UserAgent: "test",
	})
}

func countRows(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s : %v", sql, err)
	}
	return n
}

func TestUnPVAvecReservesOuvreSesTicketsEtSeClotALaLeveeDeLaDerniere(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc, files, clk := newAcceptance(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	content := pdf("maquette validee")
	maquette := fileDeliverable(t, pool, files, a.projectID, "Maquettes", content)
	if _, err := usecase.NewDeliverableService(pool, nil).Create(ctx, usecase.CreateDeliverableInput{
		ProjectID: a.projectID, Title: "Site en préproduction", URL: "https://preprod.exemple.test", CreatedBy: &admin,
	}); err != nil {
		t.Fatalf("livrable en lien : %v", err)
	}

	report := issuedReport(t, svc, a.projectID, admin)
	if report.Status != usecase.AcceptanceStatusPending || report.Numero == nil || *report.Numero != 1 || len(report.Items) != 2 {
		t.Fatalf("PV emis : %+v", report)
	}
	for _, item := range report.Items {
		if item.Deliverable.ID == maquette && item.Sha256 != fingerprint(content) {
			t.Fatalf("empreinte du fichier du livrable %q, attendu celle du fichier depose", item.Sha256)
		}
	}
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT content FROM acceptance_reports WHERE id = $1`, report.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != report.Sha256 {
		t.Fatal("l'empreinte du PV n'est pas celle de son contenu garde")
	}
	if len(report.Reminders) != 1 || report.Reminders[0].Rank != 0 || report.Reminders[0].RecipientCount != 1 {
		t.Fatalf("envoi d'emission : %+v", report.Reminders)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1 AND kind = 'acceptance_issued'`, a.email); n != 1 {
		t.Fatalf("e-mails d'emission : %d", n)
	}
	if p, c := pendingOf(t, pool, a.projectID); p != 1 || c != 1 {
		t.Fatalf("en attente du client : projet %d, client %d", p, c)
	}

	// Emis, il ne change plus.
	if _, err := pool.Exec(ctx, `UPDATE acceptance_reports SET title = 'autre' WHERE id = $1`, report.ID); err == nil {
		t.Fatal("un PV emis a change de titre")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM acceptance_reports WHERE id = $1`, report.ID); err == nil {
		t.Fatal("un PV emis a ete supprime")
	}

	clk.at = clk.at.Add(2 * day)
	decided, err := decideAsShown(t, svc, a.userID, report.ID, usecase.AcceptanceWith, []usecase.ReservationInput{
		{DeliverableID: &maquette, Description: "Le logo du pied de page est flou"},
		{Description: "Le formulaire de contact n'envoie rien"},
	}, "")
	if err != nil {
		t.Fatalf("reponse avec reserves : %v", err)
	}
	if decided.Status != usecase.AcceptanceStatusReserved || len(decided.Reservations) != 2 || decided.WarrantyEndsOn == nil {
		t.Fatalf("PV apres reponse : %+v", decided)
	}
	if decided.Decision == nil || !decided.Decision.Mine || decided.Decision.Outcome != usecase.AcceptanceWith {
		t.Fatalf("decision : %+v", decided.Decision)
	}
	if p, c := pendingOf(t, pool, a.projectID); p != 0 || c != 0 {
		t.Fatalf("apres reponse : projet %d, client %d", p, c)
	}
	if n := countRows(t, pool,
		`SELECT count(*) FROM tickets WHERE project_id = $1 AND tracker = 'anomalie' AND client_visible AND created_by = $2`,
		a.projectID, a.userID); n != 2 {
		t.Fatalf("tickets ouverts par les reserves : %d", n)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1 AND kind = 'acceptance_receipt' AND text_body LIKE '%' || $2 || '%'`, a.email, report.Sha256); n != 1 {
		t.Fatalf("recus : %d", n)
	}
	var starts, ends time.Time
	if err := pool.QueryRow(ctx, `SELECT warranty_starts_on, warranty_ends_on FROM projects WHERE id = $1`, a.projectID).Scan(&starts, &ends); err != nil {
		t.Fatalf("garantie du projet : %v", err)
	}
	if ends.Format(time.DateOnly) != *decided.WarrantyEndsOn || !ends.After(starts) {
		t.Fatalf("garantie du projet du %s au %s, PV jusqu'au %s", starts, ends, *decided.WarrantyEndsOn)
	}

	// Une reponse ne se donne qu'une fois, et la page n'en propose plus.
	if decided.Statements != nil || decided.TacitAt != nil {
		t.Fatalf("un PV tranche propose encore de repondre : %+v", decided.Statements)
	}
	if _, err := svc.Decide(ctx, usecase.AcceptanceDecisionInput{
		UserID: a.userID, ReportID: report.ID, Outcome: usecase.AcceptanceWithout, Sha256: report.Sha256, Statement: "x",
	}); !errors.Is(err, usecase.ErrAcceptanceDecided) {
		t.Fatalf("seconde reponse : %v", err)
	}

	// Dans l'ordre ou le client les a ecrites.
	if decided.Reservations[0].Description != "Le logo du pied de page est flou" {
		t.Fatalf("ordre des reserves : %q en premier", decided.Reservations[0].Description)
	}
	first, second := *decided.Reservations[0].Ticket, *decided.Reservations[1].Ticket

	// Une anomalie ouverte pendant la garantie est sous garantie.
	tickets := usecase.NewTicketService(pool, nil)
	detail, err := tickets.Get(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Warranty == nil || *detail.Warranty != usecase.TicketUnderWarranty {
		t.Fatalf("etiquette de garantie : %v", detail.Warranty)
	}

	// Le statut d'un ticket change par plusieurs chemins : le declencheur leve
	// la reserve quel que soit celui qui l'ecrit.
	if _, err := pool.Exec(ctx, `UPDATE tickets SET status = 'done' WHERE id = $1`, first.ID); err != nil {
		t.Fatal(err)
	}
	mid, err := svc.Get(ctx, report.ID, agency)
	if err != nil {
		t.Fatal(err)
	}
	if mid.Status != usecase.AcceptanceStatusReserved || mid.ReservationsOpen != 1 || mid.ClosedAt != nil {
		t.Fatalf("apres une reserve levee : %+v", mid)
	}
	if _, err := pool.Exec(ctx, `UPDATE tickets SET status = 'annule' WHERE id = $1`, second.ID); err != nil {
		t.Fatal(err)
	}
	closed, err := svc.Get(ctx, report.ID, agency)
	if err != nil {
		t.Fatal(err)
	}
	if closed.Status != usecase.AcceptanceStatusClosed || closed.ReservationsOpen != 0 || closed.ClosedAt == nil {
		t.Fatalf("apres la derniere reserve levee : %+v", closed)
	}
	how := map[uuid.UUID]string{}
	for _, r := range closed.Reservations {
		if r.LiftedHow != nil {
			how[r.Ticket.ID] = *r.LiftedHow
		}
	}
	if how[first.ID] != "corrigee" || how[second.ID] != "sans_suite" {
		t.Fatalf("levee des reserves : %v", how)
	}

	// La tache annonce la cloture, une fois.
	tick, err := svc.Tick(ctx)
	if err != nil || tick.Closures != 1 {
		t.Fatalf("annonce de la cloture : %+v, %v", tick, err)
	}
	if tick, err := svc.Tick(ctx); err != nil || tick.Closures != 0 {
		t.Fatalf("seconde annonce : %+v, %v", tick, err)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1 AND kind = 'acceptance_closed'`, a.email); n != 1 {
		t.Fatalf("e-mails de cloture : %d", n)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM notifications WHERE kind = 'acceptance_closed' AND project_id = $1 AND user_id = $2`, a.projectID, admin); n != 1 {
		t.Fatalf("notifications de cloture : %d", n)
	}

	// Un PV clos ne se rouvre pas : un ticket rouvert ensuite ne compte plus.
	if _, err := pool.Exec(ctx, `UPDATE tickets SET status = 'todo' WHERE id = $1`, first.ID); err != nil {
		t.Fatal(err)
	}
	again, err := svc.Get(ctx, report.ID, agency)
	if err != nil {
		t.Fatal(err)
	}
	if again.Status != usecase.AcceptanceStatusClosed || again.ReservationsOpen != 0 {
		t.Fatalf("un PV clos s'est rouvert : %+v", again)
	}
}

func TestLaRecetteTaciteTombeApresLesRelancesEtPasAvant(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	admin, _ := createUser(t, pool, "admin")

	t.Run("relances a l'heure", func(t *testing.T) {
		svc, files, clk := newAcceptance(t, pool)
		a := newPortalClient(t, pool)
		purgeEvidence(t, pool, a.projectID)
		fileDeliverable(t, pool, files, a.projectID, "Maquettes", pdf("maquette"))
		t0 := clk.at
		report := issuedReport(t, svc, a.projectID, admin)
		if report.TacitAt == nil || !report.TacitAt.Equal(t0.Add(15*day)) || report.NextReminderAt == nil || !report.NextReminderAt.Equal(t0.Add(5*day)) {
			t.Fatalf("echeances annoncees : relance %v, tacite %v", report.NextReminderAt, report.TacitAt)
		}

		step := func(at time.Duration, reminders, tacit int) {
			t.Helper()
			clk.at = t0.Add(at)
			got, err := svc.Tick(ctx)
			if err != nil {
				t.Fatalf("passage a J+%v : %v", at, err)
			}
			if got.Reminders != reminders || got.Tacit != tacit {
				t.Fatalf("passage a %v : %+v, attendu %d relance(s) et %d tacite(s)", at, got, reminders, tacit)
			}
		}
		step(5*day-time.Minute, 0, 0)
		step(5*day, 1, 0)
		step(5*day+time.Hour, 0, 0)
		step(10*day, 1, 0)
		step(15*day-time.Minute, 0, 0)
		step(15*day, 0, 1)
		step(16*day, 0, 0)

		got, err := svc.Get(ctx, report.ID, agency)
		if err != nil {
			t.Fatal(err)
		}
		if got.Outcome == nil || *got.Outcome != usecase.AcceptanceTacit || got.Status != usecase.AcceptanceStatusClosed {
			t.Fatalf("PV repute accepte : %+v", got)
		}
		// La date du PV est la date seuil, pas l'heure de passage de la tache.
		if got.DecidedAt == nil || !got.DecidedAt.Equal(t0.Add(15*day)) || got.WarrantyEndsOn == nil {
			t.Fatalf("date du PV %v, garantie %v", got.DecidedAt, got.WarrantyEndsOn)
		}
		if len(got.Reminders) != 3 {
			t.Fatalf("envois inscrits : %d, attendu l'emission et deux relances", len(got.Reminders))
		}
		if n := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1 AND kind = 'acceptance_reminder'`, a.email); n != 2 {
			t.Fatalf("relances envoyees : %d", n)
		}
		if n := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1 AND kind = 'acceptance_tacit'`, a.email); n != 1 {
			t.Fatalf("e-mails de recette tacite : %d", n)
		}
		if n := countRows(t, pool, `SELECT count(*) FROM audit_log WHERE action = 'acceptance.tacit' AND target_id = $1 AND actor_id IS NULL`, report.ID.String()); n != 1 {
			t.Fatalf("journal de la recette tacite : %d", n)
		}

		// Un PV tacite est une preuve : le client est sous conservation.
		erasures := usecase.NewRgpdErasureService(pool, files, usecase.NewDiscordService(pool, []byte("test-secret-test-secret-test-secret")), time.Hour, 0, slog.New(slog.NewTextHandler(io.Discard, nil)))
		erasures.SetEvidenceRetention(evidenceRetention)
		if _, err := erasures.Request(ctx, &admin, usecase.RgpdSubjectClient, a.clientID); !errors.Is(err, usecase.ErrEvidenceRetained) {
			t.Fatalf("effacement d'un client au PV tacite : %v", err)
		}
	})

	t.Run("tache en retard", func(t *testing.T) {
		svc, files, clk := newAcceptance(t, pool)
		a := newPortalClient(t, pool)
		purgeEvidence(t, pool, a.projectID)
		fileDeliverable(t, pool, files, a.projectID, "Maquettes", pdf("maquette"))
		t0 := clk.at
		report := issuedReport(t, svc, a.projectID, admin)

		// Arretee vingt jours : les relances partent espacees de 24 h, et la
		// recette tacite attend 48 h apres la derniere.
		for _, s := range []struct {
			at                time.Duration
			reminders, tacits int
		}{
			{20 * day, 1, 0}, {20*day + time.Hour, 0, 0}, {21 * day, 1, 0}, {23*day - time.Minute, 0, 0}, {23 * day, 0, 1},
		} {
			clk.at = t0.Add(s.at)
			got, err := svc.Tick(ctx)
			if err != nil || got.Reminders != s.reminders || got.Tacit != s.tacits {
				t.Fatalf("passage a %v : %+v, %v", s.at, got, err)
			}
		}
		got, err := svc.Get(ctx, report.ID, agency)
		if err != nil {
			t.Fatal(err)
		}
		if got.DecidedAt == nil || !got.DecidedAt.Equal(t0.Add(23*day)) {
			t.Fatalf("date du PV %v, attendu J+23", got.DecidedAt)
		}
	})
}

func TestPasDeRecetteTaciteSansDestinataireNiEnvoi(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	admin, _ := createUser(t, pool, "admin")

	t.Run("compte du portail desactive", func(t *testing.T) {
		svc, files, clk := newAcceptance(t, pool)
		a := newPortalClient(t, pool)
		purgeEvidence(t, pool, a.projectID)
		fileDeliverable(t, pool, files, a.projectID, "Maquettes", pdf("maquette"))
		t0 := clk.at
		report := issuedReport(t, svc, a.projectID, admin)
		if _, err := pool.Exec(ctx, `UPDATE users SET disabled_at = now() WHERE id = $1`, a.userID); err != nil {
			t.Fatal(err)
		}
		for _, at := range []time.Duration{5 * day, 10 * day, 30 * day, 60 * day} {
			clk.at = t0.Add(at)
			if got, err := svc.Tick(ctx); err != nil || got.Reminders != 0 || got.Tacit != 0 {
				t.Fatalf("passage a %v sans destinataire : %+v, %v", at, got, err)
			}
		}
		got, err := svc.Get(ctx, report.ID, agency)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != usecase.AcceptanceStatusPending || got.TacitBlocked != usecase.TacitBlockedNoRecipient {
			t.Fatalf("PV sans destinataire : statut %q, blocage %q", got.Status, got.TacitBlocked)
		}
	})

	t.Run("envoi non configure", func(t *testing.T) {
		svc, files, clk := newAcceptance(t, pool)
		svc.SetMail("https://portail.piilot.test", false)
		a := newPortalClient(t, pool)
		purgeEvidence(t, pool, a.projectID)
		fileDeliverable(t, pool, files, a.projectID, "Maquettes", pdf("maquette"))
		t0 := clk.at
		report := issuedReport(t, svc, a.projectID, admin)
		if len(report.Reminders) != 0 || report.TacitBlocked != usecase.TacitBlockedMail {
			t.Fatalf("sans envoi : envois %d, blocage %q", len(report.Reminders), report.TacitBlocked)
		}
		// Le portail n'annonce pas une recette tacite qui ne viendra pas.
		page, err := svc.PortalGet(ctx, a.userID, report.ID)
		if err != nil || page.TacitAt != nil || page.Statements == nil {
			t.Fatalf("page du portail sans envoi : echeance %v, %v", page.TacitAt, err)
		}
		clk.at = t0.Add(60 * day)
		if got, err := svc.Tick(ctx); err != nil || got.Reminders != 0 || got.Tacit != 0 {
			t.Fatalf("passage sans envoi : %+v, %v", got, err)
		}
	})
}

func TestLEmissionExigeUnDestinataireEtDesLivrablesAJour(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc, files, _ := newAcceptance(t, pool)
	admin, _ := createUser(t, pool, "admin")

	// Sans compte du portail, personne pour recevoir le PV.
	lonely := newProject(t, pool, 0)
	fileDeliverable(t, pool, files, lonely, "Maquettes", pdf("maquette"))
	draft, err := svc.Create(ctx, usecase.CreateAcceptanceInput{ProjectID: lonely, Actor: admin}, agency)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Issue(ctx, draft.ID, admin, agency); !errors.Is(err, usecase.ErrNoPortalRecipient) {
		t.Fatalf("emission sans compte du portail : %v", err)
	}
	if err := svc.Delete(ctx, draft.ID); err != nil {
		t.Fatalf("suppression du brouillon : %v", err)
	}

	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)
	maquette := fileDeliverable(t, pool, files, a.projectID, "Maquettes", pdf("maquette v1"))
	draft, err = svc.Create(ctx, usecase.CreateAcceptanceInput{ProjectID: a.projectID, Actor: admin}, agency)
	if err != nil {
		t.Fatal(err)
	}

	// Les conditions sont verifiees : une relance trop pres de l'echeance.
	days := []int{5, 14}
	if _, err := svc.Update(ctx, draft.ID, usecase.UpdateAcceptanceInput{ReminderDays: &days}, agency); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("relance a J+14 pour une recette tacite a J+15 : %v", err)
	}

	// Une version arrivee apres le brouillon : l'emission le dit.
	key, size, err := files.Save(bytes.NewReader(pdf("maquette v2")), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var version uuid.UUID
	if err := pool.QueryRow(ctx,
		`WITH a AS (INSERT INTO attachments (project_id, filename, content_type, size_bytes, storage_key) VALUES ($1, 'v2.pdf', 'application/pdf', $2, $3) RETURNING id)
		 INSERT INTO deliverable_versions (deliverable_id, numero, attachment_id, url) SELECT $4, 2, a.id, 'https://preprod.exemple.test' FROM a RETURNING id`,
		a.projectID, size, key, maquette,
	).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE deliverables SET current_version_id = $2 WHERE id = $1`, maquette, version); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Issue(ctx, draft.ID, admin, agency); !errors.Is(err, usecase.ErrDeliverableChanged) {
		t.Fatalf("emission sur une version perimee : %v", err)
	}
	items := []uuid.UUID{maquette}
	updated, err := svc.Update(ctx, draft.ID, usecase.UpdateAcceptanceInput{Items: &items}, agency)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Items) != 1 || updated.Items[0].Version != 2 || updated.Items[0].Outdated {
		t.Fatalf("livrables remis a jour : %+v", updated.Items)
	}
	issued, err := svc.Issue(ctx, draft.ID, admin, agency)
	if err != nil {
		t.Fatalf("emission : %v", err)
	}

	// Un seul PV en attente par projet.
	second, err := svc.Create(ctx, usecase.CreateAcceptanceInput{ProjectID: a.projectID, Actor: admin}, agency)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Issue(ctx, second.ID, admin, agency); !errors.Is(err, usecase.ErrAcceptancePending) {
		t.Fatalf("second PV en attente : %v", err)
	}
	if _, err := svc.Update(ctx, issued.ID, usecase.UpdateAcceptanceInput{Items: &items}, agency); !errors.Is(err, usecase.ErrAcceptanceIssued) {
		t.Fatalf("modification d'un PV emis : %v", err)
	}
}

func TestLaReponseDuClientVerifieCeQuIlAVuEtUnRefusSeRemplace(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc, files, _ := newAcceptance(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)
	other := newPortalClient(t, pool)
	fileDeliverable(t, pool, files, a.projectID, "Maquettes", pdf("maquette"))
	report := issuedReport(t, svc, a.projectID, admin)

	// Un PV d'un autre client n'existe pas.
	if _, err := svc.PortalGet(ctx, other.userID, report.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("PV d'un autre client : %v", err)
	}

	page, err := svc.PortalGet(ctx, a.userID, report.ID)
	if err != nil {
		t.Fatal(err)
	}
	wrong := []usecase.AcceptanceDecisionInput{
		{Sha256: fingerprint([]byte("autre")), Statement: page.Statements.Without},
		{Sha256: page.Sha256, Statement: page.Statements.With},
	}
	for i, in := range wrong {
		in.UserID, in.ReportID, in.Outcome = a.userID, report.ID, usecase.AcceptanceWithout
		if _, err := svc.Decide(ctx, in); !errors.Is(err, usecase.ErrDocumentVersionChanged) {
			t.Fatalf("reponse %d sur ce qui n'a pas ete vu : %v", i, err)
		}
	}
	if _, err := decideAsShown(t, svc, a.userID, report.ID, usecase.AcceptanceRefused, nil, "  "); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("refus sans motif : %v", err)
	}
	if _, err := decideAsShown(t, svc, a.userID, report.ID, usecase.AcceptanceWith, nil, ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("reserves sans reserve : %v", err)
	}

	refused, err := decideAsShown(t, svc, a.userID, report.ID, usecase.AcceptanceRefused, nil, "Le site ne s'affiche pas sur mobile")
	if err != nil {
		t.Fatalf("refus : %v", err)
	}
	if refused.Status != usecase.AcceptanceStatusRefused || refused.WarrantyEndsOn != nil || refused.Decision.Reason == "" {
		t.Fatalf("PV refuse : %+v", refused)
	}
	var warranty *time.Time
	if err := pool.QueryRow(ctx, `SELECT warranty_ends_on FROM projects WHERE id = $1`, a.projectID).Scan(&warranty); err != nil || warranty != nil {
		t.Fatalf("un refus ouvre une garantie : %v, %v", warranty, err)
	}

	next, err := svc.Create(ctx, usecase.CreateAcceptanceInput{ProjectID: a.projectID, Actor: admin}, agency)
	if err != nil {
		t.Fatal(err)
	}
	if next.ReplacesID == nil || *next.ReplacesID != report.ID {
		t.Fatalf("le PV suivant remplace le refuse : %v", next.ReplacesID)
	}
}

func TestLEffacementDUnClientEmporteSesPVQuandIlEstForce(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc, files, _ := newAcceptance(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)
	fileDeliverable(t, pool, files, a.projectID, "Maquettes", pdf("maquette"))
	report := issuedReport(t, svc, a.projectID, admin)
	if _, err := decideAsShown(t, svc, a.userID, report.ID, usecase.AcceptanceWith, []usecase.ReservationInput{{Description: "Une coquille"}}, ""); err != nil {
		t.Fatal(err)
	}

	erasures := usecase.NewRgpdErasureService(pool, files, usecase.NewDiscordService(pool, []byte("test-secret-test-secret-test-secret")), time.Hour, 0, slog.New(slog.NewTextHandler(io.Discard, nil)))
	erasures.SetEvidenceRetention(evidenceRetention)
	item, err := erasures.RequestOverridingEvidence(ctx, &admin, usecase.RgpdSubjectClient, a.clientID, "Demande écrite du client, litige clos")
	if err != nil {
		t.Fatalf("effacement force : %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE rgpd_erasures SET scheduled_for = now() - interval '1 minute' WHERE id = $1`, item.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		worked, err := erasures.Execute(ctx)
		if err != nil {
			t.Fatalf("execution de l'effacement : %v", err)
		}
		if !worked {
			break
		}
	}

	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM rgpd_erasures WHERE id = $1`, item.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != usecase.RgpdErasureDone {
		t.Fatalf("effacement : statut %q", status)
	}
	for name, sql := range map[string]string{
		"PV":       `SELECT count(*) FROM acceptance_reports WHERE id = $1`,
		"accuses":  `SELECT count(*) FROM acknowledgements WHERE acceptance_report_id = $1`,
		"reserves": `SELECT count(*) FROM acceptance_reservations WHERE report_id = $1`,
		"envois":   `SELECT count(*) FROM acceptance_report_reminders WHERE report_id = $1`,
	} {
		if n := countRows(t, pool, sql, report.ID); n != 0 {
			t.Errorf("%s : %d ligne(s) restante(s)", name, n)
		}
	}
}

func TestLaPurgeRetireLesDestinatairesDesRelancesAnciennes(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc, files, _ := newAcceptance(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)
	fileDeliverable(t, pool, files, a.projectID, "Maquettes", pdf("maquette"))
	report := issuedReport(t, svc, a.projectID, admin)

	if _, err := pool.Exec(ctx, `UPDATE acceptance_report_reminders SET sent_at = now() - interval '7 years' WHERE report_id = $1`, report.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := newDocuments(t, pool).PurgeEvidence(ctx); err != nil {
		t.Fatalf("purge : %v", err)
	}
	var recipients []string
	var count int
	if err := pool.QueryRow(ctx, `SELECT recipients, recipient_count FROM acceptance_report_reminders WHERE report_id = $1 AND rank = 0`, report.ID).Scan(&recipients, &count); err != nil {
		t.Fatal(err)
	}
	if len(recipients) != 0 || count != 1 {
		t.Fatalf("apres la purge : destinataires %v, nombre %d", recipients, count)
	}
}
