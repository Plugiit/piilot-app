//go:build integration

// Exemplaires signes hors plateforme (1.7.2) : l'admin depose l'exemplaire
// signe a cote de l'original, et ce depot vaut la decision du client, sans
// accuse ni e-mail. Contre une vraie base : les controles de la cible et la
// decision vivent dans des declencheurs.
package usecase_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/repository/db"
	"github.com/plugiit/piilot-app/api/internal/storage"
	"github.com/plugiit/piilot-app/api/internal/usecase"
	"github.com/plugiit/piilot-app/api/internal/zone"
)

// signedEnv : les services des trois pieces et celui des exemplaires, sur un
// meme stockage.
type signedEnv struct {
	sc         *usecase.SignedCopyService
	docs       *usecase.DocumentService
	acceptance *usecase.AcceptanceService
	amendments *usecase.AmendmentService
	files      storage.Store
	// Racine du stockage : un test y repose un fichier que le disque aurait
	// garde.
	dir string
}

func newSignedEnv(t *testing.T, pool *pgxpool.Pool) signedEnv {
	t.Helper()
	dir := t.TempDir()
	files, err := storage.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	docs := usecase.NewDocumentService(pool, files, 1<<20, nil, evidenceRetention)
	docs.SetMail("https://portail.piilot.test", true)
	acceptance := usecase.NewAcceptanceService(pool, files, usecase.NewTicketService(pool, nil), nil)
	acceptance.SetMail("https://portail.piilot.test", true)
	amendments := newAmendments(pool)
	return signedEnv{
		sc:   usecase.NewSignedCopyService(pool, docs, acceptance, amendments, nil, slog.New(slog.NewTextHandler(io.Discard, nil))),
		docs: docs, acceptance: acceptance, amendments: amendments, files: files, dir: dir,
	}
}

// manageOnly : documents.manage sans budgets.read ; budgetsOnly : l'inverse.
var (
	manageOnly  = usecase.DocumentAccess{Evidence: true}
	budgetsOnly = usecase.DocumentAccess{Commercial: true}
)

func today() time.Time { return time.Now().In(zone.Location()) }

func midnight(d time.Time) time.Time {
	d = d.In(zone.Location())
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, zone.Location())
}

// signedBy : un exemplaire signe recu par e-mail, depose par actor.
func signedBy(actor uuid.UUID, on time.Time, body string) usecase.SignedCopyInput {
	return usecase.SignedCopyInput{
		File: upload("exemplaire-signe.pdf", pdf(body)), SignedOn: on.In(zone.Location()).Format("2006-01-02"),
		Channel: usecase.SignedChannelEmail, Note: "Retourné par la direction", Actor: actor,
		IP: "198.51.100.7", UserAgent: "test",
	}
}

func textOr(s *string) string {
	if s == nil {
		return "<nul>"
	}
	return *s
}

func readAll(t *testing.T, r io.ReadCloser) []byte {
	t.Helper()
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestUnDevisSigneHorsPlateformeEstPublieDejaAccepteSansEMail(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	env := newSignedEnv(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	b := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)
	purgeEvidence(t, pool, b.projectID)
	yesterday := today().AddDate(0, 0, -1)

	input := func(kind string, on time.Time) usecase.CreateSignedDocumentInput {
		return usecase.CreateSignedDocumentInput{
			ProjectID: a.projectID, Kind: kind, Title: "Devis 2026-020",
			Original: upload("devis.pdf", pdf("devis original")), Signed: signedBy(admin, on, "devis signe"),
		}
	}

	// L'equipe, et un compte qui lit les montants sans documents.manage, ne
	// deposent pas d'exemplaire signe.
	for _, access := range []usecase.DocumentAccess{team, budgetsOnly} {
		if _, err := env.sc.CreateSigned(ctx, input("devis", yesterday), access); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("depot sans documents.manage (%+v) : %v", access, err)
		}
	}
	// Un document qui se lit n'a pas d'exemplaire signe ; une signature
	// future n'existe pas.
	if _, err := env.sc.CreateSigned(ctx, input("compte_rendu", yesterday), agency); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("compte rendu signe : %v", err)
	}
	if _, err := env.sc.CreateSigned(ctx, input("devis", today().AddDate(0, 0, 1)), agency); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("signature datee de demain : %v", err)
	}
	if _, err := env.sc.CreateSigned(ctx, input("devis", time.Date(1, time.January, 1, 12, 0, 0, 0, time.UTC)), agency); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("signature datee de l'an 1 : %v", err)
	}

	doc, err := env.sc.CreateSigned(ctx, input("devis", yesterday), agency)
	if err != nil {
		t.Fatalf("depot du devis signe : %v", err)
	}
	if doc.Status != usecase.DocumentStatusAccepted || len(doc.Versions) != 1 {
		t.Fatalf("devis signe : %+v", doc)
	}
	v := doc.Versions[0]
	if v.Numero == nil || *v.Numero != 1 || v.PublishedAt == nil || !v.Current {
		t.Fatalf("la version doit etre publiee et courante : %+v", v)
	}
	// La decision est datee de la signature, pas du depot.
	if v.AcceptedAt == nil || !v.AcceptedAt.Equal(midnight(yesterday)) {
		t.Fatalf("acceptee le %v, attendu %v", v.AcceptedAt, midnight(yesterday))
	}
	if len(v.Acknowledgements) != 0 || len(v.SignedCopies) != 1 {
		t.Fatalf("ni accuse, un exemplaire : %+v", v)
	}
	deposit := v.SignedCopies[0]
	if deposit.Decision == nil || *deposit.Decision != usecase.AckAccept || deposit.Complement ||
		deposit.SignedOn != yesterday.Format("2006-01-02") || deposit.Channel != usecase.SignedChannelEmail ||
		deposit.Sha256 != fingerprint(pdf("devis signe")) || deposit.UploaderName == "" || deposit.ReplacedAt != nil {
		t.Fatalf("exemplaire : %+v", deposit)
	}

	// Aucune preuve client inventee, aucun e-mail au client.
	if n := countRows(t, pool, `SELECT count(*) FROM acknowledgements WHERE project_id = $1`, a.projectID); n != 0 {
		t.Fatalf("%d accuse(s) pour un exemplaire signe", n)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1`, a.email); n != 0 {
		t.Fatalf("%d e-mail(s) au client", n)
	}
	// Le devis est accepte pour le controle des etapes, et n'attend plus le
	// client.
	if n := countRows(t, pool,
		`SELECT count(*) FROM unnest(project_stage_missing($1, false, false, 'production')) m WHERE m = 'devis'`, a.projectID); n != 0 {
		t.Fatal("le devis signe doit lever le blocage d'etape")
	}
	if n := countRows(t, pool, `SELECT client_actions_pending FROM projects WHERE id = $1`, a.projectID); n != 0 {
		t.Fatalf("%d action(s) en attente du client", n)
	}
	if n := countRows(t, pool,
		`SELECT count(*) FROM audit_log WHERE action = 'document.signed_copy_added' AND target_id = $1 AND actor_id = $2 AND ip = '198.51.100.7'`,
		v.ID.String(), admin); n != 1 {
		t.Fatalf("journal d'audit : %d entree(s)", n)
	}

	// Le client voit l'exemplaire a cote de l'original et le telecharge ;
	// l'autre client ne voit ni l'un ni l'autre.
	page, err := env.docs.PortalDocument(ctx, a.userID, doc.ID)
	if err != nil {
		t.Fatalf("page du portail : %v", err)
	}
	if page.Status != usecase.DocumentStatusAccepted || page.Current.SignedCopy == nil ||
		page.Current.SignedCopy.ID != deposit.ID || page.Current.SignedCopy.SignedOn != deposit.SignedOn {
		t.Fatalf("portail : %+v", page.Current)
	}
	_, content, err := env.sc.PortalOpen(ctx, a.userID, deposit.ID)
	if err != nil {
		t.Fatalf("telechargement par le client : %v", err)
	}
	if string(readAll(t, content)) != string(pdf("devis signe")) {
		t.Fatal("le client doit recevoir l'exemplaire signe")
	}
	if _, _, err := env.sc.PortalOpen(ctx, b.userID, deposit.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("exemplaire d'un autre client : %v", err)
	}
	if _, err := env.docs.PortalDocument(ctx, b.userID, doc.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("document d'un autre client : %v", err)
	}
	// L'exemplaire d'un devis porte des montants, comme l'original.
	if _, _, err := env.sc.Open(ctx, deposit.ID, team); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("exemplaire d'un devis ouvert par l'equipe : %v", err)
	}

	// En ajout seul.
	if _, err := pool.Exec(ctx, `UPDATE signed_copies SET note = 'modifiee' WHERE id = $1`, deposit.ID); err == nil {
		t.Fatal("un exemplaire signe ne se modifie pas")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM signed_copies WHERE id = $1`, deposit.ID); err == nil {
		t.Fatal("un exemplaire signe ne s'efface pas")
	}
	// La base refuse un remplacement qui ne garde pas l'empreinte de
	// l'original.
	if _, err := pool.Exec(ctx,
		`INSERT INTO signed_copies (project_id, document_version_id, original_sha256, signed_on, channel, filename,
		     content_type, size_bytes, storage_key, sha256, uploader_email, uploader_name, replaces_id, replace_reason)
		 VALUES ($1, $2, sha256('autre'::bytea), current_date, 'email', 'x.pdf', 'application/pdf', 1, $3, sha256('x'::bytea),
		     'a@piilot.test', 'A', $4, 'Fichier errone remplace')`,
		a.projectID, v.ID, uuid.NewString(), deposit.ID); err == nil {
		t.Fatal("un remplacement doit garder l'empreinte de l'original")
	}
}

func TestUnExemplaireSigneAccepteLaVersionEnAttenteEtSeRemplaceAvecUnMotif(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	env := newSignedEnv(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	doc := publishedDevis(t, env.docs, a.projectID, admin, pdf("devis v1"))
	v1 := doc.Versions[0].ID
	emails := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1`, a.email)

	// Le client n'a pas signe avant que le devis existe.
	if _, err := env.sc.SignVersion(ctx, v1, signedBy(admin, today().AddDate(0, 0, -1), "x"), agency); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("signature anterieure a la publication : %v", err)
	}
	if _, err := env.sc.SignVersion(ctx, v1, signedBy(admin, today(), "x"), team); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("depot par l'equipe : %v", err)
	}

	got, err := env.sc.SignVersion(ctx, v1, signedBy(admin, today(), "devis v1 signe"), agency)
	if err != nil {
		t.Fatalf("depot de l'exemplaire : %v", err)
	}
	version := got.Versions[0]
	if got.Status != usecase.DocumentStatusAccepted || version.AcceptedAt == nil || !version.AcceptedAt.Equal(midnight(today())) {
		t.Fatalf("version acceptee a la date de signature : %+v", version)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1`, a.email); n != emails {
		t.Fatal("aucun e-mail ne part au client")
	}
	if _, err := env.sc.SignVersion(ctx, v1, signedBy(admin, today(), "encore"), agency); !errors.Is(err, usecase.ErrSignedCopyExists) {
		t.Fatalf("second depot : %v", err)
	}

	// Remplacement : un motif, l'ancien reste, le client ne voit que le
	// nouveau.
	first := version.SignedCopies[0]
	replacement := func(reason string, access usecase.DocumentAccess, id uuid.UUID) error {
		_, err := env.sc.Replace(ctx, id, usecase.ReplaceSignedCopyInput{
			File: upload("bon-exemplaire.pdf", pdf("bon exemplaire")), Reason: reason, Actor: admin,
		}, access)
		return err
	}
	if err := replacement("court", agency, first.ID); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("motif trop court : %v", err)
	}
	if err := replacement("Fichier d'un autre dossier déposé par erreur", team, first.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("remplacement par l'equipe : %v", err)
	}
	if err := replacement("Fichier d'un autre dossier déposé par erreur", agency, first.ID); err != nil {
		t.Fatalf("remplacement : %v", err)
	}
	if err := replacement("Encore un fichier errone", agency, first.ID); !errors.Is(err, usecase.ErrSignedCopyReplaced) {
		t.Fatalf("remplacement d'un exemplaire deja remplace : %v", err)
	}

	detail, err := env.docs.Get(ctx, doc.ID, agency)
	if err != nil {
		t.Fatal(err)
	}
	copies := detail.Versions[0].SignedCopies
	if len(copies) != 2 || copies[0].ReplacedAt == nil || copies[0].ReplacedReason != "Fichier d'un autre dossier déposé par erreur" ||
		copies[1].ReplacesID == nil || *copies[1].ReplacesID != first.ID || copies[1].Decision != nil || copies[1].Complement ||
		copies[1].SignedOn != first.SignedOn || copies[1].Channel != first.Channel || copies[1].ReplacedAt != nil {
		t.Fatalf("chaine des exemplaires : %+v", copies)
	}
	if !detail.Versions[0].AcceptedAt.Equal(*version.AcceptedAt) {
		t.Fatal("le remplacement ne change pas la decision")
	}

	page, err := env.docs.PortalDocument(ctx, a.userID, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if page.Current.SignedCopy == nil || page.Current.SignedCopy.ID != copies[1].ID {
		t.Fatalf("le portail montre l'exemplaire en vigueur : %+v", page.Current.SignedCopy)
	}
	if _, _, err := env.sc.PortalOpen(ctx, a.userID, first.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("un exemplaire remplace n'est plus servi au client : %v", err)
	}
	if _, _, err := env.sc.Open(ctx, first.ID, agency); err != nil {
		t.Fatalf("l'agence garde l'exemplaire remplace : %v", err)
	}

	// L'export RGPD du client ne porte que l'exemplaire en vigueur ;
	// l'effacement releve aussi la cle de l'ancien.
	q := db.New(pool)
	files, err := q.RgpdClientFiles(ctx, db.RgpdClientFilesParams{Subject: a.clientID, After: uuid.Nil, PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	exported := map[uuid.UUID]bool{}
	for _, f := range files {
		exported[f.ID] = true
	}
	if !exported[copies[1].ID] || exported[first.ID] {
		t.Fatalf("export : en vigueur %v, remplace %v", exported[copies[1].ID], exported[first.ID])
	}
	keys, err := q.RgpdClientReplacedSignedCopyKeys(ctx, a.clientID)
	if err != nil || len(keys) != 1 {
		t.Fatalf("cles des exemplaires remplaces : %v, %v", keys, err)
	}
	rows, err := q.RgpdClientSignedCopies(ctx, db.RgpdClientSignedCopiesParams{Subject: a.clientID, After: uuid.Nil, PageSize: 100})
	if err != nil || len(rows) != 2 {
		t.Fatalf("export des exemplaires : %d ligne(s), %v", len(rows), err)
	}
	for _, r := range rows {
		var data map[string]any
		if err := json.Unmarshal(r.Data, &data); err != nil {
			t.Fatal(err)
		}
		for _, hidden := range []string{"uploader_email", "uploader_name", "replace_reason", "storage_key"} {
			if _, ok := data[hidden]; ok {
				t.Errorf("l'export porte %s", hidden)
			}
		}
		if r.ID == first.ID {
			if data["replaced"] != true || data["filename"] != nil || data["sha256"] != nil || data["note"] != nil {
				t.Errorf("exemplaire remplace exporte en entier : %v", data)
			}
		} else if data["replaced"] != false || data["filename"] == nil {
			t.Errorf("exemplaire en vigueur : %v", data)
		}
	}
}

func TestUnExemplaireSigneCompleteUneAcceptationDuPortailEtPublieUnBrouillon(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	env := newSignedEnv(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	// Accepte sur le portail : l'exemplaire complete sans toucher la decision.
	doc := publishedDevis(t, env.docs, a.projectID, admin, pdf("devis v1"))
	acceptAsShown(t, env.docs, a.userID, doc.ID, "")
	before, err := env.docs.Get(ctx, doc.ID, agency)
	if err != nil {
		t.Fatal(err)
	}
	got, err := env.sc.SignVersion(ctx, doc.Versions[0].ID, signedBy(admin, today(), "devis v1 signe"), agency)
	if err != nil {
		t.Fatalf("complement : %v", err)
	}
	if c := got.Versions[0].SignedCopies; len(c) != 1 || c[0].Decision != nil || !c[0].Complement {
		t.Fatalf("complement : %+v", c)
	}
	if !got.Versions[0].AcceptedAt.Equal(*before.Versions[0].AcceptedAt) {
		t.Fatal("un complement ne change pas la date d'acceptation")
	}

	// Un brouillon depose avec son exemplaire est publie sans e-mail.
	emails := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1`, a.email)
	withDraft, err := env.docs.AddVersion(ctx, doc.ID, upload("devis-v2.pdf", pdf("devis v2")), admin, agency)
	if err != nil {
		t.Fatal(err)
	}
	var draft uuid.UUID
	for _, v := range withDraft.Versions {
		if v.PublishedAt == nil {
			draft = v.ID
		}
	}
	// Signe sur papier avant d'arriver dans Piilot : la date peut preceder la
	// publication qui se fait avec le depot.
	signed, err := env.sc.SignVersion(ctx, draft, signedBy(admin, today().AddDate(0, 0, -3), "devis v2 signe"), agency)
	if err != nil {
		t.Fatalf("brouillon signe : %v", err)
	}
	found := false
	for _, v := range signed.Versions {
		if v.ID != draft {
			continue
		}
		found = true
		if !v.Current || v.Numero == nil || *v.Numero != 2 || v.AcceptedAt == nil {
			t.Fatalf("v2 publiee et acceptee : %+v", v)
		}
	}
	if !found {
		t.Fatal("la v2 manque au panneau")
	}
	if n := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1`, a.email); n != emails {
		t.Fatal("la publication d'une version signee ne previent pas le client")
	}

	// Une version depassee ne recoit pas d'exemplaire.
	other := publishedDevis(t, env.docs, a.projectID, admin, pdf("autre v1"))
	next, err := env.docs.AddVersion(ctx, other.ID, upload("autre-v2.pdf", pdf("autre v2")), admin, agency)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range next.Versions {
		if v.PublishedAt == nil {
			if _, err := env.docs.Publish(ctx, v.ID, admin, agency); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := env.sc.SignVersion(ctx, other.Versions[0].ID, signedBy(admin, today(), "x"), agency); !errors.Is(err, usecase.ErrSignedCopyOutdated) {
		t.Fatalf("version depassee : %v", err)
	}
}

func TestUnPVSigneHorsPlateformeEstEmisEtClosSansCompteDuPortail(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	env := newSignedEnv(t, pool)
	admin, _ := createUser(t, pool, "admin")
	// Un client sans compte du portail : le PV ne peut pas partir par e-mail.
	projectID := newProject(t, pool, 0)
	purgeEvidence(t, pool, projectID)
	maquette := fileDeliverable(t, pool, env.files, projectID, "Maquettes", pdf("maquette"))

	draft, err := env.acceptance.Create(ctx, usecase.CreateAcceptanceInput{ProjectID: projectID, Actor: admin}, agency)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.acceptance.Issue(ctx, draft.ID, admin, agency); !errors.Is(err, usecase.ErrNoPortalRecipient) {
		t.Fatalf("emission sans compte du portail : %v", err)
	}

	yesterday := today().AddDate(0, 0, -1)
	in := func(outcome string) usecase.SignAcceptanceInput {
		return usecase.SignAcceptanceInput{SignedCopyInput: signedBy(admin, yesterday, "pv signe"), Outcome: outcome}
	}
	if _, err := env.sc.SignAcceptance(ctx, draft.ID, in(usecase.AcceptanceWithout), team); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("depot par l'equipe : %v", err)
	}
	if _, err := env.sc.SignAcceptance(ctx, draft.ID, in(""), agency); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("brouillon signe sans issue : %v", err)
	}

	got, err := env.sc.SignAcceptance(ctx, draft.ID, in(usecase.AcceptanceWithout), agency)
	if err != nil {
		t.Fatalf("PV emis et signe : %v", err)
	}
	if got.Status != usecase.AcceptanceStatusClosed || got.Numero == nil || *got.Numero != 1 || got.Outcome == nil ||
		*got.Outcome != usecase.AcceptanceWithout || got.Decision != nil || len(got.Reminders) != 0 {
		t.Fatalf("PV clos sans accuse ni envoi : %+v", got)
	}
	if got.DecidedAt == nil || !got.DecidedAt.Equal(midnight(yesterday)) {
		t.Fatalf("date du PV : %v, attendu %v", got.DecidedAt, midnight(yesterday))
	}
	// Trois mois apres la signature, a la facon de Postgres : le 30 novembre
	// donne le 28 fevrier, la ou Go deborderait sur mars.
	var warranty string
	if err := pool.QueryRow(ctx, `SELECT to_char(($1::date + interval '3 months')::date, 'YYYY-MM-DD')`,
		yesterday.Format("2006-01-02")).Scan(&warranty); err != nil {
		t.Fatal(err)
	}
	if got.WarrantyEndsOn == nil || *got.WarrantyEndsOn != warranty {
		t.Fatalf("garantie jusqu'au %v, attendu %s", textOr(got.WarrantyEndsOn), warranty)
	}
	if len(got.SignedCopies) != 1 || got.SignedCopies[0].Decision == nil || *got.SignedCopies[0].Decision != usecase.AcceptanceWithout {
		t.Fatalf("exemplaire du PV : %+v", got.SignedCopies)
	}

	// La cloture valide le livrable, sans auteur (1.7.1).
	var decision string
	var decidedBy, byReport *uuid.UUID
	if err := pool.QueryRow(ctx,
		`SELECT v.decision, v.decided_by, v.decided_by_report FROM deliverable_versions v
		 JOIN deliverables d ON d.current_version_id = v.id WHERE d.id = $1`, maquette,
	).Scan(&decision, &decidedBy, &byReport); err != nil {
		t.Fatal(err)
	}
	if decision != "valide" || decidedBy != nil || byReport == nil || *byReport != draft.ID {
		t.Fatalf("livrable : %s, par %v, PV %v", decision, decidedBy, byReport)
	}
	if n := countRows(t, pool,
		`SELECT count(*) FROM audit_log WHERE action = 'acceptance.signed_copy_added' AND target_id = $1 AND details->>'issued' = 'true'`,
		draft.ID.String()); n != 1 {
		t.Fatalf("journal d'audit : %d entree(s)", n)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM acknowledgements WHERE acceptance_report_id = $1`, draft.ID); n != 0 {
		t.Fatal("aucun accuse pour un PV signe hors plateforme")
	}
}

func TestUnPVSigneAvecReservesOuvreSesTicketsEtUnPVTaciteRecoitUnComplement(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	env := newSignedEnv(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	b := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)
	purgeEvidence(t, pool, b.projectID)
	maquette := fileDeliverable(t, pool, env.files, a.projectID, "Maquettes", pdf("maquette"))

	issued := issuedReport(t, env.acceptance, a.projectID, admin)
	emails := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1`, a.email)
	in := usecase.SignAcceptanceInput{
		SignedCopyInput: signedBy(admin, today().AddDate(0, 0, -1), "pv signe avec reserves"),
		Outcome:         usecase.AcceptanceWith,
		Reservations:    []usecase.ReservationInput{{DeliverableID: &maquette, Description: "Le logo est flou en pied de page."}},
	}
	if _, err := env.sc.SignAcceptance(ctx, issued.ID, in, agency); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("signature anterieure a l'emission : %v", err)
	}
	in.SignedCopyInput = signedBy(admin, today(), "pv signe avec reserves")
	got, err := env.sc.SignAcceptance(ctx, issued.ID, in, agency)
	if err != nil {
		t.Fatalf("PV signe avec reserves : %v", err)
	}
	if got.Status != usecase.AcceptanceStatusReserved || len(got.Reservations) != 1 || got.Reservations[0].Ticket == nil {
		t.Fatalf("reserves : %+v", got)
	}
	var visible bool
	var createdBy *uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT client_visible, created_by FROM tickets WHERE id = $1`, got.Reservations[0].Ticket.ID).
		Scan(&visible, &createdBy); err != nil {
		t.Fatal(err)
	}
	if !visible || createdBy == nil || *createdBy != admin {
		t.Fatalf("ticket de la reserve : visible %v, ouvert par %v", visible, createdBy)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1`, a.email); n != emails {
		t.Fatal("aucun e-mail ne part au client")
	}
	// Un second depot est un remplacement, pas un nouvel exemplaire.
	in.Outcome, in.Reservations = "", nil
	in.SignedCopyInput = signedBy(admin, today(), "encore")
	if _, err := env.sc.SignAcceptance(ctx, issued.ID, in, agency); !errors.Is(err, usecase.ErrSignedCopyExists) {
		t.Fatalf("second exemplaire : %v", err)
	}

	page, err := env.acceptance.PortalGet(ctx, a.userID, issued.ID)
	if err != nil {
		t.Fatal(err)
	}
	if page.SignedCopy == nil || page.Statements != nil {
		t.Fatalf("portail : exemplaire %v, phrases %v", page.SignedCopy, page.Statements)
	}
	if _, _, err := env.sc.PortalOpen(ctx, b.userID, page.SignedCopy.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("exemplaire d'un autre client : %v", err)
	}

	// Un exemplaire de PV se lit avec documents.read ; remplace, il a pu etre
	// la piece d'un autre client : seul documents.manage l'ouvre encore.
	replaced := page.SignedCopy.ID
	if _, err := env.sc.Replace(ctx, replaced, usecase.ReplaceSignedCopyInput{
		File: upload("pv-signe.pdf", pdf("pv signe, bon fichier")), Reason: "Pièce d'un autre dossier déposée par erreur", Actor: admin,
	}, agency); err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.sc.Open(ctx, replaced, team); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("exemplaire remplace ouvert par l'equipe : %v", err)
	}
	if _, f, err := env.sc.Open(ctx, replaced, manageOnly); err != nil {
		t.Fatalf("exemplaire remplace ouvert par l'admin : %v", err)
	} else {
		_ = f.Close()
	}
	after, err := env.acceptance.PortalGet(ctx, a.userID, issued.ID)
	if err != nil || after.SignedCopy == nil {
		t.Fatalf("exemplaire en vigueur : %v", err)
	}
	if _, f, err := env.sc.Open(ctx, after.SignedCopy.ID, team); err != nil {
		t.Fatalf("exemplaire en vigueur d'un PV ouvert par l'equipe : %v", err)
	} else {
		_ = f.Close()
	}

	// Un PV repute accepte recoit l'exemplaire en complement ; une issue
	// saisie dirait autre chose que ce qui est enregistre.
	fileDeliverable(t, pool, env.files, b.projectID, "Site", pdf("site"))
	tacit := issuedReport(t, env.acceptance, b.projectID, admin)
	if _, err := pool.Exec(ctx, `UPDATE acceptance_reports SET outcome = 'tacite', decided_at = now() WHERE id = $1`, tacit.ID); err != nil {
		t.Fatal(err)
	}
	complement := usecase.SignAcceptanceInput{SignedCopyInput: signedBy(admin, today(), "pv tacite signe"), Outcome: usecase.AcceptanceWithout}
	if _, err := env.sc.SignAcceptance(ctx, tacit.ID, complement, agency); !errors.Is(err, usecase.ErrAcceptanceDecided) {
		t.Fatalf("issue saisie sur un PV tacite : %v", err)
	}
	complement.Outcome = ""
	complement.SignedCopyInput = signedBy(admin, today(), "pv tacite signe")
	done, err := env.sc.SignAcceptance(ctx, tacit.ID, complement, agency)
	if err != nil {
		t.Fatalf("complement d'un PV tacite : %v", err)
	}
	if done.Outcome == nil || *done.Outcome != usecase.AcceptanceTacit || len(done.SignedCopies) != 1 || !done.SignedCopies[0].Complement {
		t.Fatalf("PV tacite : %+v", done)
	}

	// Un PV refuse le reste.
	refused := issuedReport(t, env.acceptance, b.projectID, admin)
	if _, err := decideAsShown(t, env.acceptance, b.userID, refused.ID, usecase.AcceptanceRefused, nil, "Le site ne s'affiche pas."); err != nil {
		t.Fatal(err)
	}
	complement.SignedCopyInput = signedBy(admin, today(), "pv refuse signe")
	if _, err := env.sc.SignAcceptance(ctx, refused.ID, complement, agency); !errors.Is(err, usecase.ErrSignedCopyRefused) {
		t.Fatalf("PV refuse : %v", err)
	}
}

func TestUnAvenantSigneHorsPlateformeVautAcceptation(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	env := newSignedEnv(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)
	ticketID := newTicket(t, pool, a.projectID, admin, "evolution")

	draft, err := env.amendments.CreateFromTicket(ctx, ticketID, admin, agency)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.amendments.Update(ctx, draft.ID, usecase.UpdateAmendmentInput{
		Scope: ptr("Une page Carrières."), AmountCents: ptr(int64(125000)), HoursAdded: ptr(12.0), DelayDays: ptr(10),
	}, agency); err != nil {
		t.Fatal(err)
	}
	emails := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1`, a.email)

	for _, access := range []usecase.DocumentAccess{team, budgetsOnly, manageOnly} {
		if _, err := env.sc.SignAmendment(ctx, draft.ID, signedBy(admin, today(), "avenant signe"), access); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("depot sans documents.manage et budgets.read (%+v) : %v", access, err)
		}
	}

	// Brouillon chiffre : emis et accepte d'un coup, sans e-mail.
	got, err := env.sc.SignAmendment(ctx, draft.ID, signedBy(admin, today(), "avenant signe"), agency)
	if err != nil {
		t.Fatalf("avenant emis et signe : %v", err)
	}
	if got.Status != usecase.AmendmentStatusAccepted || got.Numero == nil || got.Decision != nil || len(got.SignedCopies) != 1 {
		t.Fatalf("avenant signe : %+v", got)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM email_outbox WHERE to_address = $1`, a.email); n != emails {
		t.Fatal("aucun e-mail ne part au client")
	}
	// Le report sur le projet fonctionne comme pour une acceptation du portail.
	applied, err := env.amendments.Apply(ctx, draft.ID, admin, agency)
	if err != nil || applied.AppliedAt == nil {
		t.Fatalf("report de l'avenant signe : %v", err)
	}
	hidden, err := env.amendments.Get(ctx, draft.ID, team)
	if err != nil {
		t.Fatal(err)
	}
	if len(hidden.SignedCopies) != 1 || hidden.SignedCopies[0].Filename != "" || hidden.SignedCopies[0].Note != "" {
		t.Fatalf("exemplaire d'un avenant vu sans budgets.read : %+v", hidden.SignedCopies)
	}
	page, err := env.amendments.PortalGet(ctx, a.userID, draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	if page.SignedCopy == nil || page.Statements != nil {
		t.Fatalf("portail : exemplaire %v, phrases %v", page.SignedCopy, page.Statements)
	}

	// Un avenant retire le reste.
	other, err := env.amendments.CreateFromTicket(ctx, ticketID, admin, agency)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.amendments.Update(ctx, other.ID, usecase.UpdateAmendmentInput{
		Scope: ptr("Une page Presse."), AmountCents: ptr(int64(50000)),
	}, agency); err != nil {
		t.Fatal(err)
	}
	if _, err := env.amendments.Issue(ctx, other.ID, admin, agency); err != nil {
		t.Fatal(err)
	}
	if _, err := env.amendments.Withdraw(ctx, other.ID, agency); err != nil {
		t.Fatal(err)
	}
	if _, err := env.sc.SignAmendment(ctx, other.ID, signedBy(admin, today(), "retire"), agency); !errors.Is(err, usecase.ErrSignedCopyRefused) {
		t.Fatalf("avenant retire : %v", err)
	}
}

func TestUnExemplaireSigneMetLeClientSousConservationEtPartAvecLui(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	env := newSignedEnv(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	doc, err := env.sc.CreateSigned(ctx, usecase.CreateSignedDocumentInput{
		ProjectID: a.projectID, Kind: "cahier_des_charges", Title: "Cahier des charges",
		Original: upload("cdc.pdf", pdf("cdc")), Signed: signedBy(admin, today(), "cdc signe"),
	}, agency)
	if err != nil {
		t.Fatal(err)
	}
	first := doc.Versions[0].SignedCopies[0].ID
	if _, err := env.sc.Replace(ctx, first, usecase.ReplaceSignedCopyInput{
		File: upload("cdc-signe.pdf", pdf("cdc signe, bon fichier")), Reason: "Page de signature manquante", Actor: admin,
	}, agency); err != nil {
		t.Fatal(err)
	}
	var keys []string
	rows, err := pool.Query(ctx, `SELECT storage_key FROM signed_copies WHERE project_id = $1`, a.projectID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, k)
	}
	rows.Close()
	if len(keys) != 2 {
		t.Fatalf("%d exemplaire(s)", len(keys))
	}

	// Un exemplaire signe est une preuve : le client est sous conservation.
	erasures := usecase.NewRgpdErasureService(pool, env.files, usecase.NewDiscordService(pool, []byte("test-secret-test-secret-test-secret")), time.Hour, 0, slog.New(slog.NewTextHandler(io.Discard, nil)))
	erasures.SetEvidenceRetention(evidenceRetention)
	if _, err := erasures.Request(ctx, &admin, usecase.RgpdSubjectClient, a.clientID); !errors.Is(err, usecase.ErrEvidenceRetained) {
		t.Fatalf("effacement d'un client sous conservation : %v", err)
	}

	// Force, l'effacement emporte les exemplaires et leurs fichiers, remplace
	// compris.
	item, err := erasures.RequestOverridingEvidence(ctx, &admin, usecase.RgpdSubjectClient, a.clientID, "Demande écrite du client, litige clos")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE rgpd_erasures SET scheduled_for = now() - interval '1 minute' WHERE id = $1`, item.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		worked, err := erasures.Execute(ctx)
		if err != nil {
			t.Fatalf("effacement : %v", err)
		}
		if !worked {
			break
		}
	}
	if n := countRows(t, pool, `SELECT count(*) FROM signed_copies WHERE project_id = $1`, a.projectID); n != 0 {
		t.Fatalf("%d exemplaire(s) restant(s)", n)
	}
	for _, k := range keys {
		if f, err := env.files.Open(k); err == nil {
			_ = f.Close()
			t.Errorf("le fichier %s reste sur le disque", k)
		}
	}
}

func TestLaPurgeRetireLIdentiteDuDeposantDUnExemplaireAncien(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	env := newSignedEnv(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	doc, err := env.sc.CreateSigned(ctx, usecase.CreateSignedDocumentInput{
		ProjectID: a.projectID, Kind: "dpa", Title: "DPA",
		Original: upload("dpa.pdf", pdf("dpa")), Signed: signedBy(admin, today(), "dpa signe"),
	}, agency)
	if err != nil {
		t.Fatal(err)
	}
	id := doc.Versions[0].SignedCopies[0].ID

	// Sept ans plus tot, sous la declaration que seule la purge emploie.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('piilot.evidence_purge', 'on', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE signed_copies SET created_at = now() - interval '7 years' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := env.docs.PurgeEvidence(ctx); err != nil {
		t.Fatalf("purge : %v", err)
	}
	var email, name string
	var by *uuid.UUID
	var sha []byte
	if err := pool.QueryRow(ctx, `SELECT uploader_email, uploader_name, uploaded_by, sha256 FROM signed_copies WHERE id = $1`, id).
		Scan(&email, &name, &by, &sha); err != nil {
		t.Fatal(err)
	}
	if email != "" || name != "" || by != nil || len(sha) != 32 {
		t.Fatalf("apres la purge : %q %q %v, empreinte %d octets", email, name, by, len(sha))
	}
}

func TestUnFichierRemplaceDUnAutreClientEstEffaceEtSaTraceReste(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	env := newSignedEnv(t, pool)
	admin, _ := createUser(t, pool, "admin")
	a := newPortalClient(t, pool)
	purgeEvidence(t, pool, a.projectID)

	// Le devis signe d'un autre client, depose par erreur sur le projet de a.
	wrong := signedBy(admin, today(), "devis signe par un autre client")
	wrong.Note = "Reçu de l'autre client par e-mail"
	doc, err := env.sc.CreateSigned(ctx, usecase.CreateSignedDocumentInput{
		ProjectID: a.projectID, Kind: "devis", Title: "Devis 2026-031",
		Original: upload("devis.pdf", pdf("devis original")), Signed: wrong,
	}, agency)
	if err != nil {
		t.Fatal(err)
	}
	first := doc.Versions[0].SignedCopies[0]
	var key string
	if err := pool.QueryRow(ctx, `SELECT storage_key FROM signed_copies WHERE id = $1`, first.ID).Scan(&key); err != nil {
		t.Fatal(err)
	}
	replace := func(id uuid.UUID, otherClient bool, access usecase.DocumentAccess) error {
		_, err := env.sc.Replace(ctx, id, usecase.ReplaceSignedCopyInput{
			File: upload("devis-signe.pdf", pdf("devis signe par a")), Reason: "Devis d'un autre client déposé par erreur",
			OtherClient: otherClient, Actor: admin, IP: "198.51.100.7", UserAgent: "test",
		}, access)
		return err
	}

	// L'equipe n'efface rien.
	if err := replace(first.ID, true, team); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("effacement par l'equipe : %v", err)
	}
	if f, err := env.files.Open(key); err != nil {
		t.Fatalf("le fichier reste apres un refus : %v", err)
	} else {
		_ = f.Close()
	}

	if err := replace(first.ID, true, agency); err != nil {
		t.Fatalf("remplacement d'une piece d'un autre client : %v", err)
	}

	// Le fichier a quitte le disque ; plus personne ne le sert.
	if f, err := env.files.Open(key); err == nil {
		_ = f.Close()
		t.Fatal("le fichier de l'autre client reste sur le disque")
	}
	if _, _, err := env.sc.Open(ctx, first.ID, agency); !errors.Is(err, usecase.ErrSignedCopyErased) {
		t.Fatalf("fichier efface servi a l'agence : %v", err)
	}
	if _, _, err := env.sc.PortalOpen(ctx, a.userID, first.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("fichier efface servi au client : %v", err)
	}

	// La ligne reste : dates, empreinte, motif ; ni nom ni note.
	detail, err := env.docs.Get(ctx, doc.ID, agency)
	if err != nil {
		t.Fatal(err)
	}
	copies := detail.Versions[0].SignedCopies
	if len(copies) != 2 {
		t.Fatalf("%d exemplaire(s)", len(copies))
	}
	gone, current := copies[0], copies[1]
	if gone.ID != first.ID || gone.FileErasedAt == nil || gone.Filename != "" || gone.Note != "" ||
		gone.Sha256 != first.Sha256 || gone.SignedOn != first.SignedOn || !gone.UploadedAt.Equal(first.UploadedAt) ||
		gone.ReplacedAt == nil || gone.ReplacedReason != "Devis d'un autre client déposé par erreur" {
		t.Fatalf("trace du fichier efface : %+v", gone)
	}
	if !gone.FileErasedAt.Equal(*gone.ReplacedAt) {
		t.Fatalf("efface au remplacement : %v, remplace %v", gone.FileErasedAt, gone.ReplacedAt)
	}
	if current.FileErasedAt != nil || current.Filename != "devis-signe.pdf" || current.ReplacesID == nil {
		t.Fatalf("exemplaire en vigueur : %+v", current)
	}
	if detail.Versions[0].AcceptedAt == nil {
		t.Fatal("l'effacement ne change pas la decision")
	}

	// Le journal garde l'effacement, avec l'empreinte de ce qui part.
	if n := countRows(t, pool,
		`SELECT count(*) FROM audit_log WHERE action = 'signed_copy.file_erased' AND target_id = $1
		   AND actor_id = $2 AND details->>'sha256' = $3 AND details->>'cause' = 'other_client'
		   AND details->>'replaced_by' = $4 AND NOT details ? 'reason'`,
		first.ID.String(), admin, first.Sha256, current.ID.String()); n != 1 {
		t.Fatalf("%d effacement(s) au journal", n)
	}
	if n := countRows(t, pool,
		`SELECT count(*) FROM audit_log WHERE action = 'signed_copy.replaced' AND target_id = $1 AND details->>'other_client' = 'true'`,
		first.ID.String()); n != 1 {
		t.Fatalf("%d remplacement(s) au journal", n)
	}

	// Le dossier de preuve garde la ligne, sans le fichier.
	ev, err := env.docs.Evidence(ctx, a.projectID)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := env.docs.WriteEvidence(&buf, ev); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		SignedCopies []map[string]any `json:"signed_copies"`
	}
	files := map[string]bool{}
	for _, f := range zr.File {
		files[f.Name] = true
		if f.Name == "MANIFEST.json" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			if err := json.NewDecoder(rc).Decode(&manifest); err != nil {
				t.Fatal(err)
			}
			_ = rc.Close()
		}
	}
	for name := range files {
		if bytes.HasPrefix([]byte(name), []byte("exemplaires-signes/"+first.ID.String()[:8])) {
			t.Errorf("le dossier de preuve sert le fichier efface : %s", name)
		}
	}
	if len(manifest.SignedCopies) != 2 {
		t.Fatalf("manifeste : %d exemplaire(s)", len(manifest.SignedCopies))
	}
	for _, c := range manifest.SignedCopies {
		switch c["id"] {
		case first.ID.String():
			if c["file_erased_at"] == nil || c["path"] != "" || c["filename"] != "" || c["sha256"] != first.Sha256 || c["verified"] != false {
				t.Errorf("manifeste, fichier efface : %v", c)
			}
		case current.ID.String():
			if c["file_erased_at"] != nil || c["verified"] != true || !files[c["path"].(string)] {
				t.Errorf("manifeste, exemplaire en vigueur : %v", c)
			}
		}
	}

	// L'export RGPD le signale, sans le servir.
	q := db.New(pool)
	rows, err := q.RgpdClientSignedCopies(ctx, db.RgpdClientSignedCopiesParams{Subject: a.clientID, After: uuid.Nil, PageSize: 100})
	if err != nil || len(rows) != 2 {
		t.Fatalf("export des exemplaires : %d ligne(s), %v", len(rows), err)
	}
	for _, r := range rows {
		var data map[string]any
		if err := json.Unmarshal(r.Data, &data); err != nil {
			t.Fatal(err)
		}
		if r.ID == first.ID && (data["replaced"] != true || data["file_erased_at"] == nil) {
			t.Errorf("export du fichier efface : %v", data)
		}
	}
	exported, err := q.RgpdClientFiles(ctx, db.RgpdClientFilesParams{Subject: a.clientID, After: uuid.Nil, PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range exported {
		if f.ID == first.ID {
			t.Fatal("l'export RGPD sert le fichier efface")
		}
	}

	// Un fichier que le disque aurait garde (echec, arret avant l'effacement) :
	// la purge quotidienne le retire.
	if err := os.WriteFile(filepath.Join(env.dir, key), pdf("reste"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := env.docs.PurgeEvidence(ctx); err != nil {
		t.Fatalf("purge : %v", err)
	}
	if f, err := env.files.Open(key); err == nil {
		_ = f.Close()
		t.Fatal("la purge laisse le fichier efface sur le disque")
	}

	// La garde : on n'efface qu'au remplacement, une fois, et rien ne revient.
	erase := `UPDATE signed_copies SET file_erased_at = now(), filename = '', note = '' WHERE id = $1`
	if _, err := pool.Exec(ctx, erase, current.ID); err == nil {
		t.Fatal("effacement d'un exemplaire en vigueur")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO signed_copies (
		    project_id, document_version_id, original_sha256, signed_on, channel, filename, content_type,
		    size_bytes, storage_key, sha256, uploader_email, uploader_name, file_erased_at)
		SELECT project_id, document_version_id, original_sha256, signed_on, channel, '', content_type,
		       size_bytes, 'cle-inedite', sha256, uploader_email, uploader_name, now()
		FROM signed_copies WHERE id = $1`, first.ID); err == nil {
		t.Fatal("un exemplaire depose deja efface")
	}
	if _, err := pool.Exec(ctx, `UPDATE signed_copies SET file_erased_at = NULL, filename = 'devis.pdf' WHERE id = $1`, first.ID); err == nil {
		t.Fatal("un fichier efface revient")
	}
	if err := replace(current.ID, false, agency); err != nil {
		t.Fatalf("remplacement ordinaire : %v", err)
	}
	if _, f, err := env.sc.Open(ctx, current.ID, agency); err != nil {
		t.Fatalf("un remplacement ordinaire garde le fichier : %v", err)
	} else {
		_ = f.Close()
	}
	if _, err := pool.Exec(ctx, erase, current.ID); err == nil {
		t.Fatal("effacement apres coup, hors du remplacement")
	}

	// L'effacement du client passe sur le fichier deja parti.
	erasures := usecase.NewRgpdErasureService(pool, env.files, usecase.NewDiscordService(pool, []byte("test-secret-test-secret-test-secret")), time.Hour, 0, slog.New(slog.NewTextHandler(io.Discard, nil)))
	erasures.SetEvidenceRetention(evidenceRetention)
	item, err := erasures.RequestOverridingEvidence(ctx, &admin, usecase.RgpdSubjectClient, a.clientID, "Demande écrite du client, litige clos")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE rgpd_erasures SET scheduled_for = now() - interval '1 minute' WHERE id = $1`, item.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		worked, err := erasures.Execute(ctx)
		if err != nil {
			t.Fatalf("effacement : %v", err)
		}
		if !worked {
			break
		}
	}
	if n := countRows(t, pool, `SELECT count(*) FROM signed_copies WHERE project_id = $1`, a.projectID); n != 0 {
		t.Fatalf("%d exemplaire(s) restant(s)", n)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM rgpd_erasures WHERE id = $1 AND status = 'done'`, item.ID); n != 1 {
		t.Fatal("l'effacement du client n'a pas abouti")
	}
}
