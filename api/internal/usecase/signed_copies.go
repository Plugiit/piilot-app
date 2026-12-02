package usecase

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/repository/db"
	"github.com/plugiit/piilot-app/api/internal/zone"
)

// Exemplaires signes hors plateforme (1.7.2). Le client a signe un devis, un
// PV ou un avenant sur papier, ou l'a renvoye signe par e-mail : l'admin
// depose l'exemplaire signe a cote de l'original, et ce depot vaut la decision
// du client. Conception : docs/documents-de-projet.md, § 1.7.
//
// La preuve reste distincte d'un accuse : aucune ligne n'entre dans
// `acknowledgements`, aucune phrase n'est « validee », aucune adresse IP du
// client n'est inscrite. La ligne dit « exemplaire signe hors plateforme,
// depose par X ». Aucun e-mail ne part au client.

// Canaux par lesquels l'exemplaire signe est arrive.
const (
	SignedChannelEmail  = "email"
	SignedChannelPost   = "courrier"
	SignedChannelESign  = "signature_electronique"
	SignedChannelOther  = "autre"
	maxSignedCopyNote   = 2000
	maxSignedCopyReason = 500
	minSignedCopyReason = 10
)

// minSignedOn borne la date de signature par le bas : une piece publiee ou
// emise avec son exemplaire peut avoir ete signee bien avant d'arriver dans
// Piilot (projet repris), mais pas en l'an 1, faute de frappe qui antidaterait
// la decision et neutraliserait la garantie d'un PV.
var minSignedOn = time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)

var signedChannels = map[string]bool{
	SignedChannelEmail: true, SignedChannelPost: true, SignedChannelESign: true, SignedChannelOther: true,
}

// ErrSignedCopyExists : la cible a deja son exemplaire signe.
var ErrSignedCopyExists = &domain.Error{
	Status: http.StatusConflict, Code: "SIGNED_COPY_EXISTS",
	Message: "Un exemplaire signé est déjà déposé : remplacez-le si le fichier est erroné",
}

// ErrSignedCopyReplaced : on ne remplace que l'exemplaire en vigueur.
var ErrSignedCopyReplaced = &domain.Error{
	Status: http.StatusConflict, Code: "SIGNED_COPY_REPLACED",
	Message: "Cet exemplaire a déjà été remplacé : remplacez le plus récent",
}

// ErrSignedCopyErased : le fichier etait la piece d'un autre client et a ete
// efface au remplacement. La ligne reste, sans fichier a servir.
var ErrSignedCopyErased = &domain.Error{
	Status: http.StatusGone, Code: "SIGNED_COPY_ERASED",
	Message: "Fichier effacé : c'était la pièce d'un autre client",
}

// ErrSignedCopyRefused : la piece a ete refusee ou retiree. Un exemplaire
// signe ne la fait pas revivre : il se depose sur la suivante.
var ErrSignedCopyRefused = &domain.Error{
	Status: http.StatusConflict, Code: "DECISION_REFUSED",
	Message: "Cette pièce a été refusée ou retirée : déposez l'exemplaire signé sur la suivante",
}

// ErrSignedCopyOutdated : une version plus recente a ete publiee depuis.
var ErrSignedCopyOutdated = &domain.Error{
	Status: http.StatusConflict, Code: "VERSION_OUTDATED",
	Message: "Une version plus récente a été publiée : l'exemplaire signé se dépose sur la version en vigueur",
}

// SignedCopy est un exemplaire signe, tel que l'agence le lit.
type SignedCopy struct {
	ID        uuid.UUID `json:"id"`
	Filename  string    `json:"filename"`
	SizeBytes int64     `json:"size_bytes"`
	Sha256    string    `json:"sha256"`
	// Date de signature, AAAA-MM-JJ.
	SignedOn string `json:"signed_on"`
	Channel  string `json:"channel"`
	Note     string `json:"note"`
	// L'issue que ce depot a portee ; nulle pour un complement (la piece
	// avait deja sa decision) et pour un remplacement.
	Decision *string `json:"decision"`
	// Motif d'un refus de PV, saisi d'apres l'exemplaire ; vide sinon.
	Reason string `json:"reason"`
	// Deposee alors que la decision etait deja prise (portail, recette
	// tacite) : elle la complete sans la changer.
	Complement   bool      `json:"complement"`
	UploadedAt   time.Time `json:"uploaded_at"`
	UploaderName string    `json:"uploader_name"`
	// Remplacement d'un fichier errone : la ligne qu'il remplace, et le motif.
	ReplacesID    *uuid.UUID `json:"replaces_id"`
	ReplaceReason string     `json:"replace_reason"`
	// Remplace depuis, et pourquoi. Nul : exemplaire en vigueur.
	ReplacedAt     *time.Time `json:"replaced_at"`
	ReplacedReason string     `json:"replaced_reason"`
	// Fichier efface au remplacement : c'etait la piece d'un autre client. La
	// ligne garde ses dates, son empreinte et le motif, sans nom ni note.
	FileErasedAt *time.Time `json:"file_erased_at"`
}

// PortalSignedCopy est l'exemplaire en vigueur, tel que le client le voit :
// ni l'auteur du depot ni les fichiers remplaces.
type PortalSignedCopy struct {
	ID        uuid.UUID `json:"id"`
	Filename  string    `json:"filename"`
	SizeBytes int64     `json:"size_bytes"`
	Sha256    string    `json:"sha256"`
	SignedOn  string    `json:"signed_on"`
	Channel   string    `json:"channel"`
}

// SignedCopyInput est un exemplaire signe a deposer.
type SignedCopyInput struct {
	File UploadedFile
	// Date de signature, AAAA-MM-JJ.
	SignedOn  string
	Channel   string
	Note      string
	Actor     uuid.UUID
	IP        string
	UserAgent string
}

// signedMeta est la saisie verifiee.
type signedMeta struct {
	signedOn time.Time
	channel  string
	note     string
}

// SignedCopyService depose, remplace et sert les exemplaires signes. Il
// s'appuie sur les services des trois pieces pour publier ou emettre en meme
// temps, et pour rendre leur ecran a jour.
type SignedCopyService struct {
	pool       *pgxpool.Pool
	q          *db.Queries
	docs       *DocumentService
	acceptance *AcceptanceService
	amendments *AmendmentService
	bus        Bus
	log        *slog.Logger
	now        func() time.Time
}

// NewSignedCopyService construit le service.
func NewSignedCopyService(pool *pgxpool.Pool, docs *DocumentService, acceptance *AcceptanceService, amendments *AmendmentService, bus Bus, log *slog.Logger) *SignedCopyService {
	return &SignedCopyService{
		pool: pool, q: db.New(pool), docs: docs, acceptance: acceptance, amendments: amendments, bus: bus,
		log: log, now: time.Now,
	}
}

// SetClock remplace l'horloge : la date de signature ne peut pas etre future.
func (s *SignedCopyService) SetClock(now func() time.Time) { s.now = now }

// requireManage : deposer un exemplaire signe vaut decision du client, c'est
// un geste d'admin (documents.manage). La route le garde deja ; le service le
// redit, pour qu'aucun autre chemin ne l'oublie.
func requireManage(access DocumentAccess) error {
	if !access.Evidence {
		return domain.ErrForbidden.WithMessage("Déposer un exemplaire signé demande la permission documents.manage")
	}
	return nil
}

// meta verifie la date, le canal et la note.
func (s *SignedCopyService) meta(in SignedCopyInput) (signedMeta, error) {
	signedOn, err := time.ParseInLocation(dateLayout, strings.TrimSpace(in.SignedOn), zone.Location())
	if err != nil {
		return signedMeta{}, domain.ErrValidation.WithDetails(map[string]any{"signed_on": "Date de signature attendue, au format AAAA-MM-JJ"})
	}
	if signedOn.Before(minSignedOn) {
		return signedMeta{}, domain.ErrValidation.WithDetails(map[string]any{"signed_on": "Date de signature invalide"})
	}
	today := s.now().In(zone.Location())
	if signedOn.After(time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, zone.Location())) {
		return signedMeta{}, domain.ErrValidation.WithDetails(map[string]any{"signed_on": "La date de signature ne peut pas être dans le futur"})
	}
	if !signedChannels[in.Channel] {
		return signedMeta{}, domain.ErrValidation.WithDetails(map[string]any{
			"channel": "Valeur attendue : email, courrier, signature_electronique ou autre",
		})
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > maxSignedCopyNote {
		return signedMeta{}, domain.ErrValidation.WithDetails(map[string]any{
			"note": fmt.Sprintf("La note ne dépasse pas %d caractères", maxSignedCopyNote),
		})
	}
	return signedMeta{signedOn: signedOn, channel: in.Channel, note: note}, nil
}

// notBefore refuse une signature datee d'avant la publication ou l'emission
// de la piece : le client n'a pas pu signer ce qui n'existait pas encore.
// Ne vaut que pour une piece deja publiee : une piece publiee avec son
// exemplaire peut avoir ete signee sur papier avant d'arriver dans Piilot.
func notBefore(m signedMeta, published time.Time, what string) error {
	p := published.In(zone.Location())
	day := time.Date(p.Year(), p.Month(), p.Day(), 0, 0, 0, 0, zone.Location())
	if m.signedOn.Before(day) {
		return domain.ErrValidation.WithDetails(map[string]any{
			"signed_on": fmt.Sprintf("La date de signature précède %s, le %d %s %d", what, p.Day(), frenchMonths[p.Month()-1], p.Year()),
		})
	}
	return nil
}

// depositTarget dit sur quoi porte l'exemplaire et ce qu'il decide.
type depositTarget struct {
	projectID   uuid.UUID
	versionID   *uuid.UUID
	reportID    *uuid.UUID
	amendmentID *uuid.UUID
	original    []byte
	decision    *string
	input       map[string]any
}

// insert inscrit l'exemplaire. Le declencheur signed_copies_check refait les
// controles de la cible ; signed_copies_apply pose la decision.
func insertSignedCopy(
	ctx context.Context, q *db.Queries, t depositTarget, m signedMeta, f storedFile, actor uuid.UUID,
) (db.InsertSignedCopyRow, error) {
	who, err := q.GetAcknowledgingUser(ctx, actor)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.InsertSignedCopyRow{}, domain.ErrUnauthorized
		}
		return db.InsertSignedCopyRow{}, fmt.Errorf("lecture du compte : %w", err)
	}
	input := []byte("{}")
	if t.input != nil {
		if input, err = json.Marshal(t.input); err != nil {
			return db.InsertSignedCopyRow{}, fmt.Errorf("encodage de la saisie : %w", err)
		}
	}
	row, err := q.InsertSignedCopy(ctx, db.InsertSignedCopyParams{
		ProjectID: t.projectID, DocumentVersionID: t.versionID, AcceptanceReportID: t.reportID, AmendmentID: t.amendmentID,
		OriginalSha256: t.original, Decision: t.decision, Input: input,
		SignedOn: m.signedOn, Channel: m.channel, Note: m.note,
		Filename: f.filename, SizeBytes: f.size, StorageKey: f.key, Sha256: f.sha256,
		UploadedBy: &actor, UploaderEmail: who.Email, UploaderName: who.Name,
	})
	if err != nil {
		if constraintOf(err) == "signed_copies_version_unique" || constraintOf(err) == "signed_copies_report_unique" ||
			constraintOf(err) == "signed_copies_amendment_unique" {
			return db.InsertSignedCopyRow{}, ErrSignedCopyExists
		}
		return db.InsertSignedCopyRow{}, fmt.Errorf("enregistrement de l'exemplaire signe : %w", err)
	}
	return row, nil
}

// constraintOf rend la contrainte en cause d'une erreur de la base.
func constraintOf(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.ConstraintName
	}
	return ""
}

// auditSigned ecrit le depot au journal, dans sa transaction : le journal ne
// dit jamais qu'un exemplaire a ete depose s'il ne l'a pas ete.
func auditSigned(ctx context.Context, q *db.Queries, in SignedCopyInput, action, targetType string, targetID uuid.UUID, details map[string]any) error {
	who, err := q.GetAcknowledgingUser(ctx, in.Actor)
	if err != nil {
		return fmt.Errorf("lecture du compte : %w", err)
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("details de l'audit : %w", err)
	}
	actor := in.Actor
	if err := q.InsertAudit(ctx, db.InsertAuditParams{
		ActorID: &actor, ActorEmail: who.Email, Action: action, TargetType: targetType, TargetID: targetID.String(),
		Ip: truncate(in.IP, 64), UserAgent: truncate(in.UserAgent, 300), Details: raw,
	}); err != nil {
		return fmt.Errorf("audit : %w", err)
	}
	return nil
}

// signedDetails : ce que le journal retient d'un depot.
func signedDetails(id uuid.UUID, m signedMeta, f storedFile, decision *string) map[string]any {
	return map[string]any{
		"signed_copy_id": id, "signed_on": m.signedOn.Format(dateLayout), "channel": m.channel,
		"sha256": hex.EncodeToString(f.sha256), "decision": decision, "complement": decision == nil,
	}
}

// --- Documents --------------------------------------------------------------

// SignVersion depose l'exemplaire signe d'une version de document :
//   - un brouillon est publie en meme temps, sans e-mail, et accepte ;
//   - la version courante en attente devient acceptee ;
//   - une version deja acceptee (portail) recoit l'exemplaire en complement.
func (s *SignedCopyService) SignVersion(ctx context.Context, versionID uuid.UUID, in SignedCopyInput, access DocumentAccess) (ProjectDocumentDetail, error) {
	if err := requireManage(access); err != nil {
		return ProjectDocumentDetail{}, err
	}
	m, err := s.meta(in)
	if err != nil {
		return ProjectDocumentDetail{}, err
	}

	version, err := s.q.GetDocumentVersion(ctx, versionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDocumentDetail{}, domain.ErrNotFound
		}
		return ProjectDocumentDetail{}, fmt.Errorf("lecture de la version : %w", err)
	}
	if access.restricted(version.Kind) {
		return ProjectDocumentDetail{}, domain.ErrForbidden
	}
	if version.Expects != DocumentExpectsAccept {
		return ProjectDocumentDetail{}, domain.ErrValidation.WithDetails(map[string]any{
			"document": "Ce document se lit, il ne s'accepte pas : il n'a pas d'exemplaire signé",
		})
	}

	stored, err := s.docs.store(in.File)
	if err != nil {
		return ProjectDocumentDetail{}, err
	}
	if err := s.signVersion(ctx, version.DocumentID, versionID, in, m, stored, false); err != nil {
		s.docs.discard(stored.key)
		return ProjectDocumentDetail{}, err
	}
	return s.docs.Get(ctx, version.DocumentID, access)
}

// CreateSignedDocumentInput : un document deja signe, depose d'un coup avec
// son original.
type CreateSignedDocumentInput struct {
	ProjectID uuid.UUID
	Kind      string
	Title     string
	Original  UploadedFile
	Signed    SignedCopyInput
}

// CreateSigned depose un document avec son original et son exemplaire
// signe : la premiere version est publiee deja acceptee, sans e-mail
// « nouveau document » ni demande d'accuse.
func (s *SignedCopyService) CreateSigned(ctx context.Context, in CreateSignedDocumentInput, access DocumentAccess) (ProjectDocumentDetail, error) {
	if err := requireManage(access); err != nil {
		return ProjectDocumentDetail{}, err
	}
	expects, ok := documentKinds[in.Kind]
	if !ok {
		return ProjectDocumentDetail{}, domain.ErrValidation.WithDetails(map[string]any{"kind": "Type de document inconnu"})
	}
	if expects != DocumentExpectsAccept {
		return ProjectDocumentDetail{}, domain.ErrValidation.WithDetails(map[string]any{
			"kind": "Ce type de document se lit, il ne s'accepte pas : il n'a pas d'exemplaire signé",
		})
	}
	if access.restricted(in.Kind) {
		return ProjectDocumentDetail{}, domain.ErrForbidden.WithMessage("Ce type de document porte des montants : il demande la permission budgets.read")
	}
	title, err := cleanDocumentTitle(in.Title)
	if err != nil {
		return ProjectDocumentDetail{}, err
	}
	m, err := s.meta(in.Signed)
	if err != nil {
		return ProjectDocumentDetail{}, err
	}
	if _, err := s.q.GetProjectForDocuments(ctx, in.ProjectID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDocumentDetail{}, domain.ErrNotFound
		}
		return ProjectDocumentDetail{}, fmt.Errorf("lecture du projet : %w", err)
	}

	original, err := s.docs.store(in.Original)
	if err != nil {
		return ProjectDocumentDetail{}, err
	}
	signed, err := s.docs.store(in.Signed.File)
	if err != nil {
		s.docs.discard(original.key)
		var de *domain.Error
		if errors.As(err, &de) && de.Code == domain.ErrValidation.Code {
			// Le message du champ « file » vise ici le second fichier.
			return ProjectDocumentDetail{}, domain.ErrValidation.WithDetails(map[string]any{"signed_file": de.Details["file"]})
		}
		return ProjectDocumentDetail{}, err
	}

	documentID, err := s.createSigned(ctx, in, title, original, signed, m)
	if err != nil {
		s.docs.discard(original.key)
		s.docs.discard(signed.key)
		return ProjectDocumentDetail{}, err
	}
	return s.docs.Get(ctx, documentID, access)
}

func (s *SignedCopyService) createSigned(
	ctx context.Context, in CreateSignedDocumentInput, title string, original, signed storedFile, m signedMeta,
) (uuid.UUID, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	actor := in.Signed.Actor
	documentID, err := q.CreateProjectDocument(ctx, db.CreateProjectDocumentParams{
		ProjectID: in.ProjectID, Kind: in.Kind, Title: title, Expects: DocumentExpectsAccept, CreatedBy: &actor,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("creation du document : %w", err)
	}
	versionID, err := q.CreateDocumentVersion(ctx, original.params(documentID, actor))
	if err != nil {
		return uuid.Nil, fmt.Errorf("enregistrement de la version : %w", err)
	}
	if err := s.signVersionIn(ctx, q, documentID, versionID, in.Signed, m, signed, true); err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, fmt.Errorf("validation de la transaction : %w", err)
	}
	return documentID, nil
}

func (s *SignedCopyService) signVersion(
	ctx context.Context, documentID, versionID uuid.UUID, in SignedCopyInput, m signedMeta, f storedFile, created bool,
) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.signVersionIn(ctx, s.q.WithTx(tx), documentID, versionID, in, m, f, created); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("validation de la transaction : %w", err)
	}
	return nil
}

// signVersionIn publie au besoin, inscrit l'exemplaire, previent l'equipe et
// ecrit le journal, dans la transaction de l'appelant. Sous le verrou du
// document : un accuse du client ou une publication au meme moment attend,
// et l'issue se decide sur l'etat qui suit.
func (s *SignedCopyService) signVersionIn(
	ctx context.Context, q *db.Queries, documentID, versionID uuid.UUID, in SignedCopyInput, m signedMeta, f storedFile, created bool,
) error {
	if _, err := q.LockProjectDocument(ctx, documentID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("verrou du document : %w", err)
	}
	version, err := q.GetDocumentVersion(ctx, versionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("lecture de la version : %w", err)
	}

	published := false
	accept := AckAccept
	decision := &accept
	switch {
	case version.PublishedAt == nil:
		// Brouillon : publie avec son exemplaire, sans e-mail au client.
		numero, err := q.NextDocumentVersionNumero(ctx, documentID)
		if err != nil {
			return fmt.Errorf("numero de version : %w", err)
		}
		n, err := q.PublishDocumentVersion(ctx, db.PublishDocumentVersionParams{ID: versionID, Numero: &numero, PublishedBy: &in.Actor})
		if err != nil {
			return fmt.Errorf("publication : %w", err)
		}
		if n == 0 {
			return domain.ErrConflict.WithMessage("Cette version est déjà publiée")
		}
		if err := q.SetProjectDocumentCurrentVersion(ctx, db.SetProjectDocumentCurrentVersionParams{
			ID: documentID, VersionID: &versionID,
		}); err != nil {
			return fmt.Errorf("version courante : %w", err)
		}
		published = true
		if version, err = q.GetDocumentVersion(ctx, versionID); err != nil {
			return fmt.Errorf("relecture de la version : %w", err)
		}
	case version.AcceptedAt != nil:
		// Deja acceptee sur le portail : l'exemplaire la complete.
		decision = nil
		if err := notBefore(m, *version.PublishedAt, "la publication de cette version"); err != nil {
			return err
		}
	case version.CurrentVersionID == nil || *version.CurrentVersionID != versionID:
		return ErrSignedCopyOutdated
	default:
		if err := notBefore(m, *version.PublishedAt, "la publication de cette version"); err != nil {
			return err
		}
	}

	row, err := insertSignedCopy(ctx, q, depositTarget{
		projectID: version.ProjectID, versionID: &versionID, original: version.Sha256, decision: decision,
	}, m, f, in.Actor)
	if err != nil {
		return err
	}

	if decision != nil {
		project, err := q.GetProjectForDocuments(ctx, version.ProjectID)
		if err != nil {
			return fmt.Errorf("lecture du projet : %w", err)
		}
		recipients, err := q.ListDocumentNotificationRecipients(ctx, db.ListDocumentNotificationRecipientsParams{
			VersionID: versionID, ActorID: in.Actor,
		})
		if err != nil {
			return fmt.Errorf("recherche des destinataires : %w", err)
		}
		projectID := version.ProjectID
		if err := deliver(ctx, q, s.bus, notice{
			Kind: NotifyDocumentAccepted, ActorID: in.Actor,
			Payload: map[string]any{
				"title": version.Title, "project": project.Name, "kind": version.Kind,
				"version": version.Numero, "document_id": documentID,
				"signed_copy": true, "channel": m.channel,
			},
			ProjectID: &projectID, Recipients: recipients,
		}); err != nil {
			return err
		}
	}

	details := signedDetails(row.ID, m, f, decision)
	details["document_id"], details["version"], details["published"], details["created"] = documentID, version.Numero, published, created
	return auditSigned(ctx, q, in, "document.signed_copy_added", "document_version", versionID, details)
}

// --- PV de recette ------------------------------------------------------------

// SignAcceptanceInput : l'exemplaire signe d'un PV et l'issue qu'il porte.
type SignAcceptanceInput struct {
	SignedCopyInput
	// sans_reserves, avec_reserves ou refus. Vide pour un complement, sur un
	// PV deja accepte ou repute accepte.
	Outcome      string
	Reservations []ReservationInput
	Reason       string
}

// SignAcceptance depose l'exemplaire signe d'un PV :
//   - un brouillon est emis en meme temps, sans e-mail ni compte du portail
//     exige, et recoit l'issue de l'exemplaire ;
//   - un PV en attente recoit son issue ;
//   - un PV deja accepte, avec ou sans reserves, ou repute accepte, recoit
//     l'exemplaire en complement ;
//   - un PV refuse le reste (409).
//
// Les reserves deviennent des tickets, ouverts au nom de l'admin et visibles
// du client ; la cloture et la validation des livrables suivent comme pour
// une reponse sur le portail.
func (s *SignedCopyService) SignAcceptance(ctx context.Context, id uuid.UUID, in SignAcceptanceInput, access DocumentAccess) (AcceptanceReportDetail, error) {
	if err := requireManage(access); err != nil {
		return AcceptanceReportDetail{}, err
	}
	m, err := s.meta(in.SignedCopyInput)
	if err != nil {
		return AcceptanceReportDetail{}, err
	}
	var (
		reservations []ReservationInput
		reason       string
	)
	if in.Outcome != "" {
		if reservations, reason, err = validateDecision(AcceptanceDecisionInput{
			Outcome: in.Outcome, Reservations: in.Reservations, Reason: in.Reason,
		}); err != nil {
			return AcceptanceReportDetail{}, err
		}
	}

	if _, err := s.q.GetAcceptanceReport(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AcceptanceReportDetail{}, domain.ErrNotFound
		}
		return AcceptanceReportDetail{}, fmt.Errorf("lecture du PV : %w", err)
	}

	stored, err := s.docs.store(in.File)
	if err != nil {
		return AcceptanceReportDetail{}, err
	}
	if err := s.signAcceptance(ctx, id, in, m, stored, reservations, reason); err != nil {
		s.docs.discard(stored.key)
		return AcceptanceReportDetail{}, err
	}
	return s.acceptance.Get(ctx, id, access)
}

func (s *SignedCopyService) signAcceptance(
	ctx context.Context, id uuid.UUID, in SignAcceptanceInput, m signedMeta, f storedFile, reservations []ReservationInput, reason string,
) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	report, err := q.LockAcceptanceReport(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("verrou du PV : %w", err)
	}

	issued := false
	switch {
	case report.IssuedAt == nil:
		if in.Outcome == "" {
			return domain.ErrValidation.WithDetails(map[string]any{"outcome": "Indiquez l'issue que porte l'exemplaire signé"})
		}
		if report, err = s.acceptance.issueIn(ctx, q, id, in.Actor, false); err != nil {
			return err
		}
		issued = true
	case report.Outcome == nil:
		if in.Outcome == "" {
			return domain.ErrValidation.WithDetails(map[string]any{"outcome": "Indiquez l'issue que porte l'exemplaire signé"})
		}
		if err := notBefore(m, *report.IssuedAt, "l'émission du PV"); err != nil {
			return err
		}
	case *report.Outcome == AcceptanceRefused:
		return ErrSignedCopyRefused
	default:
		// Deja accepte sur le portail, ou repute accepte : l'exemplaire le
		// complete. Une issue saisie dirait autre chose que ce qui est
		// enregistre, sans doute parce que le client a repondu entre-temps.
		if in.Outcome != "" {
			return ErrAcceptanceDecided
		}
		if err := notBefore(m, *report.IssuedAt, "l'émission du PV"); err != nil {
			return err
		}
	}

	var decision *string
	var input map[string]any
	if in.Outcome != "" {
		outcome := in.Outcome
		decision = &outcome
		input = map[string]any{"reservations": reservations, "reason": reason}
	}

	content, err := decodeAcceptanceContent(report.Content)
	if err != nil {
		return err
	}
	titles := map[uuid.UUID]string{}
	for _, d := range content.Deliverables {
		titles[d.ID] = d.Title
	}
	for _, rv := range reservations {
		if rv.DeliverableID == nil {
			continue
		}
		if _, ok := titles[*rv.DeliverableID]; !ok {
			return domain.ErrValidation.WithDetails(map[string]any{
				"reservations": "Une réserve vise un livrable qui n'est pas dans ce PV",
			})
		}
	}

	row, err := insertSignedCopy(ctx, q, depositTarget{
		projectID: report.ProjectID, reportID: &id, original: report.ContentSha256, decision: decision, input: input,
	}, m, f, in.Actor)
	if err != nil {
		return err
	}

	if decision != nil {
		// Ouvertes par l'admin, d'apres l'exemplaire : visibles du client,
		// sans e-mail a l'equipe comme un ticket du portail.
		if err := s.acceptance.openReservations(ctx, q, report, *decision, reservations, titles, CreateTicketInput{
			CreatedBy: &in.Actor, ClientVisible: true,
		}); err != nil {
			return err
		}
		about, err := q.GetAcceptanceReport(ctx, id)
		if err != nil {
			return fmt.Errorf("lecture du PV : %w", err)
		}
		if err := s.acceptance.notify(ctx, q, report, about.ProjectName, NotifyAcceptanceDecided, in.Actor, map[string]any{
			"outcome": *decision, "signed_copy": true, "channel": m.channel,
		}); err != nil {
			return err
		}
		// L'issue est posee : sans reserves, le PV vient de se clore et ses
		// livrables d'etre valides (000069).
		decided, err := q.LockAcceptanceReport(ctx, id)
		if err != nil {
			return fmt.Errorf("relecture du PV : %w", err)
		}
		if err := s.acceptance.traceValidatedDeliverables(ctx, q, decided); err != nil {
			return err
		}
	}

	details := signedDetails(row.ID, m, f, decision)
	details["numero"], details["issued"], details["reservations"] = report.Numero, issued, len(reservations)
	if err := auditSigned(ctx, q, in.SignedCopyInput, "acceptance.signed_copy_added", "acceptance_report", id, details); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		if isUniqueViolation(err) {
			return ErrAcceptancePending
		}
		return fmt.Errorf("validation de la transaction : %w", err)
	}
	return nil
}

// --- Avenants ---------------------------------------------------------------

// SignAmendment depose l'exemplaire signe d'un avenant, qui vaut acceptation :
//   - un brouillon chiffre est emis en meme temps, sans e-mail ni compte du
//     portail exige ;
//   - un avenant en attente est accepte ;
//   - un avenant deja accepte recoit l'exemplaire en complement ;
//   - un avenant refuse ou retire le reste (409).
//
// Le report sur le projet reste le geste de l'admin, comme aujourd'hui.
func (s *SignedCopyService) SignAmendment(ctx context.Context, id uuid.UUID, in SignedCopyInput, access DocumentAccess) (AmendmentDetail, error) {
	if err := requireManage(access); err != nil {
		return AmendmentDetail{}, err
	}
	if !access.Commercial {
		return AmendmentDetail{}, domain.ErrForbidden.WithMessage("Un avenant porte un montant : il demande la permission budgets.read")
	}
	m, err := s.meta(in)
	if err != nil {
		return AmendmentDetail{}, err
	}
	if _, err := s.q.GetAmendment(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AmendmentDetail{}, domain.ErrNotFound
		}
		return AmendmentDetail{}, fmt.Errorf("lecture de l'avenant : %w", err)
	}

	stored, err := s.docs.store(in.File)
	if err != nil {
		return AmendmentDetail{}, err
	}
	if err := s.signAmendment(ctx, id, in, m, stored); err != nil {
		s.docs.discard(stored.key)
		return AmendmentDetail{}, err
	}
	return s.amendments.Get(ctx, id, access)
}

func (s *SignedCopyService) signAmendment(ctx context.Context, id uuid.UUID, in SignedCopyInput, m signedMeta, f storedFile) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	am, err := q.LockAmendment(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("verrou de l'avenant : %w", err)
	}

	issued := false
	accept := AmendmentAccepted
	decision := &accept
	switch {
	case am.IssuedAt == nil:
		if err := s.amendments.issueIn(ctx, q, id, in.Actor, false); err != nil {
			return err
		}
		issued = true
		if am, err = q.LockAmendment(ctx, id); err != nil {
			return fmt.Errorf("relecture de l'avenant : %w", err)
		}
	case am.WithdrawnAt != nil || (am.Outcome != nil && *am.Outcome != AmendmentAccepted):
		return ErrSignedCopyRefused
	case am.Outcome != nil:
		decision = nil
		if err := notBefore(m, *am.IssuedAt, "l'émission de l'avenant"); err != nil {
			return err
		}
	default:
		if err := notBefore(m, *am.IssuedAt, "l'émission de l'avenant"); err != nil {
			return err
		}
	}

	row, err := insertSignedCopy(ctx, q, depositTarget{
		projectID: am.ProjectID, amendmentID: &id, original: am.ContentSha256, decision: decision,
	}, m, f, in.Actor)
	if err != nil {
		return err
	}

	if decision != nil {
		about, err := q.GetAmendment(ctx, id)
		if err != nil {
			return fmt.Errorf("lecture de l'avenant : %w", err)
		}
		recipients, err := q.ListAmendmentNotificationRecipients(ctx, id)
		if err != nil {
			return fmt.Errorf("recherche des destinataires : %w", err)
		}
		projectID, ticketID := am.ProjectID, am.TicketID
		if err := deliver(ctx, q, s.bus, notice{
			Kind: NotifyAmendmentDecided, ActorID: in.Actor,
			Payload: map[string]any{
				"title": am.Title, "project": about.ProjectName, "numero": am.Numero, "decision": AmendmentAccepted,
				"amendment_id": am.ID, "signed_copy": true, "channel": m.channel,
			},
			ProjectID: &projectID, TicketID: &ticketID, Recipients: recipients,
		}); err != nil {
			return err
		}
	}

	details := signedDetails(row.ID, m, f, decision)
	details["numero"], details["issued"] = am.Numero, issued
	if err := auditSigned(ctx, q, in, "amendment.signed_copy_added", "amendment", id, details); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("validation de la transaction : %w", err)
	}
	return nil
}

// --- Remplacement et fichiers -------------------------------------------------

// ReplaceSignedCopyInput : un fichier depose par erreur, et sa correction.
type ReplaceSignedCopyInput struct {
	File   UploadedFile
	Note   string
	Reason string
	// Le fichier remplace est la piece d'un autre client : il est efface du
	// disque, sa ligne reste.
	OtherClient bool
	Actor       uuid.UUID
	IP          string
	UserAgent   string
}

// SignedCopyTarget dit a quelle piece appartient un exemplaire : l'ecran sait
// quoi relire apres un remplacement.
type SignedCopyTarget struct {
	ID                 uuid.UUID  `json:"id"`
	DocumentID         *uuid.UUID `json:"document_id"`
	AcceptanceReportID *uuid.UUID `json:"acceptance_report_id"`
	AmendmentID        *uuid.UUID `json:"amendment_id"`
}

// restrictedCopy : l'exemplaire d'un devis, d'un contrat, d'une cession ou
// d'un avenant porte des montants, comme son original (D1).
func restrictedCopy(row db.GetSignedCopyRow, access DocumentAccess) bool {
	if row.AmendmentID != nil {
		return !access.Commercial
	}
	return row.DocumentKind != nil && access.restricted(*row.DocumentKind)
}

// Replace remplace un exemplaire depose par erreur. L'ancien reste en base, au
// dossier de preuve et a l'ecran de l'agence, marque « remplace » avec le
// motif ; le client ne voit plus que le nouveau. Seuls le fichier et la note
// changent : la date de signature, le canal et l'issue restent ceux du premier
// depot.
//
// OtherClient : l'ancien fichier etait la piece d'un autre client. Il quitte
// le disque, avec son nom et sa note ; sa ligne reste, avec ses dates, son
// empreinte et le motif, marquee « fichier efface », et l'effacement entre au
// journal.
func (s *SignedCopyService) Replace(ctx context.Context, id uuid.UUID, in ReplaceSignedCopyInput, access DocumentAccess) (SignedCopyTarget, error) {
	if err := requireManage(access); err != nil {
		return SignedCopyTarget{}, err
	}
	reason := strings.TrimSpace(in.Reason)
	if n := len([]rune(reason)); n < minSignedCopyReason || n > maxSignedCopyReason {
		return SignedCopyTarget{}, domain.ErrValidation.WithDetails(map[string]any{
			"reason": fmt.Sprintf("Le motif compte entre %d et %d caractères", minSignedCopyReason, maxSignedCopyReason),
		})
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > maxSignedCopyNote {
		return SignedCopyTarget{}, domain.ErrValidation.WithDetails(map[string]any{
			"note": fmt.Sprintf("La note ne dépasse pas %d caractères", maxSignedCopyNote),
		})
	}

	old, err := s.q.GetSignedCopy(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SignedCopyTarget{}, domain.ErrNotFound
		}
		return SignedCopyTarget{}, fmt.Errorf("lecture de l'exemplaire : %w", err)
	}
	if restrictedCopy(old, access) {
		return SignedCopyTarget{}, domain.ErrForbidden
	}
	if old.Replaced {
		return SignedCopyTarget{}, ErrSignedCopyReplaced
	}

	stored, err := s.docs.store(in.File)
	if err != nil {
		return SignedCopyTarget{}, err
	}
	erased, err := s.replace(ctx, old, in, note, reason, stored)
	if err != nil {
		s.docs.discard(stored.key)
		return SignedCopyTarget{}, err
	}
	// Apres la validation : efface avant, le fichier manquerait a une ligne
	// restee intacte si elle echouait. Un echec ici le laisse sur le disque,
	// jamais servi (la ligne le dit efface) ; l'effacement du client le
	// retire encore.
	if erased != "" {
		if err := s.docs.files.Remove(erased); err != nil {
			s.log.Error("fichier d'un autre client non efface du disque",
				"signed_copy_id", old.ID, "key", erased, "error", err)
		}
	}
	return SignedCopyTarget{
		ID: id, DocumentID: old.DocumentID, AcceptanceReportID: old.AcceptanceReportID, AmendmentID: old.AmendmentID,
	}, nil
}

// replace ecrit le remplacement et rend la cle du fichier a effacer du
// disque une fois la transaction validee (vide : aucun).
func (s *SignedCopyService) replace(ctx context.Context, old db.GetSignedCopyRow, in ReplaceSignedCopyInput, note, reason string, f storedFile) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	who, err := q.GetAcknowledgingUser(ctx, in.Actor)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", domain.ErrUnauthorized
		}
		return "", fmt.Errorf("lecture du compte : %w", err)
	}
	replaces := old.ID
	row, err := q.InsertSignedCopy(ctx, db.InsertSignedCopyParams{
		ProjectID: old.ProjectID, DocumentVersionID: old.DocumentVersionID, AcceptanceReportID: old.AcceptanceReportID,
		AmendmentID: old.AmendmentID, OriginalSha256: old.OriginalSha256, Input: []byte("{}"),
		SignedOn: old.SignedOn, Channel: old.Channel, Note: note,
		Filename: f.filename, SizeBytes: f.size, StorageKey: f.key, Sha256: f.sha256,
		UploadedBy: &in.Actor, UploaderEmail: who.Email, UploaderName: who.Name,
		ReplacesID: &replaces, ReplaceReason: reason,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return "", ErrSignedCopyReplaced
		}
		return "", fmt.Errorf("remplacement de l'exemplaire : %w", err)
	}

	actor := SignedCopyInput{Actor: in.Actor, IP: in.IP, UserAgent: in.UserAgent}
	if err := auditSigned(ctx, q, actor, "signed_copy.replaced", "signed_copy", old.ID, map[string]any{
		"signed_copy_id": row.ID, "replaces_id": old.ID, "reason": reason, "other_client": in.OtherClient,
		"sha256": hex.EncodeToString(f.sha256), "replaced_sha256": hex.EncodeToString(old.Sha256),
		"document_version_id": old.DocumentVersionID, "acceptance_report_id": old.AcceptanceReportID,
		"amendment_id": old.AmendmentID,
	}); err != nil {
		return "", err
	}

	// La piece d'un autre client : la ligne perd son nom et sa note, le
	// journal garde l'empreinte de ce qui part. Le motif, qui peut nommer
	// l'autre client, n'est que dans signed_copy.replaced.
	erased := ""
	if in.OtherClient {
		key, err := q.EraseSignedCopyFile(ctx, old.ID)
		if err != nil {
			return "", fmt.Errorf("effacement du fichier remplace : %w", err)
		}
		if err := auditSigned(ctx, q, actor, "signed_copy.file_erased", "signed_copy", old.ID, map[string]any{
			"signed_copy_id": old.ID, "replaced_by": row.ID, "cause": "other_client",
			"sha256": hex.EncodeToString(old.Sha256), "size_bytes": old.SizeBytes,
			"document_version_id": old.DocumentVersionID, "acceptance_report_id": old.AcceptanceReportID,
			"amendment_id": old.AmendmentID,
		}); err != nil {
			return "", err
		}
		erased = key
	}

	if err := tx.Commit(ctx); err != nil {
		if isUniqueViolation(err) {
			return "", ErrSignedCopyReplaced
		}
		return "", fmt.Errorf("validation de la transaction : %w", err)
	}
	return erased, nil
}

// Open rend le fichier d'un exemplaire pour l'agence, remplace compris pour
// documents.manage. A l'appelant de fermer le flux.
func (s *SignedCopyService) Open(ctx context.Context, id uuid.UUID, access DocumentAccess) (DocumentFile, io.ReadCloser, error) {
	row, err := s.q.GetSignedCopy(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DocumentFile{}, nil, domain.ErrNotFound
		}
		return DocumentFile{}, nil, fmt.Errorf("lecture de l'exemplaire : %w", err)
	}
	if restrictedCopy(row, access) {
		return DocumentFile{}, nil, domain.ErrForbidden
	}
	// Remplace, il a pu etre la piece d'un autre client ou porter des
	// montants : seul documents.manage l'ouvre encore.
	if row.Replaced && !access.Evidence {
		return DocumentFile{}, nil, domain.ErrForbidden
	}
	if row.FileErasedAt != nil {
		return DocumentFile{}, nil, ErrSignedCopyErased
	}
	content, err := s.docs.files.Open(row.StorageKey)
	if err != nil {
		return DocumentFile{}, nil, fmt.Errorf("ouverture du fichier : %w", err)
	}
	return DocumentFile{Filename: row.Filename, SizeBytes: row.SizeBytes}, content, nil
}

// PortalOpen rend le fichier de l'exemplaire en vigueur d'une piece de
// l'appelant. A l'appelant de fermer le flux.
func (s *SignedCopyService) PortalOpen(ctx context.Context, userID, id uuid.UUID) (DocumentFile, io.ReadCloser, error) {
	row, err := s.q.PortalGetSignedCopy(ctx, db.PortalGetSignedCopyParams{UserID: userID, ID: id})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DocumentFile{}, nil, domain.ErrNotFound
		}
		return DocumentFile{}, nil, fmt.Errorf("lecture de l'exemplaire : %w", err)
	}
	content, err := s.docs.files.Open(row.StorageKey)
	if err != nil {
		return DocumentFile{}, nil, fmt.Errorf("ouverture du fichier : %w", err)
	}
	return DocumentFile{Filename: row.Filename, SizeBytes: row.SizeBytes}, content, nil
}

// --- Lecture, pour les ecrans des pieces ------------------------------------

// listSignedCopies lit la chaine des exemplaires d'une piece (un seul champ
// de params est rempli), dans l'ordre du depot.
func listSignedCopies(ctx context.Context, q *db.Queries, params db.ListSignedCopiesParams) ([]db.ListSignedCopiesRow, error) {
	rows, err := q.ListSignedCopies(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("exemplaires signes : %w", err)
	}
	return rows, nil
}

func signedCopyOf(r db.ListSignedCopiesRow) SignedCopy {
	out := SignedCopy{
		ID: r.ID, Filename: r.Filename, SizeBytes: r.SizeBytes, Sha256: hex.EncodeToString(r.Sha256),
		SignedOn: r.SignedOn.Format(dateLayout), Channel: r.Channel, Note: r.Note, Decision: r.Decision,
		Reason:     decisionReason(r.Input),
		Complement: r.Decision == nil && r.ReplacesID == nil, UploadedAt: r.CreatedAt, UploaderName: r.UploaderName,
		ReplacesID: r.ReplacesID, ReplaceReason: r.ReplaceReason, ReplacedAt: r.ReplacedAt,
		FileErasedAt: r.FileErasedAt,
	}
	if r.ReplacedReason != nil {
		out.ReplacedReason = *r.ReplacedReason
	}
	return out
}

// signedCopiesFor rend les exemplaires d'une cible, les plus anciens d'abord.
// restricted : la piece porte des montants que l'appelant ne voit pas ; le
// nom du fichier, la note et les motifs, qui peuvent en citer, sont vides.
func signedCopiesFor(rows []db.ListSignedCopiesRow, restricted bool, match func(db.ListSignedCopiesRow) bool) []SignedCopy {
	out := []SignedCopy{}
	for _, r := range rows {
		if !match(r) {
			continue
		}
		c := signedCopyOf(r)
		if restricted {
			c.Filename, c.Note, c.Reason, c.ReplaceReason, c.ReplacedReason = "", "", "", "", ""
		}
		out = append(out, c)
	}
	return out
}

// portalSignedCopyFor rend l'exemplaire en vigueur d'une cible, ou nul.
func portalSignedCopyFor(rows []db.ListSignedCopiesRow, match func(db.ListSignedCopiesRow) bool) *PortalSignedCopy {
	for _, r := range rows {
		if !match(r) || r.ReplacedAt != nil {
			continue
		}
		return &PortalSignedCopy{
			ID: r.ID, Filename: r.Filename, SizeBytes: r.SizeBytes, Sha256: hex.EncodeToString(r.Sha256),
			SignedOn: r.SignedOn.Format(dateLayout), Channel: r.Channel,
		}
	}
	return nil
}
