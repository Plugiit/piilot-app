//go:build integration

// Avenants : partis d'un ticket evolution, chiffres sous budgets.read, emis,
// tranches par le client, reportes une fois sur le projet.
package usecase_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// team voit qu'un avenant existe et ou il en est, pas son montant (D1).
var team = usecase.DocumentAccess{}

func newAmendments(pool *pgxpool.Pool) *usecase.AmendmentService {
	svc := usecase.NewAmendmentService(pool, nil)
	svc.SetMail("https://portail.piilot.test", true)
	return svc
}

func newTicket(t *testing.T, pool *pgxpool.Pool, projectID, actor uuid.UUID, tracker string) uuid.UUID {
	t.Helper()
	ticket, err := usecase.NewTicketService(pool, nil).Create(context.Background(), usecase.CreateTicketInput{
		ProjectID: projectID, Subject: "Ajouter une page Carrières", Description: "Une page avec les offres d'emploi.",
		Tracker: tracker, Priority: "normal", CreatedBy: &actor,
	})
	if err != nil {
		t.Fatalf("ticket %s : %v", tracker, err)
	}
	return ticket.ID
}

func TestUnAvenantChiffreEstAccepteEtReporteUneFois(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc := newAmendments(pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)
	ticketID := newTicket(t, pool, a.projectID, admin, "evolution")
	if _, err := pool.Exec(ctx, `UPDATE tickets SET client_visible = true WHERE id = $1`, ticketID); err != nil {
		t.Fatal(err)
	}

	// L'equipe redige depuis la demande du client, sans voir ni ecrire de
	// montant.
	draft, err := svc.CreateFromTicket(ctx, ticketID, admin, team)
	if err != nil {
		t.Fatalf("brouillon : %v", err)
	}
	if draft.Status != usecase.AmendmentStatusDraft || draft.Title != "Ajouter une page Carrières" || draft.Scope == "" || !draft.BudgetHidden {
		t.Fatalf("brouillon : %+v", draft)
	}
	if _, err := svc.Update(ctx, draft.ID, usecase.UpdateAmendmentInput{AmountCents: ptr(int64(125000))}, team); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("montant sans budgets.read : %v", err)
	}

	// L'admin chiffre et emet.
	if _, err := svc.Update(ctx, draft.ID, usecase.UpdateAmendmentInput{
		AmountCents: ptr(int64(125000)), HoursAdded: ptr(12.0), DelayDays: ptr(10),
	}, agency); err != nil {
		t.Fatalf("chiffrage : %v", err)
	}
	if _, err := svc.Issue(ctx, draft.ID, admin, team); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("emission sans budgets.read : %v", err)
	}
	issued, err := svc.Issue(ctx, draft.ID, admin, agency)
	if err != nil {
		t.Fatalf("emission : %v", err)
	}
	if issued.Status != usecase.AmendmentStatusPending || issued.Numero == nil || *issued.Numero != 1 || issued.Sha256 == "" {
		t.Fatalf("avenant emis : %+v", issued)
	}
	// Le contenu fige porte un alea : l'empreinte ne se retrouve pas en
	// essayant les montants. Le ticket, visible du client, y est cite.
	if n := countRows(t, pool, `SELECT count(*) FROM project_amendments
		WHERE id = $1 AND length(convert_from(content, 'UTF8')::jsonb->>'nonce') = 32
		  AND convert_from(content, 'UTF8')::jsonb ? 'ticket'`, draft.ID); n != 1 {
		t.Fatal("contenu fige sans alea ou sans ticket")
	}
	if p, _ := pendingOf(t, pool, a.projectID); p != 1 {
		t.Fatalf("en attente du client : %d", p)
	}
	if _, err := svc.Update(ctx, draft.ID, usecase.UpdateAmendmentInput{Title: ptr("autre")}, agency); !errors.Is(err, usecase.ErrAmendmentIssued) {
		t.Fatalf("modification d'un avenant emis : %v", err)
	}

	// L'equipe ne voit jamais le montant, ni dans l'avenant ni dans le ticket.
	seen, err := svc.Get(ctx, draft.ID, team)
	if err != nil || seen.AmountCents != nil || seen.HoursAdded != nil {
		t.Fatalf("avenant vu par l'equipe : montant %v, heures %v, %v", seen.AmountCents, seen.HoursAdded, err)
	}
	ticket, err := usecase.NewTicketService(pool, nil).Get(ctx, ticketID)
	if err != nil || len(ticket.Amendments) != 1 {
		t.Fatalf("avenants du ticket : %+v, %v", ticket.Amendments, err)
	}
	ticket.HideBudget()
	if ticket.Amendments[0].AmountCents != nil {
		t.Fatal("le montant reste dans la fiche du ticket sans budgets.read")
	}

	// Le client voit le sien, et repond avec ce qu'il a vu.
	page, err := svc.PortalGet(ctx, a.userID, draft.ID)
	if err != nil || page.AmountCents != 125000 || page.Statements == nil {
		t.Fatalf("page du portail : %+v, %v", page, err)
	}
	if _, err := svc.Decide(ctx, usecase.AmendmentDecisionInput{
		UserID: a.userID, AmendmentID: draft.ID, Decision: usecase.AmendmentAccepted, Sha256: page.Sha256, Statement: page.Statements.Refuse,
	}); !errors.Is(err, usecase.ErrDocumentVersionChanged) {
		t.Fatalf("phrase d'une autre reponse : %v", err)
	}
	accepted, err := svc.Decide(ctx, usecase.AmendmentDecisionInput{
		UserID: a.userID, AmendmentID: draft.ID, Decision: usecase.AmendmentAccepted, Sha256: page.Sha256,
		Statement: page.Statements.Accept, IP: "203.0.113.5",
	})
	if err != nil || accepted.Status != usecase.AmendmentStatusAccepted || accepted.Decision == nil || !accepted.Decision.Mine {
		t.Fatalf("acceptation : %+v, %v", accepted, err)
	}
	if p, _ := pendingOf(t, pool, a.projectID); p != 0 {
		t.Fatalf("en attente apres reponse : %d", p)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1 AND kind = 'amendment_receipt'`, a.email); n != 1 {
		t.Fatalf("recus : %d", n)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM notifications WHERE kind = 'amendment_decided' AND user_id = $1`, admin); n != 1 {
		t.Fatalf("notifications : %d", n)
	}
	seen, err = svc.Get(ctx, draft.ID, team)
	if err != nil || seen.Decision == nil || seen.Decision.Statement != "" {
		t.Fatalf("la phrase porte le montant, l'equipe ne la lit pas : %+v, %v", seen.Decision, err)
	}

	// Le report : une fois, par qui voit les budgets.
	due := time.Date(2027, 3, 4, 0, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `UPDATE projects SET due_on = $2, hours_sold = 20 WHERE id = $1`, a.projectID, due); err != nil {
		t.Fatal(err)
	}
	preview, err := svc.Get(ctx, draft.ID, agency)
	if err != nil || preview.Apply == nil || preview.Apply.HoursSoldAfter != 32 || preview.Apply.DueOnAfter == nil || *preview.Apply.DueOnAfter != "2027-03-14" {
		t.Fatalf("report propose : %+v, %v", preview.Apply, err)
	}
	if _, err := svc.Apply(ctx, draft.ID, admin, team); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("report sans budgets.read : %v", err)
	}
	applied, err := svc.Apply(ctx, draft.ID, admin, agency)
	if err != nil || applied.AppliedAt == nil || applied.Apply != nil {
		t.Fatalf("report : %+v, %v", applied, err)
	}
	var hours float64
	var dueOn time.Time
	if err := pool.QueryRow(ctx, `SELECT hours_sold, due_on FROM projects WHERE id = $1`, a.projectID).Scan(&hours, &dueOn); err != nil {
		t.Fatal(err)
	}
	if hours != 32 || dueOn.Format(time.DateOnly) != "2027-03-14" {
		t.Fatalf("projet apres report : %v h, echeance %s", hours, dueOn.Format(time.DateOnly))
	}
	if _, err := svc.Apply(ctx, draft.ID, admin, agency); !errors.Is(err, usecase.ErrAmendmentNotApplicable) {
		t.Fatalf("second report : %v", err)
	}
}

func TestUnAvenantPartDUneEvolutionSEmetChiffreEtSeRetire(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc := newAmendments(pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	bug := newTicket(t, pool, a.projectID, admin, "anomalie")
	if _, err := svc.CreateFromTicket(ctx, bug, admin, agency); !errors.Is(err, usecase.ErrTicketNotEvolution) {
		t.Fatalf("avenant sur une anomalie : %v", err)
	}

	// Un ticket ouvert par l'equipe reste interne : rien n'en est repris.
	ticketID := newTicket(t, pool, a.projectID, admin, "evolution")
	draft, err := svc.CreateFromTicket(ctx, ticketID, admin, agency)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Title != "Nouvel avenant" || draft.Scope != "" {
		t.Fatalf("brouillon d'un ticket interne : %q, %q", draft.Title, draft.Scope)
	}
	if _, err := svc.Issue(ctx, draft.ID, admin, agency); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("emission sans montant : %v", err)
	}
	if _, err := svc.Withdraw(ctx, draft.ID, agency); !errors.Is(err, usecase.ErrAmendmentNotPending) {
		t.Fatalf("retrait d'un brouillon : %v", err)
	}
	if _, err := svc.Update(ctx, draft.ID, usecase.UpdateAmendmentInput{AmountCents: ptr(int64(90000))}, agency); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Issue(ctx, draft.ID, admin, agency); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("emission sans perimetre : %v", err)
	}
	if _, err := svc.Update(ctx, draft.ID, usecase.UpdateAmendmentInput{Scope: ptr("Une page Carrières.")}, agency); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Issue(ctx, draft.ID, admin, agency); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM project_amendments
		WHERE id = $1 AND NOT convert_from(content, 'UTF8')::jsonb ? 'ticket'`, draft.ID); n != 1 {
		t.Fatal("le contenu fige cite un ticket interne")
	}

	page, err := svc.PortalGet(ctx, a.userID, draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Decide(ctx, usecase.AmendmentDecisionInput{
		UserID: a.userID, AmendmentID: draft.ID, Decision: usecase.AmendmentRefused, Sha256: page.Sha256, Statement: page.Statements.Refuse,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("refus sans motif : %v", err)
	}

	withdrawn, err := svc.Withdraw(ctx, draft.ID, agency)
	if err != nil || withdrawn.Status != usecase.AmendmentStatusWithdrawn {
		t.Fatalf("retrait : %+v, %v", withdrawn.Status, err)
	}
	if _, err := svc.Decide(ctx, usecase.AmendmentDecisionInput{
		UserID: a.userID, AmendmentID: draft.ID, Decision: usecase.AmendmentAccepted, Sha256: page.Sha256, Statement: page.Statements.Accept,
	}); !errors.Is(err, usecase.ErrAmendmentNotPending) {
		t.Fatalf("reponse a un avenant retire : %v", err)
	}
	if p, _ := pendingOf(t, pool, a.projectID); p != 0 {
		t.Fatalf("un avenant retire n'attend plus le client : %d", p)
	}

	next, err := svc.CreateFromTicket(ctx, ticketID, admin, agency)
	if err != nil || next.ReplacesID == nil || *next.ReplacesID != draft.ID {
		t.Fatalf("le suivant remplace le retire : %v, %v", next.ReplacesID, err)
	}

	// Emis, il ne se supprime pas ; un client d'ailleurs ne le voit pas.
	if err := svc.Delete(ctx, draft.ID); !errors.Is(err, usecase.ErrAmendmentIssued) {
		t.Fatalf("suppression d'un avenant emis : %v", err)
	}
	other := newPortalClient(t, pool)
	if _, err := svc.PortalGet(ctx, other.userID, draft.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("avenant d'un autre client : %v", err)
	}
}
