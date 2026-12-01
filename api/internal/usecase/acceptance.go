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
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/plugiit/piilot-app/api/internal/domain"
	mailer "github.com/plugiit/piilot-app/api/internal/mail"
	"github.com/plugiit/piilot-app/api/internal/repository/db"
	"github.com/plugiit/piilot-app/api/internal/storage"
	"github.com/plugiit/piilot-app/api/internal/zone"
)

// PV de recette : redige dans Piilot, emis au client, tranche sur le portail
// (sans reserves, avec reserves, refus) ou repute accepte apres relances.
// Conception : docs/documents-de-projet.md, § 1.3.

// Issues d'un PV. Les trois premieres sont aussi les decisions de l'accuse.
const (
	AcceptanceWithout = "sans_reserves"
	AcceptanceWith    = "avec_reserves"
	AcceptanceRefused = "refus"
	AcceptanceTacit   = "tacite"
)

// Etats d'un PV, tels que les ecrans les affichent. Aucune colonne ne les
// porte : ils se deduisent des dates et de l'issue.
const (
	AcceptanceStatusDraft    = "brouillon"
	AcceptanceStatusPending  = "en_attente"
	AcceptanceStatusReserved = "reserves"
	AcceptanceStatusClosed   = "clos"
	AcceptanceStatusRefused  = "refuse"
)

// Pourquoi la recette tacite ne court pas sur un PV en attente.
const (
	TacitBlockedNoRecipient = "no_recipient"
	TacitBlockedMail        = "mail_disabled"
)

// Bornes et delais.
const (
	maxAcceptanceNotes       = 5000
	maxAcceptanceReservation = 2000
	maxAcceptanceReasons     = 20
	// Une relance ne part pas moins de 24 h apres la precedente, meme quand
	// la tache a pris du retard ; la recette tacite attend 48 h apres la
	// derniere.
	acceptanceReminderGap = 24 * time.Hour
	acceptanceTacitGap    = 48 * time.Hour
	acceptanceDay         = 24 * time.Hour
)

// ErrNoPortalRecipient : personne, chez le client, pour recevoir le PV.
var ErrNoPortalRecipient = &domain.Error{
	Status: http.StatusConflict, Code: "NO_PORTAL_RECIPIENT",
	Message: "Aucun compte du portail n'est ouvert pour le client de ce projet : invitez quelqu'un avant d'émettre le PV",
}

// ErrAcceptanceIssued : le geste n'a de sens que sur un brouillon.
var ErrAcceptanceIssued = &domain.Error{
	Status: http.StatusConflict, Code: "REPORT_ISSUED",
	Message: "Ce PV est émis : il ne se modifie plus",
}

// ErrAcceptancePending : un PV attend deja la reponse du client sur ce projet.
var ErrAcceptancePending = &domain.Error{
	Status: http.StatusConflict, Code: "REPORT_PENDING",
	Message: "Un autre PV attend déjà la réponse du client sur ce projet",
}

// ErrDeliverableChanged : un livrable a recu une version depuis le brouillon.
var ErrDeliverableChanged = &domain.Error{
	Status: http.StatusConflict, Code: "DELIVERABLE_CHANGED",
	Message: "Un livrable a reçu une nouvelle version depuis le brouillon : vérifiez la liste et enregistrez-la",
}

// ErrAcceptanceDecided : le client a deja repondu, ou le PV est repute
// accepte.
var ErrAcceptanceDecided = &domain.Error{
	Status: http.StatusConflict, Code: "REPORT_DECIDED",
	Message: "Ce PV a déjà reçu une réponse",
}

// AcceptanceTerms sont les conditions d'un PV : relances, recette tacite,
// garantie.
type AcceptanceTerms struct {
	ReminderDays   []int `json:"reminder_days"`
	TacitAfterDays int   `json:"tacit_after_days"`
	WarrantyMonths int   `json:"warranty_months"`
}

// DocumentSettings sont les reglages de la recette, repris par chaque
// nouveau PV.
type DocumentSettings struct {
	AcceptanceTerms
	UpdatedAt time.Time `json:"updated_at"`
}

// AcceptanceReportSummary est un PV dans une liste.
type AcceptanceReportSummary struct {
	ID               uuid.UUID  `json:"id"`
	Numero           *int32     `json:"numero"`
	Title            string     `json:"title"`
	Status           string     `json:"status"`
	Outcome          *string    `json:"outcome"`
	IssuedAt         *time.Time `json:"issued_at"`
	TacitDueAt       *time.Time `json:"tacit_due_at"`
	DecidedAt        *time.Time `json:"decided_at"`
	ReservationsOpen int        `json:"reservations_open"`
	ClosedAt         *time.Time `json:"closed_at"`
	WarrantyEndsOn   *string    `json:"warranty_ends_on"`
	CreatedAt        time.Time  `json:"created_at"`
}

// AcceptanceItem est un livrable recette.
type AcceptanceItem struct {
	Deliverable DeliverableRef `json:"deliverable"`
	VersionID   uuid.UUID      `json:"version_id"`
	Version     int32          `json:"version"`
	// Fichier depose, ou lien.
	Filename  string `json:"filename"`
	SizeBytes int64  `json:"size_bytes"`
	URL       string `json:"url"`
	// Empreinte du fichier, figee a l'emission ; vide au brouillon et pour un
	// lien.
	Sha256 string `json:"sha256"`
	// Brouillon : une version plus recente est arrivee depuis.
	Outdated bool `json:"outdated"`
	// Decision actuelle de la version recettee dans le circuit des livrables :
	// en_attente, valide ou retours. A la cloture, le PV valide les versions
	// en attente ; une version en retours le reste.
	Decision string `json:"decision"`
}

// AcceptanceCandidate est un livrable du projet qu'un brouillon peut retenir.
type AcceptanceCandidate struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	VersionID uuid.UUID `json:"version_id"`
	Version   int32     `json:"version"`
	// Decision du client sur cette version : en_attente, valide, retours.
	Decision string `json:"decision"`
	Selected bool   `json:"selected"`
}

// AcceptanceReminderEntry est un envoi au client : rang 0 a l'emission.
type AcceptanceReminderEntry struct {
	Rank           int       `json:"rank"`
	SentAt         time.Time `json:"sent_at"`
	RecipientCount int       `json:"recipient_count"`
	// Vide sans documents.manage, et apres la duree de conservation.
	Recipients []string `json:"recipients"`
}

// AcceptanceDecision est la reponse du client, telle que l'agence la lit.
type AcceptanceDecision struct {
	Outcome    string    `json:"outcome"`
	At         time.Time `json:"at"`
	ActorName  string    `json:"actor_name"`
	ActorEmail string    `json:"actor_email"`
	ClientName string    `json:"client_name"`
	Statement  string    `json:"statement"`
	Sha256     string    `json:"sha256"`
	// Motif d'un refus.
	Reason string `json:"reason"`
	// Vides sans documents.manage.
	IP        string `json:"ip"`
	UserAgent string `json:"user_agent"`
}

// AcceptanceTicket est le ticket ouvert par une reserve.
type AcceptanceTicket struct {
	ID      uuid.UUID `json:"id"`
	Numero  int64     `json:"numero"`
	Subject string    `json:"subject"`
	Status  string    `json:"status"`
}

// AcceptanceReservation est une reserve, ou un point d'un refus.
type AcceptanceReservation struct {
	ID          uuid.UUID         `json:"id"`
	Deliverable *DeliverableRef   `json:"deliverable"`
	Description string            `json:"description"`
	Ticket      *AcceptanceTicket `json:"ticket"`
	LiftedAt    *time.Time        `json:"lifted_at"`
	// corrigee ou sans_suite.
	LiftedHow *string   `json:"lifted_how"`
	CreatedAt time.Time `json:"created_at"`
}

// AcceptanceReportDetail est l'ecran d'un PV, cote agence.
type AcceptanceReportDetail struct {
	ID         uuid.UUID        `json:"id"`
	Numero     *int32           `json:"numero"`
	Title      string           `json:"title"`
	Notes      string           `json:"notes"`
	Status     string           `json:"status"`
	Outcome    *string          `json:"outcome"`
	Project    DeliverableRef   `json:"project"`
	Client     DeliverableRef   `json:"client"`
	IsInternal bool             `json:"is_internal"`
	Terms      AcceptanceTerms  `json:"terms"`
	Items      []AcceptanceItem `json:"items"`
	// Brouillon seulement : les livrables du projet a cocher.
	Candidates []AcceptanceCandidate `json:"candidates"`

	IssuedAt   *time.Time                `json:"issued_at"`
	TacitDueAt *time.Time                `json:"tacit_due_at"`
	Sha256     string                    `json:"sha256"`
	Reminders  []AcceptanceReminderEntry `json:"reminders"`
	// En attente : la prochaine relance, et la date a partir de laquelle la
	// recette sera reputee acceptee si tout part comme prevu.
	NextReminderAt *time.Time `json:"next_reminder_at"`
	TacitAt        *time.Time `json:"tacit_at"`
	// En attente : pourquoi la recette tacite ne court pas (pas de compte
	// du portail, envoi d'e-mails non configure). Vide sinon.
	TacitBlocked     string `json:"tacit_blocked"`
	PortalRecipients int    `json:"portal_recipients"`

	Decision         *AcceptanceDecision     `json:"decision"`
	DecidedAt        *time.Time              `json:"decided_at"`
	WarrantyEndsOn   *string                 `json:"warranty_ends_on"`
	ClosedAt         *time.Time              `json:"closed_at"`
	ReservationsOpen int                     `json:"reservations_open"`
	Reservations     []AcceptanceReservation `json:"reservations"`
	ReplacesID       *uuid.UUID              `json:"replaces_id"`
	CreatedAt        time.Time               `json:"created_at"`
	// Exemplaires signes hors plateforme, remplaces compris.
	SignedCopies []SignedCopy `json:"signed_copies"`
}

// AcceptanceService sert les PV de recette, cote agence, cote portail et
// pour la tache de fond.
type AcceptanceService struct {
	pool    *pgxpool.Pool
	q       *db.Queries
	files   storage.Store
	tickets *TicketService
	bus     Bus

	clientURL   string
	mailEnabled bool
	now         func() time.Time
}

// NewAcceptanceService construit le service.
func NewAcceptanceService(pool *pgxpool.Pool, files storage.Store, tickets *TicketService, bus Bus) *AcceptanceService {
	return &AcceptanceService{pool: pool, q: db.New(pool), files: files, tickets: tickets, bus: bus, now: time.Now}
}

// SetMail active les e-mails au client. clientURL : l'adresse du portail.
// Sans envoi, aucune relance n'est inscrite : la recette tacite ne court pas
// sur un client qui n'a rien recu.
func (s *AcceptanceService) SetMail(clientURL string, enabled bool) {
	s.clientURL = strings.TrimRight(clientURL, "/")
	s.mailEnabled = enabled
}

// SetClock remplace l'horloge : les tests avancent le temps sans attendre.
func (s *AcceptanceService) SetClock(now func() time.Time) { s.now = now }

// acceptanceStatus deduit l'etat d'un PV.
func acceptanceStatus(issuedAt *time.Time, outcome *string, closedAt *time.Time) string {
	switch {
	case issuedAt == nil:
		return AcceptanceStatusDraft
	case outcome == nil:
		return AcceptanceStatusPending
	case *outcome == AcceptanceRefused:
		return AcceptanceStatusRefused
	case closedAt != nil:
		return AcceptanceStatusClosed
	default:
		return AcceptanceStatusReserved
	}
}

func intsOf(values []int32) []int {
	out := make([]int, len(values))
	for i, v := range values {
		out[i] = int(v)
	}
	return out
}

func int32sOf(values []int) []int32 {
	out := make([]int32, len(values))
	for i, v := range values {
		out[i] = int32(v)
	}
	return out
}

func termsOf(r db.AcceptanceReport) AcceptanceTerms {
	return AcceptanceTerms{
		ReminderDays: intsOf(r.ReminderDays), TacitAfterDays: int(r.TacitAfterDays), WarrantyMonths: int(r.WarrantyMonths),
	}
}

// validateTerms verifie des conditions de recette : une a trois relances,
// croissantes, la derniere au moins deux jours avant l'echeance ; un delai
// de recette tacite de 7 a 90 jours ; une garantie de 0 a 24 mois.
func validateTerms(t AcceptanceTerms) error {
	details := map[string]any{}
	if t.TacitAfterDays < 7 || t.TacitAfterDays > 90 {
		details["tacit_after_days"] = "Entre 7 et 90 jours"
	}
	if t.WarrantyMonths < 0 || t.WarrantyMonths > 24 {
		details["warranty_months"] = "Entre 0 et 24 mois"
	}
	if len(t.ReminderDays) < 1 || len(t.ReminderDays) > 3 {
		details["reminder_days"] = "Une à trois relances"
	} else {
		previous := 0
		for _, d := range t.ReminderDays {
			if d <= previous {
				details["reminder_days"] = "Des jours croissants, à partir de J+1"
				break
			}
			previous = d
		}
		if _, bad := details["reminder_days"]; !bad && previous > t.TacitAfterDays-2 {
			details["reminder_days"] = "La dernière relance part au moins deux jours avant la recette tacite"
		}
	}
	if len(details) > 0 {
		return domain.ErrValidation.WithDetails(details)
	}
	return nil
}

// --- Reglages -----------------------------------------------------------------

// Settings rend les reglages de la recette.
func (s *AcceptanceService) Settings(ctx context.Context) (DocumentSettings, error) {
	row, err := s.q.GetDocumentSettings(ctx)
	if err != nil {
		return DocumentSettings{}, fmt.Errorf("lecture des reglages : %w", err)
	}
	return DocumentSettings{
		AcceptanceTerms: AcceptanceTerms{
			ReminderDays: intsOf(row.ReminderDays), TacitAfterDays: int(row.TacitAfterDays), WarrantyMonths: int(row.WarrantyMonths),
		},
		UpdatedAt: row.UpdatedAt,
	}, nil
}

// UpdateSettings change les reglages. Les PV deja crees gardent les leurs.
func (s *AcceptanceService) UpdateSettings(ctx context.Context, in AcceptanceTerms) (DocumentSettings, error) {
	if err := validateTerms(in); err != nil {
		return DocumentSettings{}, err
	}
	row, err := s.q.UpdateDocumentSettings(ctx, db.UpdateDocumentSettingsParams{
		ReminderDays: int32sOf(in.ReminderDays), TacitAfterDays: int32(in.TacitAfterDays), WarrantyMonths: int32(in.WarrantyMonths),
	})
	if err != nil {
		return DocumentSettings{}, fmt.Errorf("ecriture des reglages : %w", err)
	}
	return DocumentSettings{
		AcceptanceTerms: AcceptanceTerms{
			ReminderDays: intsOf(row.ReminderDays), TacitAfterDays: int(row.TacitAfterDays), WarrantyMonths: int(row.WarrantyMonths),
		},
		UpdatedAt: row.UpdatedAt,
	}, nil
}

// --- Agence -------------------------------------------------------------------

// projectAcceptanceReports rend les vingt derniers PV d'un projet.
func projectAcceptanceReports(ctx context.Context, q *db.Queries, projectID uuid.UUID) ([]AcceptanceReportSummary, error) {
	rows, err := q.ListProjectAcceptanceReports(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("liste des PV : %w", err)
	}
	out := make([]AcceptanceReportSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, AcceptanceReportSummary{
			ID: r.ID, Numero: r.Numero, Title: r.Title,
			Status:  acceptanceStatus(r.IssuedAt, r.Outcome, r.ClosedAt),
			Outcome: r.Outcome, IssuedAt: r.IssuedAt, TacitDueAt: r.TacitDueAt, DecidedAt: r.DecidedAt,
			ReservationsOpen: int(r.ReservationsOpen), ClosedAt: r.ClosedAt,
			WarrantyEndsOn: formatDate(r.WarrantyEndsOn), CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}

// CreateAcceptanceInput : un nouveau brouillon de PV.
type CreateAcceptanceInput struct {
	ProjectID uuid.UUID
	// Vide : « Procès-verbal de recette ».
	Title string
	Actor uuid.UUID
}

// Create ouvre un brouillon de PV. Les conditions viennent des reglages ; les
// livrables qui ont une version sont proposes coches. Un brouillon ouvert
// apres un PV refuse le remplace.
func (s *AcceptanceService) Create(ctx context.Context, in CreateAcceptanceInput, access DocumentAccess) (AcceptanceReportDetail, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "Procès-verbal de recette"
	}
	title, err := cleanDocumentTitle(title)
	if err != nil {
		return AcceptanceReportDetail{}, err
	}

	if _, err := s.q.GetProjectForDocuments(ctx, in.ProjectID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AcceptanceReportDetail{}, domain.ErrNotFound
		}
		return AcceptanceReportDetail{}, fmt.Errorf("lecture du projet : %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AcceptanceReportDetail{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	var replaces *uuid.UUID
	if id, err := q.LastUnreplacedRefusedReport(ctx, in.ProjectID); err == nil {
		replaces = &id
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return AcceptanceReportDetail{}, fmt.Errorf("lecture du dernier PV refuse : %w", err)
	}

	id, err := q.CreateAcceptanceReport(ctx, db.CreateAcceptanceReportParams{
		ProjectID: in.ProjectID, Title: title, ReplacesID: replaces, CreatedBy: &in.Actor,
	})
	if err != nil {
		return AcceptanceReportDetail{}, fmt.Errorf("creation du PV : %w", err)
	}

	candidates, err := q.ListAcceptanceCandidates(ctx, in.ProjectID)
	if err != nil {
		return AcceptanceReportDetail{}, fmt.Errorf("livrables du projet : %w", err)
	}
	for i, c := range candidates {
		if err := q.InsertAcceptanceReportItem(ctx, db.InsertAcceptanceReportItemParams{
			ReportID: id, DeliverableID: c.ID, DeliverableVersionID: c.VersionID, Position: int32(i),
		}); err != nil {
			return AcceptanceReportDetail{}, fmt.Errorf("livrable du PV : %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return AcceptanceReportDetail{}, fmt.Errorf("validation de la transaction : %w", err)
	}

	return s.Get(ctx, id, access)
}

// UpdateAcceptanceInput : ce qui change sur un brouillon ; un champ absent
// garde sa valeur. Items remplace la liste des livrables, chacun a sa
// version courante.
type UpdateAcceptanceInput struct {
	Title          *string
	Notes          *string
	ReminderDays   *[]int
	TacitAfterDays *int
	WarrantyMonths *int
	Items          *[]uuid.UUID
}

// Update modifie un brouillon.
func (s *AcceptanceService) Update(ctx context.Context, id uuid.UUID, in UpdateAcceptanceInput, access DocumentAccess) (AcceptanceReportDetail, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AcceptanceReportDetail{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	report, err := q.LockAcceptanceReport(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AcceptanceReportDetail{}, domain.ErrNotFound
		}
		return AcceptanceReportDetail{}, fmt.Errorf("verrou du PV : %w", err)
	}
	if report.IssuedAt != nil {
		return AcceptanceReportDetail{}, ErrAcceptanceIssued
	}

	title, notes, terms := report.Title, report.Notes, termsOf(report)
	if in.Title != nil {
		if title, err = cleanDocumentTitle(*in.Title); err != nil {
			return AcceptanceReportDetail{}, err
		}
	}
	if in.Notes != nil {
		notes = strings.TrimSpace(*in.Notes)
		if len([]rune(notes)) > maxAcceptanceNotes {
			return AcceptanceReportDetail{}, domain.ErrValidation.WithDetails(map[string]any{
				"notes": fmt.Sprintf("Les notes ne dépassent pas %d caractères", maxAcceptanceNotes),
			})
		}
	}
	if in.ReminderDays != nil {
		terms.ReminderDays = *in.ReminderDays
	}
	if in.TacitAfterDays != nil {
		terms.TacitAfterDays = *in.TacitAfterDays
	}
	if in.WarrantyMonths != nil {
		terms.WarrantyMonths = *in.WarrantyMonths
	}
	if err := validateTerms(terms); err != nil {
		return AcceptanceReportDetail{}, err
	}

	if _, err := q.UpdateAcceptanceReportDraft(ctx, db.UpdateAcceptanceReportDraftParams{
		ID: id, Title: title, Notes: notes, ReminderDays: int32sOf(terms.ReminderDays),
		TacitAfterDays: int32(terms.TacitAfterDays), WarrantyMonths: int32(terms.WarrantyMonths),
	}); err != nil {
		return AcceptanceReportDetail{}, fmt.Errorf("mise a jour du PV : %w", err)
	}

	if in.Items != nil {
		if err := replaceAcceptanceItems(ctx, q, id, report.ProjectID, *in.Items); err != nil {
			return AcceptanceReportDetail{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return AcceptanceReportDetail{}, fmt.Errorf("validation de la transaction : %w", err)
	}

	return s.Get(ctx, id, access)
}

// replaceAcceptanceItems remplace les livrables d'un brouillon, chacun a sa
// version courante.
func replaceAcceptanceItems(ctx context.Context, q *db.Queries, id, projectID uuid.UUID, deliverables []uuid.UUID) error {
	candidates, err := q.ListAcceptanceCandidates(ctx, projectID)
	if err != nil {
		return fmt.Errorf("livrables du projet : %w", err)
	}
	byID := make(map[uuid.UUID]db.ListAcceptanceCandidatesRow, len(candidates))
	for _, c := range candidates {
		byID[c.ID] = c
	}
	if err := q.DeleteAcceptanceReportItems(ctx, id); err != nil {
		return fmt.Errorf("livrables du PV : %w", err)
	}
	seen := map[uuid.UUID]bool{}
	for i, deliverableID := range deliverables {
		c, ok := byID[deliverableID]
		if !ok {
			return domain.ErrValidation.WithDetails(map[string]any{
				"items": "Un livrable retenu n'existe pas sur ce projet, ou n'a encore aucune version",
			})
		}
		if seen[deliverableID] {
			continue
		}
		seen[deliverableID] = true
		if err := q.InsertAcceptanceReportItem(ctx, db.InsertAcceptanceReportItemParams{
			ReportID: id, DeliverableID: c.ID, DeliverableVersionID: c.VersionID, Position: int32(i),
		}); err != nil {
			return fmt.Errorf("livrable du PV : %w", err)
		}
	}
	return nil
}

// Delete supprime un brouillon. Un PV emis ne se supprime pas.
func (s *AcceptanceService) Delete(ctx context.Context, id uuid.UUID) error {
	report, err := s.q.GetAcceptanceReport(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("lecture du PV : %w", err)
	}
	if report.AcceptanceReport.IssuedAt != nil {
		return ErrAcceptanceIssued
	}
	n, err := s.q.SoftDeleteAcceptanceReport(ctx, id)
	if err != nil {
		return fmt.Errorf("suppression du PV : %w", err)
	}
	if n == 0 {
		return ErrAcceptanceIssued
	}
	return nil
}

// Get rend l'ecran d'un PV.
func (s *AcceptanceService) Get(ctx context.Context, id uuid.UUID, access DocumentAccess) (AcceptanceReportDetail, error) {
	row, err := s.q.GetAcceptanceReport(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AcceptanceReportDetail{}, domain.ErrNotFound
		}
		return AcceptanceReportDetail{}, fmt.Errorf("lecture du PV : %w", err)
	}
	r := row.AcceptanceReport

	out := AcceptanceReportDetail{
		ID: r.ID, Numero: r.Numero, Title: r.Title, Notes: r.Notes,
		Status: acceptanceStatus(r.IssuedAt, r.Outcome, r.ClosedAt), Outcome: r.Outcome,
		Project:    DeliverableRef{ID: r.ProjectID, Name: row.ProjectName},
		Client:     DeliverableRef{ID: row.ClientID, Name: row.ClientName},
		IsInternal: row.IsInternal, Terms: termsOf(r),
		Items: []AcceptanceItem{}, Candidates: []AcceptanceCandidate{}, Reminders: []AcceptanceReminderEntry{},
		Reservations: []AcceptanceReservation{},
		IssuedAt:     r.IssuedAt, TacitDueAt: r.TacitDueAt, Sha256: hex.EncodeToString(r.ContentSha256),
		DecidedAt: r.DecidedAt, WarrantyEndsOn: formatDate(r.WarrantyEndsOn), ClosedAt: r.ClosedAt,
		ReservationsOpen: int(r.ReservationsOpen), ReplacesID: r.ReplacesID, CreatedAt: r.CreatedAt,
	}

	if r.IssuedAt != nil {
		// Emis : les livrables sont ceux du contenu fige, pas ceux du jour.
		content, err := decodeAcceptanceContent(r.Content)
		if err != nil {
			return AcceptanceReportDetail{}, err
		}
		out.Items = content.items()
		if err := s.itemDecisions(ctx, r.ID, out.Items); err != nil {
			return AcceptanceReportDetail{}, err
		}
	} else if err := s.draftItems(ctx, &out); err != nil {
		return AcceptanceReportDetail{}, err
	}

	reminders, err := s.q.ListAcceptanceReminders(ctx, id)
	if err != nil {
		return AcceptanceReportDetail{}, fmt.Errorf("relances du PV : %w", err)
	}
	for _, m := range reminders {
		entry := AcceptanceReminderEntry{Rank: int(m.Rank), SentAt: m.SentAt, RecipientCount: int(m.RecipientCount), Recipients: []string{}}
		if access.Evidence {
			entry.Recipients = m.Recipients
		}
		out.Reminders = append(out.Reminders, entry)
	}

	recipients, err := s.q.ListPortalRecipientsOfProject(ctx, r.ProjectID)
	if err != nil {
		return AcceptanceReportDetail{}, fmt.Errorf("comptes du portail : %w", err)
	}
	out.PortalRecipients = len(recipients)

	if r.IssuedAt != nil && r.Outcome == nil {
		next, tacit := acceptanceSchedule(r)
		out.NextReminderAt, out.TacitAt = next, &tacit
		switch {
		case len(recipients) == 0:
			out.TacitBlocked = TacitBlockedNoRecipient
		case !s.mailEnabled:
			out.TacitBlocked = TacitBlockedMail
		}
	}

	decision, err := s.q.GetAcceptanceDecision(ctx, &id)
	switch {
	case err == nil:
		d := AcceptanceDecision{
			Outcome: decision.Decision, At: decision.At, ActorName: decision.ActorName, ActorEmail: decision.ActorEmail,
			ClientName: decision.ClientName, Statement: decision.Statement, Sha256: hex.EncodeToString(decision.ContentSha256),
			Reason: decisionReason(decision.Input),
		}
		if access.Evidence {
			d.IP, d.UserAgent = decision.Ip, decision.UserAgent
		}
		out.Decision = &d
	case !errors.Is(err, pgx.ErrNoRows):
		return AcceptanceReportDetail{}, fmt.Errorf("decision du client : %w", err)
	}

	reservations, err := s.q.ListAcceptanceReservations(ctx, id)
	if err != nil {
		return AcceptanceReportDetail{}, fmt.Errorf("reserves du PV : %w", err)
	}
	for _, rv := range reservations {
		out.Reservations = append(out.Reservations, reservationOf(rv, func(status string) string { return status }))
	}

	copies, err := listSignedCopies(ctx, s.q, db.ListSignedCopiesParams{ReportID: &id})
	if err != nil {
		return AcceptanceReportDetail{}, err
	}
	out.SignedCopies = signedCopiesFor(copies, false, func(db.ListSignedCopiesRow) bool { return true })

	return out, nil
}

// draftItems remplit les livrables d'un brouillon et ceux du projet a cocher.
func (s *AcceptanceService) draftItems(ctx context.Context, out *AcceptanceReportDetail) error {
	items, err := s.q.ListAcceptanceReportItems(ctx, out.ID)
	if err != nil {
		return fmt.Errorf("livrables du PV : %w", err)
	}
	selected := map[uuid.UUID]bool{}
	for _, it := range items {
		selected[it.DeliverableID] = true
		out.Items = append(out.Items, AcceptanceItem{
			Deliverable: DeliverableRef{ID: it.DeliverableID, Name: it.Title},
			VersionID:   it.DeliverableVersionID, Version: it.Numero, URL: it.Url,
			Filename: textOf(it.AttachmentFilename), SizeBytes: sizeOf(it.AttachmentSizeBytes),
			Outdated: it.CurrentVersionID == nil || *it.CurrentVersionID != it.DeliverableVersionID,
			Decision: it.Decision,
		})
	}
	candidates, err := s.q.ListAcceptanceCandidates(ctx, out.Project.ID)
	if err != nil {
		return fmt.Errorf("livrables du projet : %w", err)
	}
	for _, c := range candidates {
		out.Candidates = append(out.Candidates, AcceptanceCandidate{
			ID: c.ID, Title: c.Title, VersionID: c.VersionID, Version: c.Numero, Decision: c.Decision, Selected: selected[c.ID],
		})
	}
	return nil
}

func reservationOf(rv db.ListAcceptanceReservationsRow, status func(string) string) AcceptanceReservation {
	entry := AcceptanceReservation{
		ID: rv.ID, Description: rv.Description, LiftedAt: rv.LiftedAt, LiftedHow: rv.LiftedHow, CreatedAt: rv.CreatedAt,
	}
	if rv.DeliverableID != nil && rv.DeliverableTitle != nil {
		entry.Deliverable = &DeliverableRef{ID: *rv.DeliverableID, Name: *rv.DeliverableTitle}
	}
	if rv.TicketID != nil && rv.TicketNumero != nil {
		ticket := AcceptanceTicket{ID: *rv.TicketID, Numero: *rv.TicketNumero, Subject: textOf(rv.TicketSubject)}
		if rv.TicketStatus != nil {
			ticket.Status = status(*rv.TicketStatus)
		}
		entry.Ticket = &ticket
	}
	return entry
}

// decisionReason lit le motif d'un refus dans la saisie de l'accuse.
func decisionReason(input []byte) string {
	var v struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(input, &v)
	return v.Reason
}

// acceptanceSchedule rend, pour un PV en attente, la prochaine relance due
// (nulle quand toutes sont parties) et la date a partir de laquelle il sera
// repute accepte si les relances partent a l'heure.
func acceptanceSchedule(r db.AcceptanceReport) (*time.Time, time.Time) {
	issued := *r.IssuedAt
	sent := int(r.RemindersSent)
	last := r.LastRemindedAt
	var next *time.Time
	if sent < len(r.ReminderDays) {
		at := issued.Add(time.Duration(r.ReminderDays[sent]) * acceptanceDay)
		if last != nil && at.Before(last.Add(acceptanceReminderGap)) {
			at = last.Add(acceptanceReminderGap)
		}
		next = &at
		// La derniere relance, si les suivantes partent a leur date.
		lastAt := issued.Add(time.Duration(r.ReminderDays[len(r.ReminderDays)-1]) * acceptanceDay)
		if lastAt.Before(at) {
			lastAt = at
		}
		last = &lastAt
	}
	tacit := *r.TacitDueAt
	if last != nil && tacit.Before(last.Add(acceptanceTacitGap)) {
		tacit = last.Add(acceptanceTacitGap)
	}
	return next, tacit
}

// Issue emet un brouillon : le contenu se fige avec son empreinte, le numero
// s'attribue, et les comptes du portail sont prevenus. A partir d'ici, il ne
// change plus.
func (s *AcceptanceService) Issue(ctx context.Context, id, actor uuid.UUID, access DocumentAccess) (AcceptanceReportDetail, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AcceptanceReportDetail{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := s.issueIn(ctx, s.q.WithTx(tx), id, actor, true); err != nil {
		return AcceptanceReportDetail{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		if isUniqueViolation(err) {
			return AcceptanceReportDetail{}, ErrAcceptancePending
		}
		return AcceptanceReportDetail{}, fmt.Errorf("validation de la transaction : %w", err)
	}

	return s.Get(ctx, id, access)
}

// issueIn emet un brouillon dans la transaction de l'appelant et rend le PV
// emis. announce : le client est prevenu par e-mail, ce qui exige un compte
// du portail, et l'envoi ouvre le compte des relances. Faux pour un PV dont
// l'exemplaire signe arrive avec l'emission : rien ne part, rien n'est
// inscrit, et la recette tacite n'a pas lieu d'etre.
func (s *AcceptanceService) issueIn(ctx context.Context, q *db.Queries, id, actor uuid.UUID, announce bool) (db.AcceptanceReport, error) {
	report, err := q.LockAcceptanceReport(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.AcceptanceReport{}, domain.ErrNotFound
		}
		return db.AcceptanceReport{}, fmt.Errorf("verrou du PV : %w", err)
	}
	if report.IssuedAt != nil {
		return db.AcceptanceReport{}, ErrAcceptanceIssued
	}

	about, err := q.GetAcceptanceReport(ctx, id)
	if err != nil {
		return db.AcceptanceReport{}, fmt.Errorf("lecture du PV : %w", err)
	}

	items, err := q.ListAcceptanceReportItems(ctx, id)
	if err != nil {
		return db.AcceptanceReport{}, fmt.Errorf("livrables du PV : %w", err)
	}
	if len(items) == 0 {
		return db.AcceptanceReport{}, domain.ErrValidation.WithDetails(map[string]any{"items": "Retenez au moins un livrable"})
	}

	var recipients []db.ListPortalRecipientsOfProjectRow
	if announce {
		recipients, err = q.ListPortalRecipientsOfProject(ctx, report.ProjectID)
		if err != nil {
			return db.AcceptanceReport{}, fmt.Errorf("comptes du portail : %w", err)
		}
		if len(recipients) == 0 {
			return db.AcceptanceReport{}, ErrNoPortalRecipient
		}
	}

	numero, err := q.NextAcceptanceReportNumero(ctx, report.ProjectID)
	if err != nil {
		return db.AcceptanceReport{}, fmt.Errorf("numero du PV : %w", err)
	}

	// A la microseconde, comme la base : la date du contenu et celle de la
	// colonne sont la meme.
	issuedAt := s.now().UTC().Truncate(time.Microsecond)
	tacitDue := issuedAt.Add(time.Duration(report.TacitAfterDays) * acceptanceDay)

	content := acceptanceContent{
		Type: "pv_recette", Format: 1, Numero: numero, Title: report.Title,
		Project:  contentRef{ID: report.ProjectID, Name: about.ProjectName},
		Client:   contentRef{ID: about.ClientID, Name: about.ClientName},
		IssuedAt: issuedAt.Format(time.RFC3339Nano),
		Terms: contentTerms{
			ReminderDays: report.ReminderDays, TacitAfterDays: report.TacitAfterDays,
			TacitDueAt: tacitDue.Format(time.RFC3339Nano), WarrantyMonths: report.WarrantyMonths,
		},
		Notes:        report.Notes,
		Deliverables: make([]contentDeliverable, 0, len(items)),
	}
	for _, it := range items {
		if it.CurrentVersionID == nil || *it.CurrentVersionID != it.DeliverableVersionID {
			return db.AcceptanceReport{}, ErrDeliverableChanged
		}
		d := contentDeliverable{
			ID: it.DeliverableID, Title: it.Title, Version: it.Numero, VersionID: it.DeliverableVersionID,
			SubmittedAt: it.SubmittedAt.UTC().Format(time.RFC3339Nano), URL: it.Url,
		}
		switch {
		case it.AttachmentStorageKey != nil:
			// Les versions de livrables n'ont pas d'empreinte : elle se
			// calcule ici, sur le fichier tel qu'il est sur le disque.
			sum, err := s.hashFile(*it.AttachmentStorageKey)
			if err != nil {
				return db.AcceptanceReport{}, err
			}
			d.File = &contentFile{Filename: textOf(it.AttachmentFilename), SizeBytes: sizeOf(it.AttachmentSizeBytes), Sha256: sum}
		case it.Url == "":
			return db.AcceptanceReport{}, domain.ErrConflict.WithMessage(
				fmt.Sprintf("Le fichier du livrable « %s » est introuvable : déposez une nouvelle version", it.Title))
		}
		content.Deliverables = append(content.Deliverables, d)
	}

	raw, err := content.encode()
	if err != nil {
		return db.AcceptanceReport{}, err
	}
	sum := sha256.Sum256(raw)

	n, err := q.IssueAcceptanceReport(ctx, db.IssueAcceptanceReportParams{
		ID: id, Numero: numero, Content: raw, ContentSha256: sum[:], IssuedAt: issuedAt, IssuedBy: &actor, TacitDueAt: tacitDue,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return db.AcceptanceReport{}, ErrAcceptancePending
		}
		return db.AcceptanceReport{}, fmt.Errorf("emission du PV : %w", err)
	}
	if n == 0 {
		return db.AcceptanceReport{}, ErrAcceptanceIssued
	}

	// Le rang 0 n'est inscrit que si l'e-mail part : la trace dit ce que le
	// client a recu, pas ce qu'il aurait pu recevoir.
	if announce && s.mailEnabled {
		emails := make([]string, 0, len(recipients))
		for _, rc := range recipients {
			msg, err := mailer.AcceptanceIssued(s.mailOf(rc.Email, rc.Firstname, about.ProjectName, report.Title, numero, id), tacitDue)
			if err != nil {
				return db.AcceptanceReport{}, err
			}
			if err := enqueue(ctx, q, msg); err != nil {
				return db.AcceptanceReport{}, err
			}
			emails = append(emails, rc.Email)
		}
		if err := q.InsertAcceptanceReminder(ctx, db.InsertAcceptanceReminderParams{
			ReportID: id, Rank: 0, SentAt: issuedAt, Recipients: emails, RecipientCount: int32(len(emails)),
		}); err != nil {
			return db.AcceptanceReport{}, fmt.Errorf("trace de l'envoi : %w", err)
		}
	}

	issued, err := q.LockAcceptanceReport(ctx, id)
	if err != nil {
		return db.AcceptanceReport{}, fmt.Errorf("relecture du PV : %w", err)
	}
	return issued, nil
}

func (s *AcceptanceService) mailOf(to, firstname, project, title string, numero int32, id uuid.UUID) mailer.AcceptanceMail {
	return mailer.AcceptanceMail{
		To: to, Firstname: firstname, ProjectName: project, Title: title, Numero: int(numero),
		URL: fmt.Sprintf("%s/client/recettes/%s", s.clientURL, id),
	}
}

// hashFile calcule l'empreinte d'un fichier depose.
func (s *AcceptanceService) hashFile(key string) (string, error) {
	f, err := s.files.Open(key)
	if err != nil {
		return "", fmt.Errorf("ouverture d'un fichier de livrable : %w", err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("lecture d'un fichier de livrable : %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func textOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func sizeOf(n *int64) int64 {
	if n == nil {
		return 0
	}
	return *n
}

// --- Contenu fige ---------------------------------------------------------------

// acceptanceContent est le contenu exact presente au client. Son encodage est
// deterministe (champs dans l'ordre de la structure, sans echappement HTML) ;
// les octets sont gardes tels quels, l'empreinte se reverifie sans
// reconstruire le JSON.
type acceptanceContent struct {
	Type         string               `json:"type"`
	Format       int                  `json:"format"`
	Numero       int32                `json:"numero"`
	Title        string               `json:"title"`
	Project      contentRef           `json:"project"`
	Client       contentRef           `json:"client"`
	IssuedAt     string               `json:"issued_at"`
	Deliverables []contentDeliverable `json:"deliverables"`
	Terms        contentTerms         `json:"terms"`
	Notes        string               `json:"notes"`
}

type contentRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type contentDeliverable struct {
	ID          uuid.UUID    `json:"id"`
	Title       string       `json:"title"`
	Version     int32        `json:"version"`
	VersionID   uuid.UUID    `json:"version_id"`
	SubmittedAt string       `json:"submitted_at"`
	File        *contentFile `json:"file,omitempty"`
	URL         string       `json:"url,omitempty"`
}

type contentFile struct {
	Filename  string `json:"filename"`
	SizeBytes int64  `json:"size_bytes"`
	Sha256    string `json:"sha256"`
}

type contentTerms struct {
	ReminderDays   []int32 `json:"reminder_days"`
	TacitAfterDays int32   `json:"tacit_after_days"`
	TacitDueAt     string  `json:"tacit_due_at"`
	WarrantyMonths int32   `json:"warranty_months"`
}

func (c acceptanceContent) encode() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(c); err != nil {
		return nil, fmt.Errorf("encodage du PV : %w", err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func decodeAcceptanceContent(raw []byte) (acceptanceContent, error) {
	var c acceptanceContent
	if err := json.Unmarshal(raw, &c); err != nil {
		return acceptanceContent{}, fmt.Errorf("lecture du contenu du PV : %w", err)
	}
	return c, nil
}

func (c acceptanceContent) items() []AcceptanceItem {
	out := make([]AcceptanceItem, 0, len(c.Deliverables))
	for _, d := range c.Deliverables {
		item := AcceptanceItem{
			Deliverable: DeliverableRef{ID: d.ID, Name: d.Title}, VersionID: d.VersionID, Version: d.Version, URL: d.URL,
		}
		if d.File != nil {
			item.Filename, item.SizeBytes, item.Sha256 = d.File.Filename, d.File.SizeBytes, d.File.Sha256
		}
		out = append(out, item)
	}
	return out
}

// itemDecisions pose sur les livrables d'un PV la decision du jour de leur
// version recettee.
func (s *AcceptanceService) itemDecisions(ctx context.Context, reportID uuid.UUID, items []AcceptanceItem) error {
	rows, err := s.q.ListAcceptanceItemDecisions(ctx, reportID)
	if err != nil {
		return fmt.Errorf("decisions des livrables du PV : %w", err)
	}
	decisions := make(map[uuid.UUID]string, len(rows))
	for _, row := range rows {
		decisions[row.DeliverableVersionID] = row.Decision
	}
	for i := range items {
		items[i].Decision = decisions[items[i].VersionID]
	}
	return nil
}

// acceptanceStatement compose la phrase que le client valide. Elle ne depend
// que du PV fige et du nom du client : la phrase affichee et celle qui
// s'ecrit dans l'accuse sont la meme.
func acceptanceStatement(outcome string, numero int32, title string, issuedAt time.Time, fingerprint, clientName string) string {
	d := issuedAt.In(zone.Location())
	date := fmt.Sprintf("%d %s %d", d.Day(), frenchMonths[d.Month()-1], d.Year())
	pv := fmt.Sprintf("le procès-verbal de recette n° %d « %s », émis le %s, d'empreinte SHA-256 %s", numero, title, date, fingerprint)

	switch outcome {
	case AcceptanceWithout:
		return fmt.Sprintf("J'accepte sans réserves la livraison décrite par %s, au nom de %s.", pv, clientName)
	case AcceptanceWith:
		return fmt.Sprintf("J'accepte la livraison décrite par %s, avec les réserves que j'indique, au nom de %s.", pv, clientName)
	default:
		return fmt.Sprintf("Je refuse la livraison décrite par %s, pour le motif que j'indique, au nom de %s.", pv, clientName)
	}
}

// --- Portail --------------------------------------------------------------------

// PortalAcceptanceStatements sont les phrases des trois reponses possibles.
type PortalAcceptanceStatements struct {
	Without string `json:"sans_reserves"`
	With    string `json:"avec_reserves"`
	Refused string `json:"refus"`
}

// PortalAcceptanceDecision est la reponse donnee, telle que le client la lit.
type PortalAcceptanceDecision struct {
	Outcome   string    `json:"outcome"`
	At        time.Time `json:"at"`
	ActorName string    `json:"actor_name"`
	Mine      bool      `json:"mine"`
	Reason    string    `json:"reason"`
}

// PortalAcceptanceReport est la page d'un PV sur le portail.
type PortalAcceptanceReport struct {
	ID         uuid.UUID        `json:"id"`
	Numero     int32            `json:"numero"`
	Title      string           `json:"title"`
	Notes      string           `json:"notes"`
	Status     string           `json:"status"`
	Outcome    *string          `json:"outcome"`
	Project    DeliverableRef   `json:"project"`
	ClientName string           `json:"client_name"`
	Items      []AcceptanceItem `json:"items"`
	Terms      AcceptanceTerms  `json:"terms"`
	IssuedAt   time.Time        `json:"issued_at"`
	Sha256     string           `json:"sha256"`
	// En attente : la date a partir de laquelle, sans reponse, la recette
	// sera reputee acceptee.
	TacitAt    *time.Time                  `json:"tacit_at"`
	Statements *PortalAcceptanceStatements `json:"statements"`

	Decision       *PortalAcceptanceDecision `json:"decision"`
	DecidedAt      *time.Time                `json:"decided_at"`
	WarrantyEndsOn *string                   `json:"warranty_ends_on"`
	ClosedAt       *time.Time                `json:"closed_at"`
	Reservations   []AcceptanceReservation   `json:"reservations"`
	// L'exemplaire signe hors plateforme en vigueur, s'il y en a un.
	SignedCopy *PortalSignedCopy `json:"signed_copy"`
}

// PortalAcceptanceSummary est un PV dans la fiche projet du portail.
type PortalAcceptanceSummary struct {
	ID               uuid.UUID  `json:"id"`
	Numero           *int32     `json:"numero"`
	Title            string     `json:"title"`
	Status           string     `json:"status"`
	Outcome          *string    `json:"outcome"`
	IssuedAt         *time.Time `json:"issued_at"`
	DecidedAt        *time.Time `json:"decided_at"`
	ReservationsOpen int        `json:"reservations_open"`
}

// portalProjectAcceptanceReports rend les PV emis d'un projet de l'appelant.
func portalProjectAcceptanceReports(ctx context.Context, q *db.Queries, projectID uuid.UUID) ([]PortalAcceptanceSummary, error) {
	rows, err := q.PortalListProjectAcceptanceReports(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("PV du projet : %w", err)
	}
	out := make([]PortalAcceptanceSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, PortalAcceptanceSummary{
			ID: r.ID, Numero: r.Numero, Title: r.Title, Status: acceptanceStatus(r.IssuedAt, r.Outcome, r.ClosedAt),
			Outcome: r.Outcome, IssuedAt: r.IssuedAt, DecidedAt: r.DecidedAt, ReservationsOpen: int(r.ReservationsOpen),
		})
	}
	return out, nil
}

// PortalGet rend la page d'un PV emis d'un projet de l'appelant.
func (s *AcceptanceService) PortalGet(ctx context.Context, userID, id uuid.UUID) (PortalAcceptanceReport, error) {
	row, err := s.q.PortalGetAcceptanceReport(ctx, db.PortalGetAcceptanceReportParams{UserID: userID, ReportID: id})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalAcceptanceReport{}, domain.ErrNotFound
		}
		return PortalAcceptanceReport{}, fmt.Errorf("lecture du PV : %w", err)
	}
	r := row.AcceptanceReport
	if r.IssuedAt == nil || r.Numero == nil {
		return PortalAcceptanceReport{}, domain.ErrNotFound
	}

	content, err := decodeAcceptanceContent(r.Content)
	if err != nil {
		return PortalAcceptanceReport{}, err
	}
	fingerprint := hex.EncodeToString(r.ContentSha256)

	out := PortalAcceptanceReport{
		ID: r.ID, Numero: *r.Numero, Title: r.Title, Notes: r.Notes,
		Status: acceptanceStatus(r.IssuedAt, r.Outcome, r.ClosedAt), Outcome: r.Outcome,
		Project: DeliverableRef{ID: r.ProjectID, Name: row.ProjectName}, ClientName: row.ClientName,
		Items: content.items(), Terms: termsOf(r), IssuedAt: *r.IssuedAt, Sha256: fingerprint,
		DecidedAt: r.DecidedAt, WarrantyEndsOn: formatDate(r.WarrantyEndsOn), ClosedAt: r.ClosedAt,
		Reservations: []AcceptanceReservation{},
	}
	if err := s.itemDecisions(ctx, r.ID, out.Items); err != nil {
		return PortalAcceptanceReport{}, err
	}

	if r.Outcome == nil {
		// Sans envoi d'e-mails, aucune relance ne part et la recette tacite
		// ne court pas : le portail n'annonce pas une date qui ne viendra pas.
		if s.mailEnabled {
			_, tacit := acceptanceSchedule(r)
			out.TacitAt = &tacit
		}
		out.Statements = &PortalAcceptanceStatements{
			Without: acceptanceStatement(AcceptanceWithout, *r.Numero, r.Title, *r.IssuedAt, fingerprint, row.ClientName),
			With:    acceptanceStatement(AcceptanceWith, *r.Numero, r.Title, *r.IssuedAt, fingerprint, row.ClientName),
			Refused: acceptanceStatement(AcceptanceRefused, *r.Numero, r.Title, *r.IssuedAt, fingerprint, row.ClientName),
		}
	}

	decision, err := s.q.GetAcceptanceDecision(ctx, &id)
	switch {
	case err == nil:
		out.Decision = &PortalAcceptanceDecision{
			Outcome: decision.Decision, At: decision.At, ActorName: decision.ActorName,
			Mine: decision.UserID != nil && *decision.UserID == userID, Reason: decisionReason(decision.Input),
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return PortalAcceptanceReport{}, fmt.Errorf("decision du client : %w", err)
	}

	reservations, err := s.q.ListAcceptanceReservations(ctx, id)
	if err != nil {
		return PortalAcceptanceReport{}, fmt.Errorf("reserves du PV : %w", err)
	}
	for _, rv := range reservations {
		out.Reservations = append(out.Reservations, reservationOf(rv, PortalTicketStatus))
	}

	copies, err := listSignedCopies(ctx, s.q, db.ListSignedCopiesParams{ReportID: &id})
	if err != nil {
		return PortalAcceptanceReport{}, err
	}
	out.SignedCopy = portalSignedCopyFor(copies, func(db.ListSignedCopiesRow) bool { return true })

	return out, nil
}

// ReservationInput est une reserve saisie par le client : un texte, et le
// livrable qu'elle vise, s'il le precise.
type ReservationInput struct {
	DeliverableID *uuid.UUID `json:"deliverable_id"`
	Description   string     `json:"description"`
}

// AcceptanceDecisionInput est la reponse du client a un PV.
type AcceptanceDecisionInput struct {
	UserID   uuid.UUID
	ReportID uuid.UUID
	Outcome  string
	// Avec reserves : au moins une. Refus : facultatives, ce sont les points
	// a reprendre.
	Reservations []ReservationInput
	// Motif d'un refus.
	Reason string
	// L'empreinte et la phrase que le portail a affichees : un ecart rend
	// 409, rien n'est enregistre.
	Sha256    string
	Statement string
	IP        string
	UserAgent string
}

// Decide enregistre la reponse du client : l'accuse, l'issue du PV, et un
// ticket par reserve, dans une seule transaction.
func (s *AcceptanceService) Decide(ctx context.Context, in AcceptanceDecisionInput) (PortalAcceptanceReport, error) {
	reservations, reason, err := validateDecision(in)
	if err != nil {
		return PortalAcceptanceReport{}, err
	}
	seen, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(in.Sha256)))
	if err != nil || len(seen) != sha256.Size {
		return PortalAcceptanceReport{}, domain.ErrValidation.WithDetails(map[string]any{"sha256": "Empreinte SHA-256 attendue, en hexadécimal"})
	}

	// Le PV doit etre visible de l'appelant : sinon 404, comme partout sur le
	// portail.
	row, err := s.q.PortalGetAcceptanceReport(ctx, db.PortalGetAcceptanceReportParams{UserID: in.UserID, ReportID: in.ReportID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalAcceptanceReport{}, domain.ErrNotFound
		}
		return PortalAcceptanceReport{}, fmt.Errorf("lecture du PV : %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PortalAcceptanceReport{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	report, err := q.LockAcceptanceReport(ctx, in.ReportID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalAcceptanceReport{}, domain.ErrNotFound
		}
		return PortalAcceptanceReport{}, fmt.Errorf("verrou du PV : %w", err)
	}
	if report.IssuedAt == nil || report.Numero == nil {
		return PortalAcceptanceReport{}, domain.ErrNotFound
	}
	if report.Outcome != nil {
		return PortalAcceptanceReport{}, ErrAcceptanceDecided
	}
	if !bytes.Equal(seen, report.ContentSha256) {
		return PortalAcceptanceReport{}, ErrDocumentVersionChanged
	}

	fingerprint := hex.EncodeToString(report.ContentSha256)
	statement := acceptanceStatement(in.Outcome, *report.Numero, report.Title, *report.IssuedAt, fingerprint, row.ClientName)
	if strings.TrimSpace(in.Statement) != statement {
		return PortalAcceptanceReport{}, ErrDocumentVersionChanged
	}

	content, err := decodeAcceptanceContent(report.Content)
	if err != nil {
		return PortalAcceptanceReport{}, err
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
			return PortalAcceptanceReport{}, domain.ErrValidation.WithDetails(map[string]any{
				"reservations": "Une réserve vise un livrable qui n'est pas dans ce PV",
			})
		}
	}

	who, err := q.GetAcknowledgingUser(ctx, in.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalAcceptanceReport{}, domain.ErrUnauthorized
		}
		return PortalAcceptanceReport{}, fmt.Errorf("lecture du compte : %w", err)
	}
	user, err := q.GetUserByID(ctx, in.UserID)
	if err != nil {
		return PortalAcceptanceReport{}, fmt.Errorf("lecture du compte : %w", err)
	}

	input, err := json.Marshal(map[string]any{"reservations": reservations, "reason": reason})
	if err != nil {
		return PortalAcceptanceReport{}, fmt.Errorf("encodage de la saisie : %w", err)
	}
	reportID, userID, clientID := in.ReportID, in.UserID, row.ClientID
	ack, err := q.InsertReportAcknowledgement(ctx, db.InsertReportAcknowledgementParams{
		ProjectID: report.ProjectID, AcceptanceReportID: &reportID, Decision: in.Outcome,
		ContentSha256: report.ContentSha256, Statement: statement, Input: input,
		UserID: &userID, ActorEmail: who.Email, ActorName: who.Name, ClientID: &clientID, ClientName: row.ClientName,
		Ip: truncate(in.IP, 64), UserAgent: truncate(in.UserAgent, 300),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalAcceptanceReport{}, ErrAcceptanceDecided
		}
		return PortalAcceptanceReport{}, fmt.Errorf("enregistrement de la decision : %w", err)
	}

	// Chaque reserve, ou chaque point du refus, devient un ticket anomalie,
	// visible du client et ouvert a son nom.
	if err := s.openReservations(ctx, q, report, in.Outcome, reservations, titles, CreateTicketInput{
		CreatedBy: &userID, FromPortal: true, AuthorName: user.Firstname,
	}); err != nil {
		return PortalAcceptanceReport{}, err
	}

	if err := s.notify(ctx, q, report, row.ProjectName, NotifyAcceptanceDecided, in.UserID, map[string]any{"outcome": in.Outcome}); err != nil {
		return PortalAcceptanceReport{}, err
	}
	if err := s.traceValidatedDeliverables(ctx, q, report); err != nil {
		return PortalAcceptanceReport{}, err
	}

	if s.mailEnabled {
		msg, err := mailer.AcceptanceReceipt(
			s.mailOf(who.Email, user.Firstname, row.ProjectName, report.Title, *report.Numero, reportID),
			in.Outcome, fingerprint, ack.At)
		if err != nil {
			return PortalAcceptanceReport{}, err
		}
		if err := enqueue(ctx, q, msg); err != nil {
			return PortalAcceptanceReport{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return PortalAcceptanceReport{}, fmt.Errorf("validation de la transaction : %w", err)
	}

	return s.PortalGet(ctx, in.UserID, in.ReportID)
}

// openReservations ouvre un ticket anomalie par reserve, ou par point d'un
// refus, et l'inscrit sur le PV. author porte qui ouvre le ticket : le client
// depuis le portail, ou l'admin d'apres un exemplaire signe.
func (s *AcceptanceService) openReservations(
	ctx context.Context, q *db.Queries, report db.AcceptanceReport, outcome string,
	reservations []ReservationInput, titles map[uuid.UUID]string, author CreateTicketInput,
) error {
	prefix := "Réserve"
	if outcome == AcceptanceRefused {
		prefix = "Refus"
	}
	for _, rv := range reservations {
		description := rv.Description
		if rv.DeliverableID != nil {
			description = fmt.Sprintf("%s\n\nLivrable : %s", description, titles[*rv.DeliverableID])
		}
		subject := fmt.Sprintf("%s, PV n° %d : %s", prefix, *report.Numero, truncateRunes(firstLine(rv.Description), 80))
		in := author
		in.ProjectID, in.Subject, in.Description = report.ProjectID, subject, description
		in.Tracker, in.Priority = "anomalie", "normal"
		ticket, err := s.tickets.createIn(ctx, q, in, subject)
		if err != nil {
			return err
		}
		ticketID := ticket.ID
		if _, err := q.InsertAcceptanceReservation(ctx, db.InsertAcceptanceReservationParams{
			ReportID: report.ID, DeliverableID: rv.DeliverableID, Description: rv.Description, TicketID: &ticketID,
		}); err != nil {
			return fmt.Errorf("enregistrement d'une reserve : %w", err)
		}
	}
	return nil
}

// validateDecision verifie la saisie du client et rend les reserves et le
// motif nettoyes.
func validateDecision(in AcceptanceDecisionInput) ([]ReservationInput, string, error) {
	switch in.Outcome {
	case AcceptanceWithout, AcceptanceWith, AcceptanceRefused:
	default:
		return nil, "", domain.ErrValidation.WithDetails(map[string]any{"outcome": "Valeur attendue : sans_reserves, avec_reserves ou refus"})
	}

	reservations := make([]ReservationInput, 0, len(in.Reservations))
	for _, rv := range in.Reservations {
		text := strings.TrimSpace(rv.Description)
		if text == "" {
			continue
		}
		if len([]rune(text)) > maxAcceptanceReservation {
			return nil, "", domain.ErrValidation.WithDetails(map[string]any{
				"reservations": fmt.Sprintf("Une réserve ne dépasse pas %d caractères", maxAcceptanceReservation),
			})
		}
		reservations = append(reservations, ReservationInput{DeliverableID: rv.DeliverableID, Description: text})
	}
	if len(reservations) > maxAcceptanceReasons {
		return nil, "", domain.ErrValidation.WithDetails(map[string]any{
			"reservations": fmt.Sprintf("Au plus %d réserves", maxAcceptanceReasons),
		})
	}

	reason := strings.TrimSpace(in.Reason)
	switch in.Outcome {
	case AcceptanceWithout:
		if len(reservations) > 0 {
			return nil, "", domain.ErrValidation.WithDetails(map[string]any{"reservations": "Une acceptation sans réserves n'en porte aucune"})
		}
		reason = ""
	case AcceptanceWith:
		if len(reservations) == 0 {
			return nil, "", domain.ErrValidation.WithDetails(map[string]any{"reservations": "Indiquez au moins une réserve"})
		}
		reason = ""
	case AcceptanceRefused:
		if reason == "" {
			return nil, "", domain.ErrValidation.WithDetails(map[string]any{"reason": "Indiquez le motif du refus"})
		}
		if len([]rune(reason)) > maxAcceptanceReservation {
			return nil, "", domain.ErrValidation.WithDetails(map[string]any{
				"reason": fmt.Sprintf("Le motif ne dépasse pas %d caractères", maxAcceptanceReservation),
			})
		}
	}

	return reservations, reason, nil
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

// notify previent l'equipe d'une issue. actor : nul pour la tache de fond.
func (s *AcceptanceService) notify(
	ctx context.Context, q *db.Queries, r db.AcceptanceReport, projectName, kind string, actor uuid.UUID, extra map[string]any,
) error {
	recipients, err := q.ListAcceptanceNotificationRecipients(ctx, r.ID)
	if err != nil {
		return fmt.Errorf("recherche des destinataires : %w", err)
	}
	payload := map[string]any{"title": r.Title, "project": projectName, "report_id": r.ID}
	if r.Numero != nil {
		payload["numero"] = *r.Numero
	}
	for k, v := range extra {
		payload[k] = v
	}
	projectID := r.ProjectID
	return deliver(ctx, q, s.bus, notice{
		Kind: kind, ActorID: actor, Payload: payload, ProjectID: &projectID, Recipients: recipients,
	})
}

// traceValidatedDeliverables laisse, pour chaque livrable que la cloture du PV
// vient de valider, la meme trace qu'une validation par le client :
// notification a l'equipe, evenement du projet, journal d'audit. La decision
// elle-meme est posee en base par declencheur (000069), quel que soit le
// chemin de la cloture.
//
// Appelee une fois par cloture : a la reponse sans reserves, a la recette
// tacite, ou a l'annonce de la cloture par la levee de la derniere reserve.
// Ces trois chemins s'excluent : les deux premiers marquent la cloture comme
// annoncee.
func (s *AcceptanceService) traceValidatedDeliverables(ctx context.Context, q *db.Queries, r db.AcceptanceReport) error {
	rows, err := q.ListDeliverablesValidatedByReport(ctx, r.ID)
	if err != nil {
		return fmt.Errorf("livrables valides par le PV : %w", err)
	}
	var numero int32
	if r.Numero != nil {
		numero = *r.Numero
	}

	for _, v := range rows {
		actor := uuid.Nil
		if v.DecidedBy != nil {
			actor = *v.DecidedBy
		}
		recipients, err := q.ListDeliverableNotificationRecipients(ctx, db.ListDeliverableNotificationRecipientsParams{
			DeliverableID: v.DeliverableID, ActorID: actor,
		})
		if err != nil {
			return fmt.Errorf("recherche des destinataires : %w", err)
		}
		projectID, deliverableID := v.ProjectID, v.DeliverableID
		if err := deliver(ctx, q, s.bus, notice{
			Kind: NotifyDeliverableValidated, ActorID: actor,
			Payload: map[string]any{
				"title": v.Title, "project": v.ProjectName, "version": v.Numero,
				"report_id": r.ID, "report_numero": numero,
			},
			ProjectID: &projectID, DeliverableID: &deliverableID, Recipients: recipients,
		}); err != nil {
			return err
		}

		if err := recordProjectEvent(ctx, q, v.ProjectID, InteractionDeliverableValidated, v.DecidedBy, map[string]any{
			"title": v.Title, "version": v.Numero, "report_numero": numero,
		}); err != nil {
			return err
		}

		details, err := json.Marshal(map[string]any{
			"decision": "valide", "version": v.Numero, "decided_at": v.DecidedAt,
			"report_id": r.ID, "report_numero": numero,
		})
		if err != nil {
			return fmt.Errorf("details de l'audit : %w", err)
		}
		if err := q.InsertAudit(ctx, db.InsertAuditParams{
			ActorID: v.DecidedBy, ActorEmail: v.DeciderEmail, Action: "acceptance.deliverable_validated",
			TargetType: "deliverable", TargetID: v.DeliverableID.String(), Details: details,
		}); err != nil {
			return fmt.Errorf("audit : %w", err)
		}
	}
	return nil
}

// --- Tache de fond ------------------------------------------------------------

// AcceptanceTick compte ce qu'un passage de la tache a fait.
type AcceptanceTick struct {
	Reminders int
	Tacit     int
	Closures  int
}

// Tick fait passer la recette : relances dues, PV reputes acceptes, clotures
// a annoncer. Chaque PV se traite dans sa transaction, verrouille sans
// attendre : deux instances ne se genent pas.
func (s *AcceptanceService) Tick(ctx context.Context) (AcceptanceTick, error) {
	var out AcceptanceTick
	now := s.now()

	due, err := s.q.ListDueAcceptanceReports(ctx, now)
	if err != nil {
		return out, fmt.Errorf("PV a traiter : %w", err)
	}
	for _, id := range due {
		reminded, tacit, err := s.advance(ctx, id, now)
		if err != nil {
			return out, err
		}
		if reminded {
			out.Reminders++
		}
		if tacit {
			out.Tacit++
		}
	}

	closures, err := s.q.ListUnannouncedAcceptanceClosures(ctx)
	if err != nil {
		return out, fmt.Errorf("clotures a annoncer : %w", err)
	}
	for _, id := range closures {
		done, err := s.announceClosure(ctx, id)
		if err != nil {
			return out, err
		}
		if done {
			out.Closures++
		}
	}

	return out, nil
}

// RunAcceptance est le passage de la tache de fond, sous la forme qu'attend
// son lanceur.
func (s *AcceptanceService) RunAcceptance(ctx context.Context) (reminders, tacit, closures int, err error) {
	out, err := s.Tick(ctx)
	return out.Reminders, out.Tacit, out.Closures, err
}

// advance envoie la relance due d'un PV, ou le declare repute accepte.
func (s *AcceptanceService) advance(ctx context.Context, id uuid.UUID, now time.Time) (reminded, tacit bool, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, false, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	r, err := q.LockPendingAcceptanceReport(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, false, nil
		}
		return false, false, fmt.Errorf("verrou du PV : %w", err)
	}
	if r.IssuedAt == nil || r.Numero == nil || r.TacitDueAt == nil {
		return false, false, nil
	}
	about, err := q.GetAcceptanceReport(ctx, id)
	if err != nil {
		return false, false, fmt.Errorf("lecture du PV : %w", err)
	}

	if int(r.RemindersSent) < len(r.ReminderDays) {
		sent, err := s.remind(ctx, q, r, about.ProjectName, now)
		if err != nil || !sent {
			return false, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return false, false, fmt.Errorf("validation de la transaction : %w", err)
		}
		return true, false, nil
	}

	// Toutes les relances sont parties : la recette tacite tombe a la date
	// seuil, au plus tot 48 h apres la derniere.
	threshold := *r.TacitDueAt
	if r.LastRemindedAt != nil && threshold.Before(r.LastRemindedAt.Add(acceptanceTacitGap)) {
		threshold = r.LastRemindedAt.Add(acceptanceTacitGap)
	}
	if now.Before(threshold) {
		return false, false, nil
	}
	n, err := q.MarkAcceptanceReportTacit(ctx, db.MarkAcceptanceReportTacitParams{ID: id, DecidedAt: threshold})
	if err != nil {
		return false, false, fmt.Errorf("recette tacite : %w", err)
	}
	if n == 0 {
		return false, false, nil
	}
	decided, err := q.GetAcceptanceReport(ctx, id)
	if err != nil {
		return false, false, fmt.Errorf("lecture du PV : %w", err)
	}

	if err := s.notify(ctx, q, decided.AcceptanceReport, about.ProjectName, NotifyAcceptanceTacit, uuid.Nil, nil); err != nil {
		return false, false, err
	}
	if err := s.traceValidatedDeliverables(ctx, q, decided.AcceptanceReport); err != nil {
		return false, false, err
	}
	if err := s.mailPortal(ctx, q, r.ProjectID, func(email, firstname string) (mailer.Message, error) {
		return mailer.AcceptanceTacit(s.mailOf(email, firstname, about.ProjectName, r.Title, *r.Numero, id),
			threshold, decided.AcceptanceReport.WarrantyEndsOn)
	}); err != nil {
		return false, false, err
	}

	details, err := json.Marshal(map[string]any{
		"project_id": r.ProjectID, "numero": *r.Numero, "decided_at": threshold, "reminders_sent": r.RemindersSent,
	})
	if err != nil {
		return false, false, fmt.Errorf("details de l'audit : %w", err)
	}
	if err := q.InsertAudit(ctx, db.InsertAuditParams{
		Action: "acceptance.tacit", TargetType: "acceptance_report", TargetID: id.String(), Details: details,
	}); err != nil {
		return false, false, fmt.Errorf("audit : %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return false, false, fmt.Errorf("validation de la transaction : %w", err)
	}
	return false, true, nil
}

// remind envoie la relance suivante d'un PV, si elle est due. Sans envoi
// possible (pas d'e-mail configure, aucun compte du portail), elle n'est pas
// inscrite : la recette tacite ne court pas sur un client qui n'a rien recu.
func (s *AcceptanceService) remind(ctx context.Context, q *db.Queries, r db.AcceptanceReport, projectName string, now time.Time) (bool, error) {
	sent := int(r.RemindersSent)
	at := r.IssuedAt.Add(time.Duration(r.ReminderDays[sent]) * acceptanceDay)
	if r.LastRemindedAt != nil && at.Before(r.LastRemindedAt.Add(acceptanceReminderGap)) {
		at = r.LastRemindedAt.Add(acceptanceReminderGap)
	}
	if now.Before(at) || !s.mailEnabled {
		return false, nil
	}
	recipients, err := q.ListPortalRecipientsOfProject(ctx, r.ProjectID)
	if err != nil {
		return false, fmt.Errorf("comptes du portail : %w", err)
	}
	if len(recipients) == 0 {
		return false, nil
	}

	rank := sent + 1
	sentAt := now.UTC().Truncate(time.Microsecond)
	next := r
	next.RemindersSent, next.LastRemindedAt = int32(rank), &sentAt
	_, tacitAt := acceptanceSchedule(next)

	emails := make([]string, 0, len(recipients))
	for _, rc := range recipients {
		msg, err := mailer.AcceptanceReminder(s.mailOf(rc.Email, rc.Firstname, projectName, r.Title, *r.Numero, r.ID), rank, tacitAt)
		if err != nil {
			return false, err
		}
		if err := enqueue(ctx, q, msg); err != nil {
			return false, err
		}
		emails = append(emails, rc.Email)
	}
	if err := q.InsertAcceptanceReminder(ctx, db.InsertAcceptanceReminderParams{
		ReportID: r.ID, Rank: int32(rank), SentAt: sentAt, Recipients: emails, RecipientCount: int32(len(emails)),
	}); err != nil {
		return false, fmt.Errorf("trace de la relance : %w", err)
	}
	if err := q.MarkAcceptanceReminderSent(ctx, db.MarkAcceptanceReminderSentParams{ID: r.ID, Rank: int32(rank), SentAt: sentAt}); err != nil {
		return false, fmt.Errorf("compte des relances : %w", err)
	}
	return true, nil
}

// mailPortal envoie un e-mail a chaque compte du portail d'un projet.
func (s *AcceptanceService) mailPortal(
	ctx context.Context, q *db.Queries, projectID uuid.UUID, compose func(email, firstname string) (mailer.Message, error),
) error {
	if !s.mailEnabled {
		return nil
	}
	recipients, err := q.ListPortalRecipientsOfProject(ctx, projectID)
	if err != nil {
		return fmt.Errorf("comptes du portail : %w", err)
	}
	for _, rc := range recipients {
		msg, err := compose(rc.Email, rc.Firstname)
		if err != nil {
			return err
		}
		if err := enqueue(ctx, q, msg); err != nil {
			return err
		}
	}
	return nil
}

// announceClosure previent l'equipe et le client qu'un PV avec reserves est
// clos : la levee de la derniere reserve l'a ferme, par declencheur.
func (s *AcceptanceService) announceClosure(ctx context.Context, id uuid.UUID) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	r, err := q.LockUnannouncedAcceptanceClosure(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("verrou du PV : %w", err)
	}
	about, err := q.GetAcceptanceReport(ctx, id)
	if err != nil {
		return false, fmt.Errorf("lecture du PV : %w", err)
	}

	if err := s.notify(ctx, q, r, about.ProjectName, NotifyAcceptanceClosed, uuid.Nil, nil); err != nil {
		return false, err
	}
	if err := s.traceValidatedDeliverables(ctx, q, r); err != nil {
		return false, err
	}
	if r.Numero != nil {
		if err := s.mailPortal(ctx, q, r.ProjectID, func(email, firstname string) (mailer.Message, error) {
			return mailer.AcceptanceClosed(s.mailOf(email, firstname, about.ProjectName, r.Title, *r.Numero, id))
		}); err != nil {
			return false, err
		}
	}
	if err := q.MarkAcceptanceClosureNotified(ctx, id); err != nil {
		return false, fmt.Errorf("annonce de la cloture : %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("validation de la transaction : %w", err)
	}
	return true, nil
}
