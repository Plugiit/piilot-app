//go:build integration

// Documents de projet : depot, publication, accuses du client, et les gardes
// qui figent la preuve. Contre une vraie base : les gardes vivent dans des
// declencheurs.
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

const evidenceRetention = 6 * 365 * 24 * time.Hour

var agency = usecase.DocumentAccess{Commercial: true, Evidence: true}

func newDocuments(t *testing.T, pool *pgxpool.Pool) *usecase.DocumentService {
	t.Helper()
	files, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := usecase.NewDocumentService(pool, files, 1<<20, nil, evidenceRetention)
	svc.SetMail("https://portail.piilot.test", true)
	return svc
}

// purgeEvidence retire les preuves d'un projet avant sa suppression par le
// nettoyage des autres fixtures : sans cela, les accuses sans cascade et la
// garde des versions publiees la refuseraient, et c'est voulu.
func purgeEvidence(t *testing.T, pool *pgxpool.Pool, projectID uuid.UUID) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Errorf("nettoyage des preuves : %v", err)
			return
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for _, sql := range []string{
			`SELECT set_config('piilot.evidence_purge', 'on', true)`,
			`DELETE FROM signed_copies WHERE project_id = $1`,
			`DELETE FROM acknowledgements WHERE project_id = $1`,
			`DELETE FROM project_documents WHERE project_id = $1`,
			`DELETE FROM acceptance_reports WHERE project_id = $1`,
			`DELETE FROM project_amendments WHERE project_id = $1`,
		} {
			args := []any{}
			if sql[0] == 'D' {
				args = append(args, projectID)
			}
			if _, err := tx.Exec(ctx, sql, args...); err != nil {
				t.Errorf("nettoyage des preuves : %v", err)
				return
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Errorf("nettoyage des preuves : %v", err)
		}
	})
}

func pdf(body string) []byte {
	return []byte("%PDF-1.4\n" + body + "\n%%EOF\n")
}

func upload(name string, content []byte) usecase.UploadedFile {
	return usecase.UploadedFile{Filename: name, Content: bytes.NewReader(content)}
}

func fingerprint(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// publishedDevis depose et publie un devis sur le projet du client.
func publishedDevis(t *testing.T, svc *usecase.DocumentService, projectID, actor uuid.UUID, content []byte) usecase.ProjectDocumentDetail {
	t.Helper()
	ctx := context.Background()

	doc, err := svc.Create(ctx, usecase.CreateDocumentInput{
		ProjectID: projectID, Kind: "devis", Title: "Devis 2026-014", File: upload("devis.pdf", content), Actor: actor,
	}, agency)
	if err != nil {
		t.Fatalf("depot du devis : %v", err)
	}
	if len(doc.Versions) != 1 || doc.Versions[0].PublishedAt != nil {
		t.Fatalf("le devis devait naitre en brouillon : %+v", doc.Versions)
	}

	doc, err = svc.Publish(ctx, doc.Versions[0].ID, actor, agency)
	if err != nil {
		t.Fatalf("publication : %v", err)
	}
	return doc
}

// acceptAsShown accepte la version courante comme le fait le portail : avec
// l'empreinte et la phrase qu'il a affichees.
func acceptAsShown(t *testing.T, svc *usecase.DocumentService, userID, documentID uuid.UUID, ip string) usecase.PortalDocumentDetail {
	t.Helper()
	ctx := context.Background()
	page, err := svc.PortalDocument(ctx, userID, documentID)
	if err != nil {
		t.Fatalf("lecture du document : %v", err)
	}
	accepted, _, err := svc.Acknowledge(ctx, usecase.AcknowledgeInput{
		UserID: userID, VersionID: page.Current.ID, Decision: usecase.AckAccept,
		Sha256: page.Current.Sha256, Statement: page.Statements.Accept, IP: ip,
	})
	if err != nil {
		t.Fatalf("acceptation : %v", err)
	}
	return accepted
}

func pendingOf(t *testing.T, pool *pgxpool.Pool, projectID uuid.UUID) (project, client int) {
	t.Helper()
	if err := pool.QueryRow(context.Background(),
		`SELECT p.client_actions_pending, c.portal_actions_pending FROM projects p JOIN clients c ON c.id = p.client_id WHERE p.id = $1`,
		projectID,
	).Scan(&project, &client); err != nil {
		t.Fatalf("lecture des compteurs : %v", err)
	}
	return project, client
}

func TestUnClientAccepteUnDevisPublieEtRecoitSonRecu(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc := newDocuments(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	content := pdf("devis A")
	doc := publishedDevis(t, svc, a.projectID, admin, content)
	if doc.Status != usecase.DocumentStatusPending {
		t.Fatalf("statut apres publication : %q", doc.Status)
	}
	if p, c := pendingOf(t, pool, a.projectID); p != 1 || c != 1 {
		t.Fatalf("en attente du client : projet %d, client %d, attendu 1 et 1", p, c)
	}

	page, err := svc.PortalDocument(ctx, a.userID, doc.ID)
	if err != nil {
		t.Fatalf("le client lit son devis : %v", err)
	}
	if page.Current.Sha256 != fingerprint(content) {
		t.Fatalf("empreinte affichee %s, attendu celle du fichier depose", page.Current.Sha256)
	}

	accepted, created, err := svc.Acknowledge(ctx, usecase.AcknowledgeInput{
		UserID: a.userID, VersionID: page.Current.ID, Decision: usecase.AckAccept, Sha256: page.Current.Sha256,
		Statement: page.Statements.Accept, IP: "203.0.113.7", UserAgent: "test",
	})
	if err != nil || !created {
		t.Fatalf("acceptation : created=%v, %v", created, err)
	}
	if accepted.Status != usecase.DocumentStatusAccepted || !accepted.AcceptedByMe || !accepted.ReadByMe {
		t.Fatalf("page apres acceptation : %+v", accepted)
	}
	if p, c := pendingOf(t, pool, a.projectID); p != 0 || c != 0 {
		t.Fatalf("apres acceptation : projet %d, client %d, attendu 0", p, c)
	}

	// Une phrase qui n'est pas celle que le serveur compose est refusee.
	if _, _, err := svc.Acknowledge(ctx, usecase.AcknowledgeInput{
		UserID: a.userID, VersionID: page.Current.ID, Decision: usecase.AckRead, Sha256: page.Current.Sha256,
		Statement: "J'ai lu autre chose.",
	}); !errors.Is(err, usecase.ErrDocumentVersionChanged) {
		t.Fatalf("phrase differente : %v", err)
	}

	// L'accuse se suffit : empreinte, phrase et identite figees.
	var statement, email, sha string
	if err := pool.QueryRow(ctx,
		`SELECT statement, actor_email, encode(content_sha256, 'hex') FROM acknowledgements WHERE document_version_id = $1 AND decision = 'accepte'`,
		page.Current.ID,
	).Scan(&statement, &email, &sha); err != nil {
		t.Fatalf("lecture de l'accuse : %v", err)
	}
	if statement != page.Statements.Accept || email != a.email || sha != fingerprint(content) {
		t.Fatalf("accuse : phrase %q, adresse %q, empreinte %q", statement, email, sha)
	}

	// Le recu part a la personne qui a accepte.
	var receipts int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM email_outbox WHERE to_address = $1 AND kind = 'document_receipt' AND text_body LIKE '%' || $2 || '%'`,
		a.email, fingerprint(content),
	).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if receipts != 1 {
		t.Fatalf("recus envoyes : %d, attendu 1", receipts)
	}

	// Un second clic rend le premier accuse, sans recu de plus.
	if _, created, err := svc.Acknowledge(ctx, usecase.AcknowledgeInput{
		UserID: a.userID, VersionID: page.Current.ID, Decision: usecase.AckAccept, Sha256: page.Current.Sha256,
		Statement: page.Statements.Accept,
	}); err != nil || created {
		t.Fatalf("second clic : created=%v, %v", created, err)
	}

	// L'agence voit l'accuse, avec l'adresse IP.
	detail, err := svc.Get(ctx, doc.ID, agency)
	if err != nil {
		t.Fatal(err)
	}
	acks := detail.Versions[0].Acknowledgements
	if len(acks) != 1 || acks[0].IP != "203.0.113.7" {
		t.Fatalf("accuses vus par l'agence : %+v", acks)
	}
	// Sans documents.manage, l'IP ne sort pas.
	team, err := svc.Get(ctx, doc.ID, usecase.DocumentAccess{Commercial: true})
	if err != nil {
		t.Fatal(err)
	}
	if team.Versions[0].Acknowledgements[0].IP != "" {
		t.Fatal("l'adresse IP est sortie sans documents.manage")
	}
}

func TestUnClientNeVoitNiNAccepteLesDocumentsDUnAutre(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc := newDocuments(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	b := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	content := pdf("devis A")
	doc := publishedDevis(t, svc, a.projectID, admin, content)
	versionID := doc.Versions[0].ID

	if _, err := svc.PortalDocument(ctx, b.userID, doc.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("B lit le devis de A : %v", err)
	}
	if _, _, err := svc.PortalOpenVersion(ctx, b.userID, versionID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("B telecharge le devis de A : %v", err)
	}
	if _, _, err := svc.Acknowledge(ctx, usecase.AcknowledgeInput{
		UserID: b.userID, VersionID: versionID, Decision: usecase.AckAccept, Sha256: fingerprint(content),
	}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("B accepte le devis de A : %v", err)
	}
}

func TestUnBrouillonNExistePasPourLeClient(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc := newDocuments(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	doc, err := svc.Create(ctx, usecase.CreateDocumentInput{
		ProjectID: a.projectID, Kind: "cahier_des_charges", Title: "CdC", File: upload("cdc.pdf", pdf("cdc")), Actor: admin,
	}, agency)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PortalDocument(ctx, a.userID, doc.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("le client lit un brouillon : %v", err)
	}
	if _, _, err := svc.PortalOpenVersion(ctx, a.userID, doc.Versions[0].ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("le client telecharge un brouillon : %v", err)
	}
}

func TestUneNouvelleVersionRemetLeDocumentEnAttenteEtPerimeLAncienneEmpreinte(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc := newDocuments(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	v1 := pdf("devis v1")
	doc := publishedDevis(t, svc, a.projectID, admin, v1)
	acceptAsShown(t, svc, a.userID, doc.ID, "")
	oldVersion := doc.Versions[0].ID

	// Un seul brouillon a la fois.
	doc, err := svc.AddVersion(ctx, doc.ID, upload("devis-v2.pdf", pdf("devis v2")), admin, agency)
	if err != nil {
		t.Fatalf("nouvelle version : %v", err)
	}
	if _, err := svc.AddVersion(ctx, doc.ID, upload("devis-v3.pdf", pdf("devis v3")), admin, agency); !errors.Is(err, usecase.ErrDocumentDraftPending) {
		t.Fatalf("second brouillon : %v", err)
	}

	var draft uuid.UUID
	for _, v := range doc.Versions {
		if v.PublishedAt == nil {
			draft = v.ID
		}
	}
	doc, err = svc.Publish(ctx, draft, admin, agency)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Status != usecase.DocumentStatusPending {
		t.Fatalf("la v2 publiee doit attendre une nouvelle acceptation : %q", doc.Status)
	}
	if doc.Versions[0].Numero == nil || *doc.Versions[0].Numero != 2 {
		t.Fatalf("numero de la nouvelle version : %+v", doc.Versions[0].Numero)
	}

	// Accepter l'ancienne version, ou avec l'ancienne empreinte : refuse.
	if _, _, err := svc.Acknowledge(ctx, usecase.AcknowledgeInput{
		UserID: a.userID, VersionID: oldVersion, Decision: usecase.AckAccept, Sha256: fingerprint(v1),
	}); !errors.Is(err, usecase.ErrDocumentVersionChanged) {
		t.Fatalf("acceptation d'une version remplacee : %v", err)
	}
	if _, _, err := svc.Acknowledge(ctx, usecase.AcknowledgeInput{
		UserID: a.userID, VersionID: draft, Decision: usecase.AckAccept, Sha256: fingerprint(v1),
	}); !errors.Is(err, usecase.ErrDocumentVersionChanged) {
		t.Fatalf("acceptation avec une empreinte perimee : %v", err)
	}
}

func TestUneVersionPublieeEtUnAccuseNeSeModifientNiNeSEffacent(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc := newDocuments(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	content := pdf("devis")
	doc := publishedDevis(t, svc, a.projectID, admin, content)
	versionID := doc.Versions[0].ID
	acceptAsShown(t, svc, a.userID, doc.ID, "")

	for name, sql := range map[string]string{
		"version renommee":     `UPDATE project_document_versions SET filename = 'autre.pdf' WHERE id = $1`,
		"empreinte changee":    `UPDATE project_document_versions SET sha256 = decode(repeat('00', 32), 'hex') WHERE id = $1`,
		"version supprimee":    `DELETE FROM project_document_versions WHERE id = $1`,
		"accuse modifie":       `UPDATE acknowledgements SET decision = 'lu' WHERE document_version_id = $1`,
		"accuse supprime":      `DELETE FROM acknowledgements WHERE document_version_id = $1`,
		"document supprime":    `UPDATE project_documents SET deleted_at = now() WHERE current_version_id = $1`,
		"type change":          `UPDATE project_documents SET kind = 'autre' WHERE current_version_id = $1`,
		"document depublie":    `UPDATE project_documents SET current_version_id = NULL WHERE current_version_id = $1`,
		"acceptation reecrite": `UPDATE project_document_versions SET accepted_at = now() - interval '1 day' WHERE id = $1`,
	} {
		if _, err := pool.Exec(ctx, sql, versionID); err == nil {
			t.Errorf("%s : la base l'a accepte", name)
		}
	}

	other := newPortalClient(t, pool)
	if _, err := pool.Exec(ctx, `UPDATE projects SET client_id = $1 WHERE id = $2`, other.clientID, a.projectID); err == nil {
		t.Error("projet reaffecte a un autre client malgre ses preuves")
	}

	if err := svc.Delete(ctx, doc.ID, agency); !errors.Is(err, usecase.ErrDocumentPublished) {
		t.Fatalf("suppression d'un document publie : %v", err)
	}
}

func TestLEquipeNeDeposeNiNOuvreUnDevis(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc := newDocuments(t, pool)
	admin, _ := createUser(t, pool, "admin")
	member, _ := createUser(t, pool, "team")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)
	team := usecase.DocumentAccess{}

	if _, err := svc.Create(ctx, usecase.CreateDocumentInput{
		ProjectID: a.projectID, Kind: "devis", Title: "Devis", File: upload("devis.pdf", pdf("devis")), Actor: member,
	}, team); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("l'equipe depose un devis : %v", err)
	}

	doc := publishedDevis(t, svc, a.projectID, admin, pdf("devis"))
	page, err := svc.ProjectDocuments(ctx, a.projectID, team, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || !page.Items[0].Restricted {
		t.Fatalf("l'equipe doit voir le devis, restreint : %+v", page.Items)
	}
	if _, _, err := svc.OpenVersion(ctx, doc.Versions[0].ID, team); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("l'equipe ouvre le devis : %v", err)
	}

	// Un compte rendu, en revanche, est a elle.
	if _, err := svc.Create(ctx, usecase.CreateDocumentInput{
		ProjectID: a.projectID, Kind: "compte_rendu", Title: "Atelier", File: upload("cr.pdf", pdf("cr")), Actor: member,
	}, team); err != nil {
		t.Fatalf("l'equipe depose un compte rendu : %v", err)
	}
}

func TestUnClientQuiAAccepteNeSEffacePasSansMotif(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc := newDocuments(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	content := pdf("devis")
	doc := publishedDevis(t, svc, a.projectID, admin, content)
	acceptAsShown(t, svc, a.userID, doc.ID, "")

	files, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	erasures := usecase.NewRgpdErasureService(pool, files, usecase.NewDiscordService(pool, []byte("test-secret-test-secret-test-secret")), time.Hour, 0, slog.New(slog.NewTextHandler(io.Discard, nil)))
	erasures.SetEvidenceRetention(evidenceRetention)

	if _, err := erasures.Request(ctx, &admin, usecase.RgpdSubjectClient, a.clientID); !errors.Is(err, usecase.ErrEvidenceRetained) {
		t.Fatalf("effacement d'un client sous conservation : %v", err)
	}
	if _, err := erasures.RequestOverridingEvidence(ctx, &admin, usecase.RgpdSubjectClient, a.clientID, "court"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("motif trop court : %v", err)
	}

	item, err := erasures.RequestOverridingEvidence(ctx, &admin, usecase.RgpdSubjectClient, a.clientID, "Demande écrite du client, litige clos")
	if err != nil {
		t.Fatalf("effacement force : %v", err)
	}
	t.Cleanup(func() { _, _ = erasures.Cancel(context.Background(), &admin, item.ID) })

	var reason string
	if err := pool.QueryRow(ctx, `SELECT evidence_override_reason FROM rgpd_erasures WHERE id = $1`, item.ID).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if reason == "" {
		t.Fatal("le motif du forcage n'est pas garde")
	}
}

func TestLaPurgeRetireLIdentiteDesAccusesAnciens(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc := newDocuments(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	content := pdf("devis")
	doc := publishedDevis(t, svc, a.projectID, admin, content)
	acceptAsShown(t, svc, a.userID, doc.ID, "203.0.113.7")

	// L'accuse vieillit de sept ans, en le declarant comme la purge.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('piilot.evidence_purge', 'on', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE acknowledgements SET at = now() - interval '7 years' WHERE project_id = $1`, a.projectID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.PurgeEvidence(ctx); err != nil {
		t.Fatalf("purge : %v", err)
	}

	var email, ip, sha, decision string
	var user *uuid.UUID
	if err := pool.QueryRow(ctx,
		`SELECT actor_email, ip, encode(content_sha256, 'hex'), decision, user_id FROM acknowledgements WHERE project_id = $1`, a.projectID,
	).Scan(&email, &ip, &sha, &decision, &user); err != nil {
		t.Fatal(err)
	}
	if email != "" || ip != "" || user != nil {
		t.Fatalf("identite restee apres la purge : %q, %q, %v", email, ip, user)
	}
	if sha != fingerprint(content) || decision != usecase.AckAccept {
		t.Fatal("la purge a retire ce qui prouve")
	}
}
