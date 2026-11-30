//go:build integration

// Un PV clos valide les livrables qu'il recette (1.7.1) : meme trace qu'une
// validation par le client, une seule fois, par les trois chemins de la
// cloture.
package usecase_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// versionState lit la decision de la version courante d'un livrable.
type versionState struct {
	decision  string
	decidedBy *uuid.UUID
	report    *uuid.UUID
	decidedAt *time.Time
}

func currentVersion(t *testing.T, pool *pgxpool.Pool, deliverableID uuid.UUID) versionState {
	t.Helper()
	var s versionState
	if err := pool.QueryRow(context.Background(), `
		SELECT v.decision, v.decided_by, v.decided_by_report, v.decided_at
		FROM deliverables d JOIN deliverable_versions v ON v.id = d.current_version_id
		WHERE d.id = $1`, deliverableID,
	).Scan(&s.decision, &s.decidedBy, &s.report, &s.decidedAt); err != nil {
		t.Fatalf("version courante : %v", err)
	}
	return s
}

// traces compte, pour un livrable, ce qu'une validation laisse derriere elle.
func traces(t *testing.T, pool *pgxpool.Pool, deliverableID uuid.UUID) (notifications, audits, events int) {
	t.Helper()
	notifications = countRows(t, pool, `SELECT count(*) FROM notifications
		WHERE kind = 'deliverable_validated' AND deliverable_id = $1 AND payload ? 'report_numero'`, deliverableID)
	audits = countRows(t, pool, `SELECT count(*) FROM audit_log
		WHERE action = 'acceptance.deliverable_validated' AND target_id = $1`, deliverableID.String())
	events = countRows(t, pool, `SELECT count(*) FROM client_interactions i
		JOIN deliverables d ON d.project_id = i.project_id AND d.id = $1
		WHERE i.kind = 'deliverable_validated' AND i.payload ? 'report_numero' AND i.payload->>'title' = d.title`, deliverableID)
	return notifications, audits, events
}

func TestUnPVAccepteSansReservesValideSesLivrablesEnAttente(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc, files, clk := newAcceptance(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)
	deliverables := usecase.NewDeliverableService(pool, nil)

	pending := fileDeliverable(t, pool, files, a.projectID, "Maquettes", pdf("maquettes"))
	// Deja valide par le client : sa decision ne se reecrit pas.
	validated := fileDeliverable(t, pool, files, a.projectID, "Charte graphique", pdf("charte"))
	if _, err := deliverables.Decide(ctx, validated, "valide", "", &a.userID); err != nil {
		t.Fatalf("validation par le client : %v", err)
	}
	before := currentVersion(t, pool, validated)

	report := issuedReport(t, svc, a.projectID, admin)
	if len(report.Items) != 2 {
		t.Fatalf("livrables recettes : %d", len(report.Items))
	}
	clk.at = clk.at.Add(day)
	decided, err := decideAsShown(t, svc, a.userID, report.ID, usecase.AcceptanceWithout, nil, "")
	if err != nil || decided.ClosedAt == nil {
		t.Fatalf("acceptation sans reserves : %+v, %v", decided.ClosedAt, err)
	}

	got := currentVersion(t, pool, pending)
	if got.decision != "valide" || got.report == nil || *got.report != report.ID ||
		got.decidedBy == nil || *got.decidedBy != a.userID || got.decidedAt == nil || !got.decidedAt.Equal(*decided.ClosedAt) {
		t.Fatalf("livrable en attente apres le PV : %+v", got)
	}
	if n, au, ev := traces(t, pool, pending); n != 1 || au != 1 || ev != 1 {
		t.Fatalf("trace du livrable valide par le PV : %d notification(s), %d audit(s), %d evenement(s)", n, au, ev)
	}

	after := currentVersion(t, pool, validated)
	if after.report != nil || !after.decidedAt.Equal(*before.decidedAt) {
		t.Fatalf("un livrable deja valide a bouge : %+v", after)
	}
	if n, au, ev := traces(t, pool, validated); n+au+ev != 0 {
		t.Fatalf("trace sur un livrable deja valide : %d, %d, %d", n, au, ev)
	}

	// L'ecran des livrables dit l'origine, la liste comme le fil des versions.
	item, err := deliverables.Get(ctx, pending)
	if err != nil || item.Status != "valide" || item.Version == nil || item.Version.ReportNumero == nil || *item.Version.ReportNumero != 1 {
		t.Fatalf("fiche du livrable : %+v, %v", item.Version, err)
	}
	entries, err := deliverables.Versions(ctx, pending)
	if err != nil || len(entries) != 1 || entries[0].ReportNumero == nil || *entries[0].ReportNumero != 1 {
		t.Fatalf("fil des versions : %+v, %v", entries, err)
	}
}

func TestUneVersionEnRetoursLeResteALaClotureDuPV(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc, files, clk := newAcceptance(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)
	deliverables := usecase.NewDeliverableService(pool, nil)

	pending := fileDeliverable(t, pool, files, a.projectID, "Maquettes", pdf("maquettes"))
	feedback := fileDeliverable(t, pool, files, a.projectID, "Charte graphique", pdf("charte"))
	if _, err := deliverables.Decide(ctx, feedback, "retours", "Le bleu est trop sombre", &a.userID); err != nil {
		t.Fatalf("retours du client : %v", err)
	}
	before := currentVersion(t, pool, feedback)

	report := issuedReport(t, svc, a.projectID, admin)
	clk.at = clk.at.Add(day)
	if _, err := decideAsShown(t, svc, a.userID, report.ID, usecase.AcceptanceWithout, nil, ""); err != nil {
		t.Fatalf("acceptation sans reserves : %v", err)
	}

	after := currentVersion(t, pool, feedback)
	if after.decision != "retours" || after.report != nil || !after.decidedAt.Equal(*before.decidedAt) {
		t.Fatalf("une version en retours a ete reecrite : %+v", after)
	}
	if n, au, ev := traces(t, pool, feedback); n+au+ev != 0 {
		t.Fatalf("trace sur une version en retours : %d, %d, %d", n, au, ev)
	}
	if got := currentVersion(t, pool, pending); got.decision != "valide" {
		t.Fatalf("le livrable en attente n'a pas ete valide : %+v", got)
	}

	// L'ecran du PV clos voit ce qui reste en retours.
	closed, err := svc.Get(ctx, report.ID, agency)
	if err != nil {
		t.Fatal(err)
	}
	decisions := map[uuid.UUID]string{}
	for _, item := range closed.Items {
		decisions[item.Deliverable.ID] = item.Decision
	}
	if decisions[pending] != "valide" || decisions[feedback] != "retours" {
		t.Fatalf("decisions des livrables du PV : %v", decisions)
	}
}

func TestUnPVAvecReservesValideSesLivrablesALaLeveeDeLaDerniere(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc, files, clk := newAcceptance(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	maquette := fileDeliverable(t, pool, files, a.projectID, "Maquettes", pdf("maquettes"))
	report := issuedReport(t, svc, a.projectID, admin)
	clk.at = clk.at.Add(day)
	decided, err := decideAsShown(t, svc, a.userID, report.ID, usecase.AcceptanceWith, []usecase.ReservationInput{
		{DeliverableID: &maquette, Description: "Le logo du pied de page est flou"},
	}, "")
	if err != nil || len(decided.Reservations) != 1 {
		t.Fatalf("reponse avec reserves : %v", err)
	}
	if got := currentVersion(t, pool, maquette); got.decision != "en_attente" {
		t.Fatalf("valide avant la levee de la reserve : %+v", got)
	}

	// La reserve se leve par le statut de son ticket, quel que soit le chemin :
	// la decision est posee aussitot, la trace part avec l'annonce.
	if _, err := pool.Exec(ctx, `UPDATE tickets SET status = 'done' WHERE id = $1`, decided.Reservations[0].Ticket.ID); err != nil {
		t.Fatal(err)
	}
	got := currentVersion(t, pool, maquette)
	if got.decision != "valide" || got.report == nil || *got.report != report.ID || got.decidedBy == nil || *got.decidedBy != a.userID {
		t.Fatalf("livrable a la cloture : %+v", got)
	}
	if n, au, ev := traces(t, pool, maquette); n+au+ev != 0 {
		t.Fatalf("trace avant l'annonce : %d, %d, %d", n, au, ev)
	}
	if tick, err := svc.Tick(ctx); err != nil || tick.Closures != 1 {
		t.Fatalf("annonce de la cloture : %+v, %v", tick, err)
	}
	if n, au, ev := traces(t, pool, maquette); n != 1 || au != 1 || ev != 1 {
		t.Fatalf("trace a l'annonce : %d, %d, %d", n, au, ev)
	}
	if _, err := svc.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if n, au, ev := traces(t, pool, maquette); n != 1 || au != 1 || ev != 1 {
		t.Fatalf("trace apres un second passage : %d, %d, %d", n, au, ev)
	}
}

func TestUnPVReputeAccepteValideLaVersionRecetteeSansAuteur(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc, files, clk := newAcceptance(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)
	deliverables := usecase.NewDeliverableService(pool, nil)

	maquette := fileDeliverable(t, pool, files, a.projectID, "Maquettes", pdf("maquettes"))
	t0 := clk.at
	report := issuedReport(t, svc, a.projectID, admin)
	var recetted uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT current_version_id FROM deliverables WHERE id = $1`, maquette).Scan(&recetted); err != nil {
		t.Fatal(err)
	}

	// Une version deposee apres l'emission n'est pas celle que le PV recette.
	if _, err := deliverables.Submit(ctx, maquette, "https://preprod.exemple.test/v2", &admin); err != nil {
		t.Fatalf("seconde version : %v", err)
	}

	for _, at := range []time.Duration{5 * day, 10 * day, 15 * day} {
		clk.at = t0.Add(at)
		if _, err := svc.Tick(ctx); err != nil {
			t.Fatalf("passage a %v : %v", at, err)
		}
	}
	closed, err := svc.Get(ctx, report.ID, agency)
	if err != nil || closed.Outcome == nil || *closed.Outcome != usecase.AcceptanceTacit {
		t.Fatalf("recette tacite : %+v, %v", closed.Outcome, err)
	}

	var decision string
	var decidedBy, byReport *uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT decision, decided_by, decided_by_report FROM deliverable_versions WHERE id = $1`, recetted).
		Scan(&decision, &decidedBy, &byReport); err != nil {
		t.Fatal(err)
	}
	if decision != "valide" || decidedBy != nil || byReport == nil || *byReport != report.ID {
		t.Fatalf("version recettee : %s, auteur %v, PV %v", decision, decidedBy, byReport)
	}
	if got := currentVersion(t, pool, maquette); got.decision != "en_attente" {
		t.Fatalf("la version deposee apres le PV a ete validee : %+v", got)
	}
	if n, au, ev := traces(t, pool, maquette); n != 1 || au != 1 || ev != 1 {
		t.Fatalf("trace de la recette tacite : %d, %d, %d", n, au, ev)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM audit_log
		WHERE action = 'acceptance.deliverable_validated' AND target_id = $1 AND actor_id IS NULL`, maquette.String()); n != 1 {
		t.Fatalf("audit sans auteur : %d", n)
	}
}
