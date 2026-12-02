package usecase

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/plugiit/piilot-app/api/internal/domain"
	mailer "github.com/plugiit/piilot-app/api/internal/mail"
	"github.com/plugiit/piilot-app/api/internal/repository/db"
	"github.com/plugiit/piilot-app/api/internal/storage"
	"github.com/plugiit/piilot-app/api/internal/zone"
)

// Documents de projet : les PDF rediges ailleurs (devis, cahier des charges,
// DPA...), leurs versions figees par leur empreinte, et les accuses du client.
// Conception : docs/documents-de-projet.md.

// Ce que l'agence attend du client sur une version publiee.
const (
	DocumentExpectsRead   = "lecture"
	DocumentExpectsAccept = "acceptation"
)

// Gestes du client sur une version.
const (
	AckRead   = "lu"
	AckAccept = "accepte"
)

// Etats d'un document, tels que les ecrans les affichent. Aucune colonne ne
// les porte : ils se deduisent de la version courante.
const (
	DocumentStatusDraft    = "brouillon"
	DocumentStatusPending  = "en_attente"
	DocumentStatusRead     = "lu"
	DocumentStatusAccepted = "accepte"
)

// documentKinds : les types de documents, closes comme en base. La valeur dit
// ce que l'agence attend par defaut : une acceptation pour ce qui engage, une
// lecture pour le reste.
var documentKinds = map[string]string{
	"devis":              DocumentExpectsAccept,
	"cahier_des_charges": DocumentExpectsAccept,
	"contrat":            DocumentExpectsAccept,
	"dpa":                DocumentExpectsAccept,
	"cession_droits":     DocumentExpectsAccept,
	"compte_rendu":       DocumentExpectsRead,
	"maquette":           DocumentExpectsRead,
	"autre":              DocumentExpectsRead,
}

// commercialDocumentKinds : les documents qui portent des montants. Leur
// fichier est une donnee de budget (D1) : seul qui detient budgets.read le
// depose, le publie ou l'ouvre. L'equipe voit qu'ils existent et ou ils en
// sont.
var commercialDocumentKinds = map[string]bool{"devis": true, "contrat": true, "cession_droits": true}

// maxDocumentTitle borne un titre : il entre dans un objet d'e-mail.
const maxDocumentTitle = 200

// documentPageSize : vingt-cinq documents par page, comme les autres listes.
const documentPageSize = 25

// ErrDocumentDraftPending : un brouillon attend deja sur ce document.
var ErrDocumentDraftPending = &domain.Error{
	Status: http.StatusConflict, Code: "DRAFT_PENDING",
	Message: "Un brouillon attend déjà sur ce document : publiez-le ou supprimez-le",
}

// ErrDocumentPublished : le geste n'a de sens que sur un brouillon.
var ErrDocumentPublished = &domain.Error{
	Status: http.StatusConflict, Code: "DOCUMENT_PUBLISHED",
	Message: "Ce document a déjà été publié : il ne se modifie plus, une nouvelle version le remplace",
}

// ErrDocumentVersionChanged : le client a vu une version qui n'est plus la
// courante, ou un fichier dont l'empreinte differe. Rien n'est enregistre :
// il accepterait autre chose que ce qu'il a lu.
var ErrDocumentVersionChanged = &domain.Error{
	Status: http.StatusConflict, Code: "VERSION_CHANGED",
	Message: "Le document a changé depuis que vous l'avez ouvert : rechargez la page avant de répondre",
}

// DocumentAccess dit ce que l'appelant peut voir, d'apres ses permissions.
type DocumentAccess struct {
	// Commercial : budgets.read, pour les devis, contrats et cessions (D1).
	Commercial bool
	// Evidence : documents.manage, pour l'adresse IP et l'agent des accuses.
	Evidence bool
}

func (a DocumentAccess) restricted(kind string) bool {
	return commercialDocumentKinds[kind] && !a.Commercial
}

// DocumentVersionSummary est la version courante d'un document, telle que la
// liste l'affiche.
type DocumentVersionSummary struct {
	ID          uuid.UUID  `json:"id"`
	Numero      int32      `json:"numero"`
	Filename    string     `json:"filename"`
	SizeBytes   int64      `json:"size_bytes"`
	Sha256      string     `json:"sha256"`
	PublishedAt time.Time  `json:"published_at"`
	FirstReadAt *time.Time `json:"first_read_at"`
	AcceptedAt  *time.Time `json:"accepted_at"`
	// Nom fige de la premiere personne qui a accepte ; vide sinon.
	AcceptedBy string `json:"accepted_by"`
	// Date de signature de l'exemplaire signe hors plateforme, s'il y en a un.
	SignedOn *string `json:"signed_on"`
}

// ProjectDocumentItem est une ligne de l'onglet Documents d'un projet.
type ProjectDocumentItem struct {
	ID      uuid.UUID `json:"id"`
	Kind    string    `json:"kind"`
	Title   string    `json:"title"`
	Expects string    `json:"expects"`
	Status  string    `json:"status"`
	// Le fichier porte des montants que l'appelant n'a pas a voir.
	Restricted bool                    `json:"restricted"`
	HasDraft   bool                    `json:"has_draft"`
	Current    *DocumentVersionSummary `json:"current"`
	CreatedAt  time.Time               `json:"created_at"`
}

// ProjectDocumentsPage est l'onglet Documents d'un projet.
type ProjectDocumentsPage struct {
	Items    []ProjectDocumentItem `json:"items"`
	Total    int64                 `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
	// Ce qui attend le client sur ce projet, tenu par la base.
	ClientActionsPending int `json:"client_actions_pending"`
	// Un projet interne n'a pas de client a prevenir.
	IsInternal bool `json:"is_internal"`
	// Les vingt derniers PV de recette, brouillons compris.
	AcceptanceReports []AcceptanceReportSummary `json:"acceptance_reports"`
	// Les vingt derniers avenants, brouillons compris ; montant retire sans
	// budgets.read.
	Amendments []AmendmentSummary `json:"amendments"`
	// Ce qui manque au projet pour la production et pour la livraison, et
	// les derogations passees.
	Stage ProjectStage `json:"stage"`
}

// DocumentAcknowledgement est un accuse, tel que l'agence le lit.
type DocumentAcknowledgement struct {
	ID         uuid.UUID `json:"id"`
	Decision   string    `json:"decision"`
	At         time.Time `json:"at"`
	ActorName  string    `json:"actor_name"`
	ActorEmail string    `json:"actor_email"`
	ClientName string    `json:"client_name"`
	Statement  string    `json:"statement"`
	Sha256     string    `json:"sha256"`
	// Vides sans documents.manage.
	IP        string `json:"ip"`
	UserAgent string `json:"user_agent"`
}

// DocumentVersionEntry est une version dans le panneau d'un document.
type DocumentVersionEntry struct {
	ID uuid.UUID `json:"id"`
	// Nul pour le brouillon : le numero s'attribue a la publication.
	Numero      *int32     `json:"numero"`
	Filename    string     `json:"filename"`
	SizeBytes   int64      `json:"size_bytes"`
	Sha256      string     `json:"sha256"`
	CreatedAt   time.Time  `json:"created_at"`
	Uploader    *Person    `json:"uploader"`
	PublishedAt *time.Time `json:"published_at"`
	Publisher   *Person    `json:"publisher"`
	FirstReadAt *time.Time `json:"first_read_at"`
	AcceptedAt  *time.Time `json:"accepted_at"`
	Current     bool       `json:"current"`

	Acknowledgements []DocumentAcknowledgement `json:"acknowledgements"`
	// Exemplaires signes hors plateforme, remplaces compris, du plus ancien
	// au plus recent.
	SignedCopies []SignedCopy `json:"signed_copies"`
}

// ProjectDocumentDetail est le panneau d'un document.
type ProjectDocumentDetail struct {
	ID         uuid.UUID              `json:"id"`
	Kind       string                 `json:"kind"`
	Title      string                 `json:"title"`
	Expects    string                 `json:"expects"`
	Status     string                 `json:"status"`
	Restricted bool                   `json:"restricted"`
	Project    DeliverableRef         `json:"project"`
	Client     DeliverableRef         `json:"client"`
	Versions   []DocumentVersionEntry `json:"versions"`
	CreatedAt  time.Time              `json:"created_at"`
}

// DocumentFile decrit un fichier a servir.
type DocumentFile struct {
	Filename  string
	SizeBytes int64
}

// DocumentService sert les documents de projet, cote agence et cote portail.
type DocumentService struct {
	pool    *pgxpool.Pool
	q       *db.Queries
	files   storage.Store
	maxFile int64
	bus     Bus

	// Adresse du portail et envoi des e-mails : le client est prevenu d'une
	// publication, et recoit un recu de son acceptation.
	clientURL   string
	mailEnabled bool

	// Duree de conservation des preuves, au-dela de laquelle la purge retire
	// l'identite des accuses. Nulle : aucune purge.
	retention time.Duration
	now       func() time.Time
}

// NewDocumentService construit le service.
func NewDocumentService(pool *pgxpool.Pool, files storage.Store, maxFile int64, bus Bus, retention time.Duration) *DocumentService {
	return &DocumentService{
		pool: pool, q: db.New(pool), files: files, maxFile: maxFile, bus: bus,
		retention: retention, now: time.Now,
	}
}

// SetMail active les e-mails au client. clientURL : l'adresse du portail.
func (s *DocumentService) SetMail(clientURL string, enabled bool) {
	s.clientURL = strings.TrimRight(clientURL, "/")
	s.mailEnabled = enabled
}

// documentStatus deduit l'etat d'un document de sa version courante.
func documentStatus(expects string, published bool, firstReadAt, acceptedAt *time.Time) string {
	switch {
	case !published:
		return DocumentStatusDraft
	case acceptedAt != nil:
		return DocumentStatusAccepted
	case expects == DocumentExpectsAccept:
		return DocumentStatusPending
	case firstReadAt != nil:
		return DocumentStatusRead
	default:
		return DocumentStatusPending
	}
}

// ProjectDocuments rend une page de l'onglet Documents d'un projet.
func (s *DocumentService) ProjectDocuments(ctx context.Context, projectID uuid.UUID, access DocumentAccess, page int) (ProjectDocumentsPage, error) {
	if page < 1 {
		page = 1
	}

	project, err := s.q.GetProjectForDocuments(ctx, projectID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDocumentsPage{}, domain.ErrNotFound
		}
		return ProjectDocumentsPage{}, fmt.Errorf("lecture du projet : %w", err)
	}

	rows, err := s.q.ListProjectDocuments(ctx, db.ListProjectDocumentsParams{
		ProjectID: projectID, PageSize: documentPageSize, PageOffset: int32((page - 1) * documentPageSize),
	})
	if err != nil {
		return ProjectDocumentsPage{}, fmt.Errorf("liste des documents : %w", err)
	}

	total, err := s.q.CountProjectDocuments(ctx, projectID)
	if err != nil {
		return ProjectDocumentsPage{}, fmt.Errorf("compte des documents : %w", err)
	}

	items := make([]ProjectDocumentItem, 0, len(rows))
	for _, row := range rows {
		item := ProjectDocumentItem{
			ID: row.ID, Kind: row.Kind, Title: row.Title, Expects: row.Expects,
			Status:     documentStatus(row.Expects, row.VersionPublishedAt != nil, row.VersionFirstReadAt, row.VersionAcceptedAt),
			Restricted: access.restricted(row.Kind),
			HasDraft:   row.HasDraft,
			CreatedAt:  row.CreatedAt,
		}
		if row.VersionID != nil && row.VersionNumero != nil && row.VersionPublishedAt != nil {
			current := DocumentVersionSummary{
				ID: *row.VersionID, Numero: *row.VersionNumero, Sha256: hex.EncodeToString(row.VersionSha256),
				PublishedAt: *row.VersionPublishedAt, FirstReadAt: row.VersionFirstReadAt, AcceptedAt: row.VersionAcceptedAt,
				AcceptedBy: row.AcceptedBy,
			}
			if row.SignedOn != "" {
				signedOn := row.SignedOn
				current.SignedOn = &signedOn
			}
			if row.VersionFilename != nil {
				current.Filename = *row.VersionFilename
			}
			if row.VersionSizeBytes != nil {
				current.SizeBytes = *row.VersionSizeBytes
			}
			item.Current = &current
		}
		items = append(items, item)
	}

	reports, err := projectAcceptanceReports(ctx, s.q, projectID)
	if err != nil {
		return ProjectDocumentsPage{}, err
	}

	stage, err := projectStage(ctx, s.q, projectID)
	if err != nil {
		return ProjectDocumentsPage{}, err
	}
	amendments, err := projectAmendments(ctx, s.q, projectID, access)
	if err != nil {
		return ProjectDocumentsPage{}, err
	}

	return ProjectDocumentsPage{
		Items: items, Total: total, Page: page, PageSize: documentPageSize,
		ClientActionsPending: int(project.ClientActionsPending), IsInternal: project.IsInternal,
		AcceptanceReports: reports, Stage: stage, Amendments: amendments,
	}, nil
}

// UploadedFile est un fichier recu par le depot.
type UploadedFile struct {
	Filename string
	Content  io.Reader
}

// CreateDocumentInput decrit un document a deposer, avec son premier
// brouillon : un document sans fichier n'a rien a montrer.
type CreateDocumentInput struct {
	ProjectID uuid.UUID
	Kind      string
	Title     string
	// Vide : l'attente par defaut du type.
	Expects string
	File    UploadedFile
	Actor   uuid.UUID
}

// Create depose un document et son premier brouillon.
func (s *DocumentService) Create(ctx context.Context, in CreateDocumentInput, access DocumentAccess) (ProjectDocumentDetail, error) {
	defaultExpects, ok := documentKinds[in.Kind]
	if !ok {
		return ProjectDocumentDetail{}, domain.ErrValidation.WithDetails(map[string]any{"kind": "Type de document inconnu"})
	}
	if access.restricted(in.Kind) {
		return ProjectDocumentDetail{}, domain.ErrForbidden.WithMessage("Ce type de document porte des montants : il demande la permission budgets.read")
	}

	title, err := cleanDocumentTitle(in.Title)
	if err != nil {
		return ProjectDocumentDetail{}, err
	}

	expects := in.Expects
	if expects == "" {
		expects = defaultExpects
	}
	if expects != DocumentExpectsRead && expects != DocumentExpectsAccept {
		return ProjectDocumentDetail{}, domain.ErrValidation.WithDetails(map[string]any{"expects": "Valeur attendue : lecture ou acceptation"})
	}

	// Le projet est verifie avant d'ecrire sur le disque : la cle etrangere
	// dirait la meme chose, mais apres avoir pose le fichier.
	if _, err := s.q.GetProjectForDocuments(ctx, in.ProjectID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDocumentDetail{}, domain.ErrNotFound
		}
		return ProjectDocumentDetail{}, fmt.Errorf("lecture du projet : %w", err)
	}

	stored, err := s.store(in.File)
	if err != nil {
		return ProjectDocumentDetail{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		s.discard(stored.key)
		return ProjectDocumentDetail{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	id, err := q.CreateProjectDocument(ctx, db.CreateProjectDocumentParams{
		ProjectID: in.ProjectID, Kind: in.Kind, Title: title, Expects: expects, CreatedBy: &in.Actor,
	})
	if err != nil {
		s.discard(stored.key)
		return ProjectDocumentDetail{}, fmt.Errorf("creation du document : %w", err)
	}

	if _, err := q.CreateDocumentVersion(ctx, stored.params(id, in.Actor)); err != nil {
		s.discard(stored.key)
		return ProjectDocumentDetail{}, fmt.Errorf("enregistrement de la version : %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		s.discard(stored.key)
		return ProjectDocumentDetail{}, fmt.Errorf("validation de la transaction : %w", err)
	}

	return s.Get(ctx, id, access)
}

// AddVersion depose un nouveau brouillon sur un document : la version qui
// remplacera la courante une fois publiee.
func (s *DocumentService) AddVersion(ctx context.Context, documentID uuid.UUID, file UploadedFile, actor uuid.UUID, access DocumentAccess) (ProjectDocumentDetail, error) {
	doc, err := s.q.GetProjectDocument(ctx, documentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDocumentDetail{}, domain.ErrNotFound
		}
		return ProjectDocumentDetail{}, fmt.Errorf("lecture du document : %w", err)
	}
	if access.restricted(doc.Kind) {
		return ProjectDocumentDetail{}, domain.ErrForbidden
	}

	stored, err := s.store(file)
	if err != nil {
		return ProjectDocumentDetail{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		s.discard(stored.key)
		return ProjectDocumentDetail{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	if _, err := q.LockProjectDocument(ctx, documentID); err != nil {
		s.discard(stored.key)
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDocumentDetail{}, domain.ErrNotFound
		}
		return ProjectDocumentDetail{}, fmt.Errorf("verrou du document : %w", err)
	}

	if _, err := q.CreateDocumentVersion(ctx, stored.params(documentID, actor)); err != nil {
		s.discard(stored.key)
		if isUniqueViolation(err) {
			return ProjectDocumentDetail{}, ErrDocumentDraftPending
		}
		return ProjectDocumentDetail{}, fmt.Errorf("enregistrement de la version : %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		s.discard(stored.key)
		return ProjectDocumentDetail{}, fmt.Errorf("validation de la transaction : %w", err)
	}

	return s.Get(ctx, documentID, access)
}

// Publish publie un brouillon : il recoit son numero, devient la version
// courante, et les comptes du portail sont prevenus. A partir d'ici, il ne
// change plus.
func (s *DocumentService) Publish(ctx context.Context, versionID, actor uuid.UUID, access DocumentAccess) (ProjectDocumentDetail, error) {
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
	if version.PublishedAt != nil {
		return ProjectDocumentDetail{}, domain.ErrConflict.WithMessage("Cette version est déjà publiée")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ProjectDocumentDetail{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	if _, err := q.LockProjectDocument(ctx, version.DocumentID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDocumentDetail{}, domain.ErrNotFound
		}
		return ProjectDocumentDetail{}, fmt.Errorf("verrou du document : %w", err)
	}

	numero, err := q.NextDocumentVersionNumero(ctx, version.DocumentID)
	if err != nil {
		return ProjectDocumentDetail{}, fmt.Errorf("numero de version : %w", err)
	}

	n, err := q.PublishDocumentVersion(ctx, db.PublishDocumentVersionParams{ID: versionID, Numero: &numero, PublishedBy: &actor})
	if err != nil {
		return ProjectDocumentDetail{}, fmt.Errorf("publication : %w", err)
	}
	// Publiee entre la lecture et le verrou, par un autre geste.
	if n == 0 {
		return ProjectDocumentDetail{}, domain.ErrConflict.WithMessage("Cette version est déjà publiée")
	}

	if err := q.SetProjectDocumentCurrentVersion(ctx, db.SetProjectDocumentCurrentVersionParams{
		ID: version.DocumentID, VersionID: &versionID,
	}); err != nil {
		return ProjectDocumentDetail{}, fmt.Errorf("version courante : %w", err)
	}

	if err := s.announce(ctx, q, version.ProjectID, version.DocumentID, version.Title, int(numero), version.Expects == DocumentExpectsAccept); err != nil {
		return ProjectDocumentDetail{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ProjectDocumentDetail{}, fmt.Errorf("validation de la transaction : %w", err)
	}

	return s.Get(ctx, version.DocumentID, access)
}

// announce met en file un e-mail pour chaque compte du portail du projet. Dans
// la transaction de la publication : publiee sans e-mail, ou e-mail sans
// publication, n'arrive jamais.
func (s *DocumentService) announce(ctx context.Context, q *db.Queries, projectID, documentID uuid.UUID, title string, numero int, accept bool) error {
	if !s.mailEnabled {
		return nil
	}

	project, err := q.GetProjectForDocuments(ctx, projectID)
	if err != nil {
		return fmt.Errorf("lecture du projet : %w", err)
	}
	recipients, err := q.ListPortalRecipientsOfProject(ctx, projectID)
	if err != nil {
		return fmt.Errorf("lecture des comptes du portail : %w", err)
	}

	url := fmt.Sprintf("%s/client/documents/%s", s.clientURL, documentID)
	for _, r := range recipients {
		msg, err := mailer.DocumentPublished(r.Email, r.Firstname, project.Name, title, numero, accept, url)
		if err != nil {
			return err
		}
		if err := enqueue(ctx, q, msg); err != nil {
			return err
		}
	}

	return nil
}

// UpdateDocumentInput : ce qui change, un champ absent garde sa valeur.
type UpdateDocumentInput struct {
	Title   *string
	Expects *string
}

// Update renomme un document, ou change ce qu'il attend tant que rien n'est
// publie.
func (s *DocumentService) Update(ctx context.Context, documentID uuid.UUID, in UpdateDocumentInput, access DocumentAccess) (ProjectDocumentDetail, error) {
	doc, err := s.q.GetProjectDocument(ctx, documentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDocumentDetail{}, domain.ErrNotFound
		}
		return ProjectDocumentDetail{}, fmt.Errorf("lecture du document : %w", err)
	}
	if access.restricted(doc.Kind) {
		return ProjectDocumentDetail{}, domain.ErrForbidden
	}

	params := db.UpdateProjectDocumentParams{ID: documentID}
	if in.Title != nil {
		title, err := cleanDocumentTitle(*in.Title)
		if err != nil {
			return ProjectDocumentDetail{}, err
		}
		params.Title = &title
	}
	if in.Expects != nil && *in.Expects != doc.Expects {
		if *in.Expects != DocumentExpectsRead && *in.Expects != DocumentExpectsAccept {
			return ProjectDocumentDetail{}, domain.ErrValidation.WithDetails(map[string]any{"expects": "Valeur attendue : lecture ou acceptation"})
		}
		// Le client a pu voir la version courante avec l'attente d'avant.
		if doc.CurrentVersionID != nil {
			return ProjectDocumentDetail{}, ErrDocumentPublished
		}
		params.Expects = in.Expects
	}

	if _, err := s.q.UpdateProjectDocument(ctx, params); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDocumentDetail{}, domain.ErrNotFound
		}
		return ProjectDocumentDetail{}, fmt.Errorf("mise a jour du document : %w", err)
	}

	return s.Get(ctx, documentID, access)
}

// Delete supprime un document qui n'a jamais ete publie, et son brouillon.
func (s *DocumentService) Delete(ctx context.Context, documentID uuid.UUID, access DocumentAccess) error {
	doc, err := s.q.GetProjectDocument(ctx, documentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("lecture du document : %w", err)
	}
	if access.restricted(doc.Kind) {
		return domain.ErrForbidden
	}
	if doc.CurrentVersionID != nil {
		return ErrDocumentPublished
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	n, err := q.SoftDeleteProjectDocument(ctx, documentID)
	if err != nil {
		return fmt.Errorf("suppression du document : %w", err)
	}
	// Publie entre la lecture et la suppression.
	if n == 0 {
		return ErrDocumentPublished
	}

	keys, err := q.DeleteDocumentDrafts(ctx, documentID)
	if err != nil {
		return fmt.Errorf("suppression des brouillons : %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("validation de la transaction : %w", err)
	}

	// Apres le COMMIT : un fichier orphelin vaut mieux qu'une ligne qui
	// designe un fichier disparu.
	for _, key := range keys {
		s.discard(key)
	}

	return nil
}

// DeleteVersion jette un brouillon. Une version publiee ne se supprime pas.
func (s *DocumentService) DeleteVersion(ctx context.Context, versionID uuid.UUID, access DocumentAccess) (ProjectDocumentDetail, error) {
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
	if version.PublishedAt != nil {
		return ProjectDocumentDetail{}, ErrDocumentPublished
	}

	key, err := s.q.DeleteDraftVersion(ctx, versionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDocumentDetail{}, ErrDocumentPublished
		}
		return ProjectDocumentDetail{}, fmt.Errorf("suppression du brouillon : %w", err)
	}
	s.discard(key)

	return s.Get(ctx, version.DocumentID, access)
}

// Get rend le panneau d'un document : ses versions, brouillon compris, et les
// accuses de chacune.
func (s *DocumentService) Get(ctx context.Context, documentID uuid.UUID, access DocumentAccess) (ProjectDocumentDetail, error) {
	doc, err := s.q.GetProjectDocument(ctx, documentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDocumentDetail{}, domain.ErrNotFound
		}
		return ProjectDocumentDetail{}, fmt.Errorf("lecture du document : %w", err)
	}

	versions, err := s.q.ListDocumentVersions(ctx, documentID)
	if err != nil {
		return ProjectDocumentDetail{}, fmt.Errorf("lecture des versions : %w", err)
	}
	acks, err := s.q.ListDocumentAcknowledgements(ctx, documentID)
	if err != nil {
		return ProjectDocumentDetail{}, fmt.Errorf("lecture des accuses : %w", err)
	}
	copies, err := listSignedCopies(ctx, s.q, db.ListSignedCopiesParams{DocumentID: &documentID})
	if err != nil {
		return ProjectDocumentDetail{}, err
	}

	byVersion := map[uuid.UUID][]DocumentAcknowledgement{}
	for _, a := range acks {
		if a.DocumentVersionID == nil {
			continue
		}
		entry := DocumentAcknowledgement{
			ID: a.ID, Decision: a.Decision, At: a.At, ActorName: a.ActorName, ActorEmail: a.ActorEmail,
			ClientName: a.ClientName, Statement: a.Statement, Sha256: hex.EncodeToString(a.ContentSha256),
		}
		if access.Evidence {
			entry.IP, entry.UserAgent = a.Ip, a.UserAgent
		}
		byVersion[*a.DocumentVersionID] = append(byVersion[*a.DocumentVersionID], entry)
	}

	out := ProjectDocumentDetail{
		ID: doc.ID, Kind: doc.Kind, Title: doc.Title, Expects: doc.Expects,
		Restricted: access.restricted(doc.Kind),
		Project:    DeliverableRef{ID: doc.ProjectID, Name: doc.ProjectName},
		Client:     DeliverableRef{ID: doc.ClientID, Name: doc.ClientName},
		Versions:   make([]DocumentVersionEntry, 0, len(versions)),
		CreatedAt:  doc.CreatedAt,
		Status:     DocumentStatusDraft,
	}

	for _, v := range versions {
		current := doc.CurrentVersionID != nil && *doc.CurrentVersionID == v.ID
		if current {
			out.Status = documentStatus(doc.Expects, true, v.FirstReadAt, v.AcceptedAt)
		}
		entry := DocumentVersionEntry{
			ID: v.ID, Numero: v.Numero, Filename: v.Filename, SizeBytes: v.SizeBytes,
			Sha256: hex.EncodeToString(v.Sha256), CreatedAt: v.CreatedAt,
			Uploader:    personOfDeliverable(v.UploaderID, v.UploaderFirstname, v.UploaderLastname, v.UploaderAvatarUrl),
			PublishedAt: v.PublishedAt,
			Publisher:   personOfDeliverable(v.PublisherID, v.PublisherFirstname, v.PublisherLastname, v.PublisherAvatarUrl),
			FirstReadAt: v.FirstReadAt, AcceptedAt: v.AcceptedAt, Current: current,
			Acknowledgements: byVersion[v.ID],
		}
		if entry.Acknowledgements == nil {
			entry.Acknowledgements = []DocumentAcknowledgement{}
		}
		versionID := v.ID
		entry.SignedCopies = signedCopiesFor(copies, access.restricted(doc.Kind), func(r db.ListSignedCopiesRow) bool {
			return r.DocumentVersionID != nil && *r.DocumentVersionID == versionID
		})
		out.Versions = append(out.Versions, entry)
	}

	return out, nil
}

// OpenVersion rend le fichier d'une version, brouillon compris, pour
// l'agence. A l'appelant de fermer le flux.
func (s *DocumentService) OpenVersion(ctx context.Context, versionID uuid.UUID, access DocumentAccess) (DocumentFile, io.ReadCloser, error) {
	version, err := s.q.GetDocumentVersion(ctx, versionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DocumentFile{}, nil, domain.ErrNotFound
		}
		return DocumentFile{}, nil, fmt.Errorf("lecture de la version : %w", err)
	}
	if access.restricted(version.Kind) {
		return DocumentFile{}, nil, domain.ErrForbidden
	}

	content, err := s.files.Open(version.StorageKey)
	if err != nil {
		return DocumentFile{}, nil, fmt.Errorf("ouverture du fichier : %w", err)
	}

	return DocumentFile{Filename: version.Filename, SizeBytes: version.SizeBytes}, content, nil
}

// --- Portail ------------------------------------------------------------------

// PortalDocumentVersion est une version publiee, telle que le client la voit.
type PortalDocumentVersion struct {
	ID          uuid.UUID  `json:"id"`
	Numero      int32      `json:"numero"`
	Filename    string     `json:"filename"`
	SizeBytes   int64      `json:"size_bytes"`
	Sha256      string     `json:"sha256"`
	PublishedAt time.Time  `json:"published_at"`
	FirstReadAt *time.Time `json:"first_read_at"`
	AcceptedAt  *time.Time `json:"accepted_at"`
	// Qui, chez le client, a accuse cette version.
	Acknowledgements []PortalAcknowledgement `json:"acknowledgements"`
	// L'exemplaire signe hors plateforme en vigueur, s'il y en a un.
	SignedCopy *PortalSignedCopy `json:"signed_copy"`
}

// PortalAcknowledgement est un accuse, tel que le client le lit.
type PortalAcknowledgement struct {
	Decision  string    `json:"decision"`
	At        time.Time `json:"at"`
	ActorName string    `json:"actor_name"`
	// L'appelant lui-meme.
	Mine bool `json:"mine"`
}

// PortalDocumentStatements sont les phrases que le client valide. Construites
// par le serveur : celle qu'il lit est exactement celle qui s'ecrit dans son
// accuse. Accept est vide pour un document a lire seulement.
type PortalDocumentStatements struct {
	Read   string `json:"lu"`
	Accept string `json:"accepte"`
}

// PortalDocumentDetail est la page d'un document sur le portail.
type PortalDocumentDetail struct {
	ID         uuid.UUID                `json:"id"`
	Kind       string                   `json:"kind"`
	Title      string                   `json:"title"`
	Expects    string                   `json:"expects"`
	Status     string                   `json:"status"`
	Project    DeliverableRef           `json:"project"`
	ClientName string                   `json:"client_name"`
	Current    PortalDocumentVersion    `json:"current"`
	Previous   []PortalDocumentVersion  `json:"previous"`
	Statements PortalDocumentStatements `json:"statements"`
	// Ce que l'appelant a deja dit de la version courante.
	ReadByMe     bool `json:"read_by_me"`
	AcceptedByMe bool `json:"accepted_by_me"`
}

// PortalDocument rend la page d'un document publie d'un projet de l'appelant.
func (s *DocumentService) PortalDocument(ctx context.Context, userID, documentID uuid.UUID) (PortalDocumentDetail, error) {
	doc, err := s.q.PortalGetDocument(ctx, db.PortalGetDocumentParams{UserID: userID, DocumentID: documentID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalDocumentDetail{}, domain.ErrNotFound
		}
		return PortalDocumentDetail{}, fmt.Errorf("lecture du document : %w", err)
	}

	versions, err := s.q.PortalListDocumentVersions(ctx, documentID)
	if err != nil {
		return PortalDocumentDetail{}, fmt.Errorf("lecture des versions : %w", err)
	}
	acks, err := s.q.PortalListDocumentAcknowledgements(ctx, documentID)
	if err != nil {
		return PortalDocumentDetail{}, fmt.Errorf("lecture des accuses : %w", err)
	}
	copies, err := listSignedCopies(ctx, s.q, db.ListSignedCopiesParams{DocumentID: &documentID})
	if err != nil {
		return PortalDocumentDetail{}, err
	}

	byVersion := map[uuid.UUID][]PortalAcknowledgement{}
	for _, a := range acks {
		if a.DocumentVersionID == nil {
			continue
		}
		byVersion[*a.DocumentVersionID] = append(byVersion[*a.DocumentVersionID], PortalAcknowledgement{
			Decision: a.Decision, At: a.At, ActorName: a.ActorName, Mine: a.UserID != nil && *a.UserID == userID,
		})
	}

	out := PortalDocumentDetail{
		ID: doc.ID, Kind: doc.Kind, Title: doc.Title, Expects: doc.Expects,
		Project:    DeliverableRef{ID: doc.ProjectID, Name: doc.ProjectName},
		ClientName: doc.ClientName,
		Previous:   []PortalDocumentVersion{},
	}

	found := false
	for _, v := range versions {
		if v.Numero == nil || v.PublishedAt == nil {
			continue
		}
		pv := PortalDocumentVersion{
			ID: v.ID, Numero: *v.Numero, Filename: v.Filename, SizeBytes: v.SizeBytes,
			Sha256: hex.EncodeToString(v.Sha256), PublishedAt: *v.PublishedAt,
			FirstReadAt: v.FirstReadAt, AcceptedAt: v.AcceptedAt,
			Acknowledgements: byVersion[v.ID],
		}
		if pv.Acknowledgements == nil {
			pv.Acknowledgements = []PortalAcknowledgement{}
		}
		versionID := v.ID
		pv.SignedCopy = portalSignedCopyFor(copies, func(r db.ListSignedCopiesRow) bool {
			return r.DocumentVersionID != nil && *r.DocumentVersionID == versionID
		})
		if doc.CurrentVersionID != nil && *doc.CurrentVersionID == v.ID {
			out.Current = pv
			found = true
			continue
		}
		out.Previous = append(out.Previous, pv)
	}
	if !found {
		return PortalDocumentDetail{}, domain.ErrNotFound
	}

	out.Status = documentStatus(doc.Expects, true, out.Current.FirstReadAt, out.Current.AcceptedAt)
	out.Statements.Read = documentStatement(AckRead, doc.Title, out.Current.Numero, out.Current.PublishedAt, out.Current.Sha256, doc.ClientName)
	if doc.Expects == DocumentExpectsAccept {
		out.Statements.Accept = documentStatement(AckAccept, doc.Title, out.Current.Numero, out.Current.PublishedAt, out.Current.Sha256, doc.ClientName)
	}
	for _, a := range out.Current.Acknowledgements {
		if !a.Mine {
			continue
		}
		switch a.Decision {
		case AckRead:
			out.ReadByMe = true
		case AckAccept:
			out.AcceptedByMe = true
			// Accepter vaut lecture.
			out.ReadByMe = true
		}
	}

	return out, nil
}

// PortalOpenVersion rend le fichier d'une version publiee d'un document de
// l'appelant. A l'appelant de fermer le flux.
func (s *DocumentService) PortalOpenVersion(ctx context.Context, userID, versionID uuid.UUID) (DocumentFile, io.ReadCloser, error) {
	version, err := s.q.PortalGetDocumentVersion(ctx, db.PortalGetDocumentVersionParams{UserID: userID, VersionID: versionID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DocumentFile{}, nil, domain.ErrNotFound
		}
		return DocumentFile{}, nil, fmt.Errorf("lecture de la version : %w", err)
	}

	content, err := s.files.Open(version.StorageKey)
	if err != nil {
		return DocumentFile{}, nil, fmt.Errorf("ouverture du fichier : %w", err)
	}

	return DocumentFile{Filename: version.Filename, SizeBytes: version.SizeBytes}, content, nil
}

// AcknowledgeInput est le geste du client sur une version.
type AcknowledgeInput struct {
	UserID    uuid.UUID
	VersionID uuid.UUID
	Decision  string
	// L'empreinte que le portail a affichee, en hexadecimal : le client
	// accepte ce qu'il a vu, pas ce qui serait devenu courant entre-temps.
	Sha256 string
	// La phrase que le portail a affichee. Elle doit etre celle que le serveur
	// compose a l'instant : un titre ou un nom de client change entre
	// l'affichage et le clic ferait enregistrer une phrase jamais lue.
	Statement string
	IP        string
	UserAgent string
}

// Acknowledge enregistre « lu » ou « accepte » sur la version courante d'un
// document. Rend la page a jour, et vrai quand l'accuse vient d'etre cree :
// un second clic rend le premier, sans e-mail ni notification de plus.
func (s *DocumentService) Acknowledge(ctx context.Context, in AcknowledgeInput) (PortalDocumentDetail, bool, error) {
	if in.Decision != AckRead && in.Decision != AckAccept {
		return PortalDocumentDetail{}, false, domain.ErrValidation.WithDetails(map[string]any{"decision": "Valeur attendue : lu ou accepte"})
	}
	seen, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(in.Sha256)))
	if err != nil || len(seen) != sha256.Size {
		return PortalDocumentDetail{}, false, domain.ErrValidation.WithDetails(map[string]any{"sha256": "Empreinte SHA-256 attendue, en hexadécimal"})
	}

	version, err := s.q.PortalGetDocumentVersion(ctx, db.PortalGetDocumentVersionParams{UserID: in.UserID, VersionID: in.VersionID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalDocumentDetail{}, false, domain.ErrNotFound
		}
		return PortalDocumentDetail{}, false, fmt.Errorf("lecture de la version : %w", err)
	}
	if in.Decision == AckAccept && version.Expects != DocumentExpectsAccept {
		return PortalDocumentDetail{}, false, domain.ErrValidation.WithDetails(map[string]any{"decision": "Ce document se lit, il ne s'accepte pas"})
	}
	if version.Numero == nil || version.PublishedAt == nil {
		return PortalDocumentDetail{}, false, domain.ErrNotFound
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PortalDocumentDetail{}, false, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	locked, err := q.LockDocumentForAck(ctx, version.DocumentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalDocumentDetail{}, false, domain.ErrNotFound
		}
		return PortalDocumentDetail{}, false, fmt.Errorf("verrou du document : %w", err)
	}
	// Une autre version est devenue courante, ou ce n'est pas le fichier que
	// le client a eu sous les yeux.
	if locked.CurrentVersionID == nil || *locked.CurrentVersionID != version.ID || !bytes.Equal(seen, version.Sha256) {
		return PortalDocumentDetail{}, false, ErrDocumentVersionChanged
	}

	who, err := q.GetAcknowledgingUser(ctx, in.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalDocumentDetail{}, false, domain.ErrUnauthorized
		}
		return PortalDocumentDetail{}, false, fmt.Errorf("lecture du compte : %w", err)
	}

	fingerprint := hex.EncodeToString(version.Sha256)
	statement := documentStatement(in.Decision, version.Title, *version.Numero, *version.PublishedAt, fingerprint, version.ClientName)
	if strings.TrimSpace(in.Statement) != statement {
		return PortalDocumentDetail{}, false, ErrDocumentVersionChanged
	}
	userID, clientID, versionID := in.UserID, version.ClientID, version.ID

	ack, err := q.InsertAcknowledgement(ctx, db.InsertAcknowledgementParams{
		ProjectID: version.ProjectID, DocumentVersionID: &versionID, Decision: in.Decision,
		ContentSha256: version.Sha256, Statement: statement,
		UserID: &userID, ActorEmail: who.Email, ActorName: who.Name,
		ClientID: &clientID, ClientName: version.ClientName,
		Ip: truncate(in.IP, 64), UserAgent: truncate(in.UserAgent, 300),
	})
	created := true
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return PortalDocumentDetail{}, false, fmt.Errorf("enregistrement de l'accuse : %w", err)
		}
		// Deja donne : le premier fait foi.
		created = false
	}

	if created && in.Decision == AckAccept {
		if err := s.notifyAccepted(ctx, q, version, in.UserID); err != nil {
			return PortalDocumentDetail{}, false, err
		}
		if err := s.sendReceipt(ctx, q, version, in.UserID, who.Email, fingerprint, ack.At); err != nil {
			return PortalDocumentDetail{}, false, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return PortalDocumentDetail{}, false, fmt.Errorf("validation de la transaction : %w", err)
	}

	detail, err := s.PortalDocument(ctx, in.UserID, version.DocumentID)
	return detail, created, err
}

// notifyAccepted previent l'equipe du projet qu'un document est accepte.
func (s *DocumentService) notifyAccepted(ctx context.Context, q *db.Queries, version db.PortalGetDocumentVersionRow, actor uuid.UUID) error {
	project, err := q.GetProjectForDocuments(ctx, version.ProjectID)
	if err != nil {
		return fmt.Errorf("lecture du projet : %w", err)
	}
	recipients, err := q.ListDocumentNotificationRecipients(ctx, db.ListDocumentNotificationRecipientsParams{
		VersionID: version.ID, ActorID: actor,
	})
	if err != nil {
		return fmt.Errorf("recherche des destinataires : %w", err)
	}

	projectID := version.ProjectID
	return deliver(ctx, q, s.bus, notice{
		Kind:    NotifyDocumentAccepted,
		ActorID: actor,
		Payload: map[string]any{
			"title": version.Title, "project": project.Name, "kind": version.Kind,
			"version": *version.Numero, "document_id": version.DocumentID,
		},
		ProjectID:  &projectID,
		Recipients: recipients,
	})
}

// sendReceipt met en file le recu de l'acceptation pour la personne qui
// vient d'accepter.
func (s *DocumentService) sendReceipt(
	ctx context.Context, q *db.Queries, version db.PortalGetDocumentVersionRow, userID uuid.UUID, email, fingerprint string, at time.Time,
) error {
	if !s.mailEnabled {
		return nil
	}

	project, err := q.GetProjectForDocuments(ctx, version.ProjectID)
	if err != nil {
		return fmt.Errorf("lecture du projet : %w", err)
	}
	user, err := q.GetUserByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("lecture du compte : %w", err)
	}

	url := fmt.Sprintf("%s/client/documents/%s", s.clientURL, version.DocumentID)
	msg, err := mailer.DocumentReceipt(email, user.Firstname, project.Name, version.Title, int(*version.Numero), fingerprint, at, url)
	if err != nil {
		return err
	}

	return enqueue(ctx, q, msg)
}

// documentStatement compose la phrase que le client valide. Elle ne depend que
// de donnees figees : la phrase affichee avant le clic et celle qui s'ecrit
// dans l'accuse sont la meme.
func documentStatement(decision, title string, numero int32, publishedAt time.Time, fingerprint, clientName string) string {
	d := publishedAt.In(zone.Location())
	date := fmt.Sprintf("%d %s %d", d.Day(), frenchMonths[d.Month()-1], d.Year())

	if decision == AckAccept {
		return fmt.Sprintf("J'accepte le document « %s », version %d publiée le %s, d'empreinte SHA-256 %s, au nom de %s.",
			title, numero, date, fingerprint, clientName)
	}

	return fmt.Sprintf("J'ai lu le document « %s », version %d publiée le %s, d'empreinte SHA-256 %s.",
		title, numero, date, fingerprint)
}

// --- Fichiers -----------------------------------------------------------------

// storedFile est un fichier pose sur le disque, pas encore inscrit en base.
type storedFile struct {
	key      string
	filename string
	size     int64
	sha256   []byte
}

func (f storedFile) params(documentID, actor uuid.UUID) db.CreateDocumentVersionParams {
	return db.CreateDocumentVersionParams{
		DocumentID: documentID, Filename: f.filename, ContentType: "application/pdf",
		SizeBytes: f.size, StorageKey: f.key, Sha256: f.sha256, UploadedBy: &actor,
	}
}

// pdfMagic ouvre tout fichier PDF.
var pdfMagic = []byte("%PDF-")

// store verifie qu'un fichier est un PDF, l'ecrit sur le disque et calcule son
// empreinte au passage.
//
// L'empreinte est prise sur les octets memes qui partent sur le disque : ni
// recue du client, ni recalculee apres coup sur un fichier qui aurait pu
// bouger entre-temps.
func (s *DocumentService) store(file UploadedFile) (storedFile, error) {
	filename := cleanDocumentFilename(file.Filename)
	if filename == "" {
		return storedFile{}, domain.ErrValidation.WithDetails(map[string]any{"file": "Nom de fichier invalide"})
	}
	if file.Content == nil {
		return storedFile{}, domain.ErrValidation.WithDetails(map[string]any{"file": "Aucun fichier reçu"})
	}

	// Le type se lit dans le contenu, jamais dans ce que le navigateur annonce.
	head := make([]byte, 512)
	n, err := io.ReadFull(file.Content, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return storedFile{}, fmt.Errorf("lecture du fichier : %w", err)
	}
	head = head[:n]
	if !bytes.HasPrefix(head, pdfMagic) || http.DetectContentType(head) != "application/pdf" {
		return storedFile{}, domain.ErrValidation.WithDetails(map[string]any{"file": "Seuls les fichiers PDF sont acceptés"})
	}

	hash := sha256.New()
	reader := io.TeeReader(io.MultiReader(bytes.NewReader(head), file.Content), hash)

	key, size, err := s.files.Save(reader, s.maxFile)
	if err != nil {
		if errors.Is(err, storage.ErrTooLarge) {
			return storedFile{}, domain.ErrValidation.WithDetails(map[string]any{
				"file": fmt.Sprintf("Le fichier dépasse %d Mo", s.maxFile/(1<<20)),
			})
		}
		return storedFile{}, fmt.Errorf("ecriture du fichier : %w", err)
	}

	return storedFile{key: key, filename: filename, size: size, sha256: hash.Sum(nil)}, nil
}

// discard retire du disque un fichier que la base n'a pas garde. Une erreur
// n'est pas remontee : le geste a deja echoue, ou deja reussi.
func (s *DocumentService) discard(key string) {
	if key != "" {
		_ = s.files.Remove(key)
	}
}

// cleanDocumentFilename garde le nom du fichier sans chemin, sans caractere
// de controle ni de format (U+202E retournerait « devis.lmth » en
// « devis.html » a l'affichage), borne a 200 caracteres et termine par .pdf :
// le contenu a ete verifie, le nom ne doit pas promettre autre chose a qui
// enregistre le fichier.
func cleanDocumentFilename(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "." || name == "/" || name == "" {
		return ""
	}

	stem := strings.TrimSpace(strings.TrimSuffix(name, filepath.Ext(name)))
	if stem == "" {
		stem = "document"
	}

	return truncateRunes(stem, 196) + ".pdf"
}

func cleanDocumentTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", domain.ErrValidation.WithDetails(map[string]any{"title": "Le titre est requis"})
	}
	if len([]rune(title)) > maxDocumentTitle {
		return "", domain.ErrValidation.WithDetails(map[string]any{
			"title": fmt.Sprintf("Le titre ne dépasse pas %d caractères", maxDocumentTitle),
		})
	}

	return title, nil
}

// --- Conservation -------------------------------------------------------------

// PurgeEvidence retire l'identite des accuses plus vieux que la duree de
// conservation, les adresses des relances de PV, et l'identite du salarie qui
// a depose un exemplaire signe. Ce qui prouve reste : empreinte, date,
// decision, phrase, nombre de destinataires, fichier signe.
//
// Elle repasse aussi sur les fichiers d'un autre client effaces au
// remplacement d'un exemplaire signe : un echec du disque, ou un arret entre
// la validation et l'effacement, les y aurait laisses.
func (s *DocumentService) PurgeEvidence(ctx context.Context) (int64, error) {
	n, err := s.purgeIdentities(ctx)
	if sweep := s.sweepErasedSignedCopies(ctx); sweep != nil {
		err = errors.Join(err, sweep)
	}
	return n, err
}

// sweepErasedSignedCopies retire du disque les fichiers effaces des
// exemplaires signes. Sans effet pour un fichier deja parti : Remove ignore
// l'absence.
func (s *DocumentService) sweepErasedSignedCopies(ctx context.Context) error {
	keys, err := s.q.ListErasedSignedCopyKeys(ctx)
	if err != nil {
		return fmt.Errorf("fichiers effaces des exemplaires signes : %w", err)
	}
	var errs []error
	for _, k := range keys {
		if err := s.files.Remove(k); err != nil {
			errs = append(errs, fmt.Errorf("fichier efface %s : %w", k, err))
		}
	}
	return errors.Join(errs...)
}

func (s *DocumentService) purgeIdentities(ctx context.Context) (int64, error) {
	if s.retention <= 0 {
		return 0, nil
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	if err := q.SetEvidencePurge(ctx); err != nil {
		return 0, fmt.Errorf("declaration de la purge : %w", err)
	}
	cutoff := s.now().Add(-s.retention)
	n, err := q.PurgeAcknowledgementIdentities(ctx, cutoff)
	if err != nil {
		return 0, fmt.Errorf("anonymisation des accuses : %w", err)
	}
	reminders, err := q.PurgeAcceptanceReminderRecipients(ctx, cutoff)
	if err != nil {
		return 0, fmt.Errorf("anonymisation des relances : %w", err)
	}
	uploaders, err := q.PurgeSignedCopyUploaders(ctx, cutoff)
	if err != nil {
		return 0, fmt.Errorf("anonymisation des exemplaires signes : %w", err)
	}
	reminders += uploaders

	// Des compteurs seulement : le journal est en ajout seul.
	if n+reminders > 0 {
		details, err := json.Marshal(map[string]any{
			"acknowledgements": n, "reminders": reminders - uploaders, "signed_copies": uploaders, "cutoff": cutoff,
		})
		if err != nil {
			return 0, fmt.Errorf("details de l'audit : %w", err)
		}
		if err := q.InsertAudit(ctx, db.InsertAuditParams{
			Action: "evidence.purged", TargetType: "acknowledgement", TargetID: "", Details: details,
		}); err != nil {
			return 0, fmt.Errorf("audit : %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("validation de la transaction : %w", err)
	}

	return n + reminders, nil
}
