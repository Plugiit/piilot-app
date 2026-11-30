//go:build integration

// Etapes bloquees : un projet client n'entre en production qu'avec ses pieces
// acceptees, et n'est livre qu'avec son dernier PV clos, sauf derogation
// motivee. Contre une vraie base : le controle vit dans un declencheur.
package usecase_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// stageBlocked rend les manques d'un refus du controle des etapes.
func stageBlocked(t *testing.T, err error) []string {
	t.Helper()
	var derr *domain.Error
	if !errors.As(err, &derr) || derr.Code != "STAGE_BLOCKED" {
		t.Fatalf("attendu STAGE_BLOCKED, obtenu %v", err)
	}
	missing, _ := derr.Details["missing"].([]string)
	return missing
}

func sameCodes(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// cadrageProject cree un projet du client en cadrage : l'etape d'ou l'on part.
func cadrageProject(t *testing.T, pool *pgxpool.Pool, clientID uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO projects (client_id, name, status) VALUES ($1, $2, 'cadrage') RETURNING id`, clientID, uniqueName("Cadrage"),
	).Scan(&id); err != nil {
		t.Fatalf("projet en cadrage : %v", err)
	}
	// Enregistre avant la purge des preuves : les nettoyages passent dans
	// l'ordre inverse, la purge d'abord.
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, id) })
	purgeEvidence(t, pool, id)
	return id
}

// acceptedDocument depose, publie et fait accepter un document par le client.
func acceptedDocument(t *testing.T, docs *usecase.DocumentService, projectID, admin, client uuid.UUID, kind, title string) usecase.ProjectDocumentDetail {
	t.Helper()
	ctx := context.Background()
	doc, err := docs.Create(ctx, usecase.CreateDocumentInput{
		ProjectID: projectID, Kind: kind, Title: title, File: upload("piece.pdf", pdf(title)), Actor: admin,
	}, agency)
	if err != nil {
		t.Fatalf("depot de %s : %v", kind, err)
	}
	if doc, err = docs.Publish(ctx, doc.Versions[0].ID, admin, agency); err != nil {
		t.Fatalf("publication de %s : %v", kind, err)
	}
	acceptAsShown(t, docs, client, doc.ID, "203.0.113.4")
	return doc
}

func TestLEntreeEnProductionExigeLesPiecesAcceptees(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	projects := usecase.NewProjectService(pool, nil, 1<<20)
	docs := newDocuments(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	id := cadrageProject(t, pool, a.clientID)
	production := "production"

	_, err := projects.Update(ctx, id, admin, usecase.UpdateProjectInput{Status: &production})
	if got := stageBlocked(t, err); !sameCodes(got, "devis", "cahier_des_charges", "donnees_personnelles") {
		t.Fatalf("manques en cadrage : %v", got)
	}

	// Des donnees personnelles : le DPA devient exige. La reponse et le
	// passage dans un meme geste se jugent ensemble.
	yes := true
	_, err = projects.Update(ctx, id, admin, usecase.UpdateProjectInput{Status: &production, PersonalData: &yes})
	if got := stageBlocked(t, err); !sameCodes(got, "devis", "cahier_des_charges", "dpa") {
		t.Fatalf("manques avec donnees personnelles : %v", got)
	}
	var personal *bool
	if err := pool.QueryRow(ctx, `SELECT personal_data FROM projects WHERE id = $1`, id).Scan(&personal); err != nil || personal != nil {
		t.Fatalf("un passage refuse n'ecrit rien : %v, %v", personal, err)
	}

	devis := acceptedDocument(t, docs, id, admin, a.userID, "devis", "Devis 2026-020")
	acceptedDocument(t, docs, id, admin, a.userID, "cahier_des_charges", "Cahier des charges")
	acceptedDocument(t, docs, id, admin, a.userID, "dpa", "Accord de sous-traitance")

	detail, err := projects.Update(ctx, id, admin, usecase.UpdateProjectInput{Status: &production, PersonalData: &yes})
	if err != nil {
		t.Fatalf("entree en production avec ses pieces : %v", err)
	}
	if detail.Status != "production" || detail.PersonalData == nil || !*detail.PersonalData {
		t.Fatalf("projet apres passage : statut %q, donnees %v", detail.Status, detail.PersonalData)
	}

	// Une nouvelle version du devis repasse a accepter : une nouvelle entree
	// en production l'exige.
	if _, err := docs.AddVersion(ctx, devis.ID, upload("devis-v2.pdf", pdf("devis v2")), admin, agency); err != nil {
		t.Fatal(err)
	}
	updated, err := docs.Get(ctx, devis.ID, agency)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := docs.Publish(ctx, updated.Versions[0].ID, admin, agency); err != nil {
		t.Fatal(err)
	}
	waiting, back := "attente", "production"
	if _, err := projects.Update(ctx, id, admin, usecase.UpdateProjectInput{Status: &waiting}); err != nil {
		t.Fatalf("passage en attente, jamais garde : %v", err)
	}
	_, err = projects.Update(ctx, id, admin, usecase.UpdateProjectInput{Status: &back})
	if got := stageBlocked(t, err); !sameCodes(got, "devis") {
		t.Fatalf("retour en production apres un nouveau devis : %v", got)
	}
}

func TestLaLivraisonAttendLeDernierPVClos(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	projects := usecase.NewProjectService(pool, nil, 1<<20)
	docs := newDocuments(t, pool)
	acceptance, files, _ := newAcceptance(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	id := cadrageProject(t, pool, a.clientID)

	no := false
	acceptedDocument(t, docs, id, admin, a.userID, "devis", "Devis")
	acceptedDocument(t, docs, id, admin, a.userID, "cahier_des_charges", "Cahier des charges")
	production, delivered, hosted := "production", "livre", "hebergement"
	if _, err := projects.Update(ctx, id, admin, usecase.UpdateProjectInput{Status: &production, PersonalData: &no}); err != nil {
		t.Fatalf("entree en production : %v", err)
	}

	// Sans PV, ni livre ni heberge : production → hebergement sauterait le PV.
	for _, target := range []*string{&delivered, &hosted} {
		_, err := projects.Update(ctx, id, admin, usecase.UpdateProjectInput{Status: target})
		if got := stageBlocked(t, err); !sameCodes(got, "pv_recette") {
			t.Fatalf("%s sans PV : %v", *target, got)
		}
	}

	fileDeliverable(t, pool, files, id, "Site", pdf("site"))
	report := issuedReport(t, acceptance, id, admin)
	if _, err := decideAsShown(t, acceptance, a.userID, report.ID, usecase.AcceptanceWith,
		[]usecase.ReservationInput{{Description: "Une coquille sur la page Contact"}}, ""); err != nil {
		t.Fatal(err)
	}

	// Avec une reserve ouverte, le PV n'est pas clos : livre attend.
	_, err := projects.Update(ctx, id, admin, usecase.UpdateProjectInput{Status: &delivered})
	if got := stageBlocked(t, err); !sameCodes(got, "pv_recette") {
		t.Fatalf("livre avec une reserve ouverte : %v", got)
	}

	if _, err := pool.Exec(ctx,
		`UPDATE tickets SET status = 'done' WHERE id = (SELECT ticket_id FROM acceptance_reservations WHERE report_id = $1)`, report.ID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := projects.Update(ctx, id, admin, usecase.UpdateProjectInput{Status: &delivered}); err != nil {
		t.Fatalf("livre avec le PV clos : %v", err)
	}
}

func TestUneDerogationExigeLaPermissionEtUnMotifEtResteSurLaFiche(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	projects := usecase.NewProjectService(pool, nil, 1<<20)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	id := cadrageProject(t, pool, a.clientID)
	production := "production"

	reason := "Devis signé sur papier, scan déposé"
	if _, err := projects.Update(ctx, id, admin, usecase.UpdateProjectInput{Status: &production, StageOverrideReason: &reason}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("derogation sans la permission : %v", err)
	}
	short := "papier"
	if _, err := projects.Update(ctx, id, admin, usecase.UpdateProjectInput{
		Status: &production, StageOverrideReason: &short, CanOverrideStage: true,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("motif trop court : %v", err)
	}

	detail, err := projects.Update(ctx, id, admin, usecase.UpdateProjectInput{
		Status: &production, StageOverrideReason: &reason, CanOverrideStage: true,
	})
	if err != nil || detail.Status != "production" {
		t.Fatalf("derogation motivee : %v, %v", detail.Status, err)
	}

	stage, err := newDocuments(t, pool).ProjectDocuments(ctx, id, agency, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(stage.Stage.Overrides) != 1 {
		t.Fatalf("derogations sur la fiche : %+v", stage.Stage.Overrides)
	}
	o := stage.Stage.Overrides[0]
	if o.FromStatus != "cadrage" || o.ToStatus != "production" || o.Reason != reason ||
		!sameCodes(o.Missing, "devis", "cahier_des_charges", "donnees_personnelles") {
		t.Fatalf("derogation inscrite : %+v", o)
	}
	if !sameCodes(stage.Stage.MissingDelivery, "devis", "cahier_des_charges", "donnees_personnelles", "pv_recette") {
		t.Fatalf("manques pour la livraison : %v", stage.Stage.MissingDelivery)
	}

	// La derogation ne valait que pour ce passage : le suivant est controle.
	delivered := "livre"
	_, err = projects.Update(ctx, id, admin, usecase.UpdateProjectInput{Status: &delivered})
	stageBlocked(t, err)
}

func TestLaCreationEtLeRetourDUnProjetInterneSontControles(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	projects := usecase.NewProjectService(pool, nil, 1<<20)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)

	// Creer un projet client directement en production : meme regle.
	_, err := projects.Create(ctx, usecase.CreateProjectInput{
		Name: uniqueName("Direct"), ClientID: &a.clientID, Status: "production", CreatedBy: admin,
	})
	stageBlocked(t, err)

	created, err := projects.Create(ctx, usecase.CreateProjectInput{
		Name: uniqueName("Historique"), ClientID: &a.clientID, Status: "livre", CreatedBy: admin,
		StageOverrideReason: "Projet livré en 2025, avant Piilot", CanOverrideStage: true,
	})
	if err != nil {
		t.Fatalf("creation avec derogation : %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, created.ID) })
	var from string
	if err := pool.QueryRow(ctx, `SELECT from_status FROM project_stage_overrides WHERE project_id = $1`, created.ID).Scan(&from); err != nil || from != "" {
		t.Fatalf("derogation de creation : %q, %v", from, err)
	}

	// Un projet interne passe partout ; redevenir client dans une etape
	// gardee est controle comme une entree.
	internal := uniqueName("Interne")
	var id uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO projects (client_id, name, status, is_internal) VALUES ($1, $2, 'production', true) RETURNING id`, a.clientID, internal,
	).Scan(&id); err != nil {
		t.Fatalf("projet interne en production : %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, id) })
	external := false
	_, err = projects.Update(ctx, id, admin, usecase.UpdateProjectInput{IsInternal: &external})
	stageBlocked(t, err)
}
