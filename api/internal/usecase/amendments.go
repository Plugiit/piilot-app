package usecase

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/plugiit/piilot-app/api/internal/domain"
	mailer "github.com/plugiit/piilot-app/api/internal/mail"
	"github.com/plugiit/piilot-app/api/internal/repository/db"
	"github.com/plugiit/piilot-app/api/internal/zone"
)

// Avenants : une evolution chiffree, partie d'un ticket, que le client accepte
// ou refuse sur le portail, et que l'admin reporte ensuite sur le projet.
// Conception : docs/documents-de-projet.md, § 1.4.

// Reponses du client a un avenant.
const (
	AmendmentAccepted = "accepte"
	AmendmentRefused  = "refuse"
)

// Etats d'un avenant, tels que les ecrans les affichent.
const (
	AmendmentStatusDraft     = "brouillon"
	AmendmentStatusPending   = "en_attente"
	AmendmentStatusAccepted  = "accepte"
	AmendmentStatusRefused   = "refuse"
	AmendmentStatusWithdrawn = "retire"
)

const (
	maxAmendmentScope  = 5000
	maxAmendmentReason = 2000
	maxAmendmentHours  = 99999
	maxAmendmentDelay  = 3650
	maxAmendmentCents  = 10_000_000_000
)

// ErrTicketNotEvolution : un avenant ne part que d'une demande d'evolution.
var ErrTicketNotEvolution = &domain.Error{
	Status: http.StatusConflict, Code: "TICKET_NOT_EVOLUTION",
	Message: "Un avenant part d'un ticket « évolution » : reclassez la demande avant de le rédiger",
}

// ErrAmendmentIssued : le geste n'a de sens que sur un brouillon.
var ErrAmendmentIssued = &domain.Error{
	Status: http.StatusConflict, Code: "AMENDMENT_ISSUED",
	Message: "Cet avenant est émis : il ne se modifie plus",
}

// ErrAmendmentNotPending : retrait ou reponse sur un avenant qui n'attend plus.
var ErrAmendmentNotPending = &domain.Error{
	Status: http.StatusConflict, Code: "AMENDMENT_NOT_PENDING",
	Message: "Cet avenant n'attend plus de réponse",
}

// ErrAmendmentNotApplicable : on ne reporte qu'un avenant accepte, une fois.
var ErrAmendmentNotApplicable = &domain.Error{
	Status: http.StatusConflict, Code: "AMENDMENT_NOT_APPLICABLE",
	Message: "Seul un avenant accepté, pas encore reporté, se reporte sur le projet",
}

// amendmentStatus deduit l'etat d'un avenant.
func amendmentStatus(issuedAt *time.Time, outcome *string, withdrawnAt *time.Time) string {
	switch {
	case issuedAt == nil:
		return AmendmentStatusDraft
	case withdrawnAt != nil:
		return AmendmentStatusWithdrawn
	case outcome == nil:
		return AmendmentStatusPending
	case *outcome == AmendmentAccepted:
		return AmendmentStatusAccepted
	default:
		return AmendmentStatusRefused
	}
}

// formatEuros ecrit un montant en centimes : « 1 250,00 € HT ». Des espaces
// simples, pas d'insecables : la phrase revient du portail telle quelle.
func formatEuros(cents int64) string {
	euros, rest := cents/100, cents%100
	digits := strconv.FormatInt(euros, 10)
	var b strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return fmt.Sprintf("%s,%02d € HT", b.String(), rest)
}

// AmendmentTicket est le ticket d'ou part un avenant.
type AmendmentTicket struct {
	ID      uuid.UUID `json:"id"`
	Numero  int64     `json:"numero"`
	Subject string    `json:"subject"`
}

// AmendmentSummary est un avenant dans une liste. Le montant est nul sans
// budgets.read.
type AmendmentSummary struct {
	ID          uuid.UUID        `json:"id"`
	Numero      *int32           `json:"numero"`
	Title       string           `json:"title"`
	Status      string           `json:"status"`
	AmountCents *int64           `json:"amount_cents"`
	IssuedAt    *time.Time       `json:"issued_at"`
	DecidedAt   *time.Time       `json:"decided_at"`
	AppliedAt   *time.Time       `json:"applied_at"`
	Ticket      *AmendmentTicket `json:"ticket"`
	CreatedAt   time.Time        `json:"created_at"`
}

// AmendmentDecision est la reponse du client, telle que l'agence la lit.
type AmendmentDecision struct {
	Decision   string    `json:"decision"`
	At         time.Time `json:"at"`
	ActorName  string    `json:"actor_name"`
	ActorEmail string    `json:"actor_email"`
	// Vide sans budgets.read : la phrase porte le montant.
	Statement string `json:"statement"`
	Sha256    string `json:"sha256"`
	Reason    string `json:"reason"`
	// Vides sans documents.manage.
	IP        string `json:"ip"`
	UserAgent string `json:"user_agent"`
}

// AmendmentApplyPreview dit ce que le report ferait au projet : « +12 h
// vendues, echeance au 14 mars ». Nul sans budgets.read.
type AmendmentApplyPreview struct {
	HoursSoldBefore float64 `json:"hours_sold_before"`
	HoursSoldAfter  float64 `json:"hours_sold_after"`
	DueOnBefore     *string `json:"due_on_before"`
	DueOnAfter      *string `json:"due_on_after"`
}

// AmendmentDetail est l'ecran d'un avenant, cote agence.
type AmendmentDetail struct {
	ID         uuid.UUID       `json:"id"`
	Numero     *int32          `json:"numero"`
	Title      string          `json:"title"`
	Scope      string          `json:"scope"`
	Status     string          `json:"status"`
	Project    DeliverableRef  `json:"project"`
	Client     DeliverableRef  `json:"client"`
	IsInternal bool            `json:"is_internal"`
	Ticket     AmendmentTicket `json:"ticket"`
	// Donnees de budget : nulles sans budgets.read.
	AmountCents *int64   `json:"amount_cents"`
	HoursAdded  *float64 `json:"hours_added"`
	// Le montant et les heures sont caches a l'appelant.
	BudgetHidden bool                   `json:"budget_hidden"`
	DelayDays    int                    `json:"delay_days"`
	Sha256       string                 `json:"sha256"`
	IssuedAt     *time.Time             `json:"issued_at"`
	WithdrawnAt  *time.Time             `json:"withdrawn_at"`
	DecidedAt    *time.Time             `json:"decided_at"`
	AppliedAt    *time.Time             `json:"applied_at"`
	Decision     *AmendmentDecision     `json:"decision"`
	Apply        *AmendmentApplyPreview `json:"apply"`
	// Comptes du portail actifs du client.
	PortalRecipients int        `json:"portal_recipients"`
	ReplacesID       *uuid.UUID `json:"replaces_id"`
	CreatedAt        time.Time  `json:"created_at"`
	// Exemplaires signes hors plateforme, remplaces compris.
	SignedCopies []SignedCopy `json:"signed_copies"`
}

// AmendmentService sert les avenants, cote agence et cote portail.
type AmendmentService struct {
	pool *pgxpool.Pool
	q    *db.Queries
	bus  Bus

	clientURL   string
	mailEnabled bool
	now         func() time.Time
}

// NewAmendmentService construit le service.
func NewAmendmentService(pool *pgxpool.Pool, bus Bus) *AmendmentService {
	return &AmendmentService{pool: pool, q: db.New(pool), bus: bus, now: time.Now}
}

// SetMail active les e-mails au client. clientURL : l'adresse du portail.
func (s *AmendmentService) SetMail(clientURL string, enabled bool) {
	s.clientURL = strings.TrimRight(clientURL, "/")
	s.mailEnabled = enabled
}

func (s *AmendmentService) portalURL(id uuid.UUID) string {
	return fmt.Sprintf("%s/client/avenants/%s", s.clientURL, id)
}

// hideAmount retire le montant pour qui n'a pas budgets.read.
func hideAmount(amount *int64, access DocumentAccess) *int64 {
	if !access.Commercial {
		return nil
	}
	return amount
}

// projectAmendments rend les vingt derniers avenants d'un projet, montant
// retire sans budgets.read.
func projectAmendments(ctx context.Context, q *db.Queries, projectID uuid.UUID, access DocumentAccess) ([]AmendmentSummary, error) {
	rows, err := q.ListProjectAmendments(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("liste des avenants : %w", err)
	}
	out := make([]AmendmentSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, AmendmentSummary{
			ID: r.ID, Numero: r.Numero, Title: r.Title,
			Status:      amendmentStatus(r.IssuedAt, r.Outcome, r.WithdrawnAt),
			AmountCents: hideAmount(r.AmountCents, access), IssuedAt: r.IssuedAt, DecidedAt: r.DecidedAt,
			AppliedAt: r.AppliedAt, Ticket: &AmendmentTicket{ID: r.TicketID, Numero: r.TicketNumero}, CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}

// ticketAmendments rend les avenants partis d'un ticket. Le montant est la :
// l'appelant le retire sans budgets.read.
func ticketAmendments(ctx context.Context, q *db.Queries, ticketID uuid.UUID) ([]AmendmentSummary, error) {
	rows, err := q.ListTicketAmendments(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("avenants du ticket : %w", err)
	}
	out := make([]AmendmentSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, AmendmentSummary{
			ID: r.ID, Numero: r.Numero, Title: r.Title,
			Status:      amendmentStatus(r.IssuedAt, r.Outcome, r.WithdrawnAt),
			AmountCents: r.AmountCents, IssuedAt: r.IssuedAt, DecidedAt: r.DecidedAt, AppliedAt: r.AppliedAt,
			CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}

// CreateFromTicket ouvre un brouillon d'avenant sur un ticket d'evolution. Le
// titre et le perimetre reprennent la demande ; un avenant retire ou refuse
// du meme ticket est remplace.
func (s *AmendmentService) CreateFromTicket(ctx context.Context, ticketID, actor uuid.UUID, access DocumentAccess) (AmendmentDetail, error) {
	ticket, err := s.q.GetTicketForAmendment(ctx, ticketID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AmendmentDetail{}, domain.ErrNotFound
		}
		return AmendmentDetail{}, fmt.Errorf("lecture du ticket : %w", err)
	}
	if ticket.Tracker != "evolution" {
		return AmendmentDetail{}, ErrTicketNotEvolution
	}

	// La demande du client se reprend telle quelle. Un ticket que l'equipe a
	// ouvert pour elle-meme reste interne : ni son sujet ni sa description ne
	// partent au client par un brouillon relu trop vite.
	title, scope := "Nouvel avenant", ""
	if ticket.ClientVisible {
		title = truncateRunes(strings.TrimSpace(ticket.Subject), maxDocumentTitle)
		scope = truncateRunes(strings.TrimSpace(ticket.Description), maxAmendmentScope)
	}

	var replaces *uuid.UUID
	if id, err := s.q.LastReplaceableAmendment(ctx, ticketID); err == nil {
		replaces = &id
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return AmendmentDetail{}, fmt.Errorf("lecture des avenants du ticket : %w", err)
	}

	id, err := s.q.CreateAmendment(ctx, db.CreateAmendmentParams{
		ProjectID: ticket.ProjectID, TicketID: ticketID, Title: title, Scope: scope, ReplacesID: replaces, CreatedBy: &actor,
	})
	if err != nil {
		return AmendmentDetail{}, fmt.Errorf("creation de l'avenant : %w", err)
	}
	return s.Get(ctx, id, access)
}

// Get rend l'ecran d'un avenant. Sans budgets.read, montant et heures sont
// retires de la reponse, jamais seulement masques a l'ecran.
func (s *AmendmentService) Get(ctx context.Context, id uuid.UUID, access DocumentAccess) (AmendmentDetail, error) {
	row, err := s.q.GetAmendment(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AmendmentDetail{}, domain.ErrNotFound
		}
		return AmendmentDetail{}, fmt.Errorf("lecture de l'avenant : %w", err)
	}
	m := row.ProjectAmendment

	out := AmendmentDetail{
		ID: m.ID, Numero: m.Numero, Title: m.Title, Scope: m.Scope,
		Status:     amendmentStatus(m.IssuedAt, m.Outcome, m.WithdrawnAt),
		Project:    DeliverableRef{ID: m.ProjectID, Name: row.ProjectName},
		Client:     DeliverableRef{ID: row.ClientID, Name: row.ClientName},
		IsInternal: row.IsInternal,
		Ticket:     AmendmentTicket{ID: m.TicketID, Numero: row.TicketNumero, Subject: row.TicketSubject},
		DelayDays:  int(m.DelayDays), Sha256: hex.EncodeToString(m.ContentSha256),
		IssuedAt: m.IssuedAt, WithdrawnAt: m.WithdrawnAt, DecidedAt: m.DecidedAt, AppliedAt: m.AppliedAt,
		ReplacesID: m.ReplacesID, CreatedAt: m.CreatedAt, BudgetHidden: !access.Commercial,
	}
	if access.Commercial {
		out.AmountCents, out.HoursAdded = m.AmountCents, m.HoursAdded
		if m.Outcome != nil && *m.Outcome == AmendmentAccepted && m.AppliedAt == nil {
			preview := AmendmentApplyPreview{
				HoursSoldBefore: row.HoursSold, HoursSoldAfter: row.HoursSold, DueOnBefore: formatDate(row.DueOn),
			}
			if m.HoursAdded != nil {
				preview.HoursSoldAfter = math.Round((row.HoursSold+*m.HoursAdded)*100) / 100
			}
			if row.DueOn != nil {
				after := row.DueOn.AddDate(0, 0, int(m.DelayDays))
				preview.DueOnAfter = formatDate(&after)
			}
			out.Apply = &preview
		}
	}

	recipients, err := s.q.ListPortalRecipientsOfProject(ctx, m.ProjectID)
	if err != nil {
		return AmendmentDetail{}, fmt.Errorf("comptes du portail : %w", err)
	}
	out.PortalRecipients = len(recipients)

	decision, err := s.q.GetAmendmentDecision(ctx, &id)
	switch {
	case err == nil:
		d := AmendmentDecision{
			Decision: decision.Decision, At: decision.At, ActorName: decision.ActorName, ActorEmail: decision.ActorEmail,
			Sha256: hex.EncodeToString(decision.ContentSha256), Reason: decisionReason(decision.Input),
		}
		if access.Commercial {
			d.Statement = decision.Statement
		}
		if access.Evidence {
			d.IP, d.UserAgent = decision.Ip, decision.UserAgent
		}
		out.Decision = &d
	case !errors.Is(err, pgx.ErrNoRows):
		return AmendmentDetail{}, fmt.Errorf("reponse du client : %w", err)
	}

	copies, err := listSignedCopies(ctx, s.q, db.ListSignedCopiesParams{AmendmentID: &id})
	if err != nil {
		return AmendmentDetail{}, err
	}
	out.SignedCopies = signedCopiesFor(copies, !access.Commercial, func(db.ListSignedCopiesRow) bool { return true })

	return out, nil
}

// UpdateAmendmentInput : ce qui change sur un brouillon ; un champ absent
// garde sa valeur. HoursAdded a zero retire les heures.
type UpdateAmendmentInput struct {
	Title       *string
	Scope       *string
	AmountCents *int64
	HoursAdded  *float64
	DelayDays   *int
}

// Update modifie un brouillon. Le montant et les heures demandent
// budgets.read.
func (s *AmendmentService) Update(ctx context.Context, id uuid.UUID, in UpdateAmendmentInput, access DocumentAccess) (AmendmentDetail, error) {
	if (in.AmountCents != nil || in.HoursAdded != nil) && !access.Commercial {
		return AmendmentDetail{}, domain.ErrForbidden.WithMessage("Le montant et les heures d'un avenant demandent la permission budgets.read")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AmendmentDetail{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	m, err := q.LockAmendment(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AmendmentDetail{}, domain.ErrNotFound
		}
		return AmendmentDetail{}, fmt.Errorf("verrou de l'avenant : %w", err)
	}
	if m.IssuedAt != nil {
		return AmendmentDetail{}, ErrAmendmentIssued
	}

	title, scope, amount, hours, delay := m.Title, m.Scope, m.AmountCents, m.HoursAdded, m.DelayDays
	details := map[string]any{}
	if in.Title != nil {
		if title, err = cleanDocumentTitle(*in.Title); err != nil {
			return AmendmentDetail{}, err
		}
	}
	if in.Scope != nil {
		scope = strings.TrimSpace(*in.Scope)
		if len([]rune(scope)) > maxAmendmentScope {
			details["scope"] = fmt.Sprintf("Le périmètre ne dépasse pas %d caractères", maxAmendmentScope)
		}
	}
	if in.AmountCents != nil {
		if *in.AmountCents < 0 || *in.AmountCents > maxAmendmentCents {
			details["amount_cents"] = "Montant invalide"
		}
		amount = in.AmountCents
	}
	if in.HoursAdded != nil {
		switch h := *in.HoursAdded; {
		case h == 0:
			hours = nil
		case h < 0 || h > maxAmendmentHours || math.IsNaN(h):
			details["hours_added"] = "Nombre d'heures invalide"
		default:
			rounded := math.Round(h*100) / 100
			hours = &rounded
		}
	}
	if in.DelayDays != nil {
		if *in.DelayDays < 0 || *in.DelayDays > maxAmendmentDelay {
			details["delay_days"] = "Délai invalide"
		}
		delay = int32(*in.DelayDays)
	}
	if len(details) > 0 {
		return AmendmentDetail{}, domain.ErrValidation.WithDetails(details)
	}

	if _, err := q.UpdateAmendmentDraft(ctx, db.UpdateAmendmentDraftParams{
		ID: id, Title: title, Scope: scope, AmountCents: amount, DelayDays: delay, HoursAdded: hours,
	}); err != nil {
		return AmendmentDetail{}, fmt.Errorf("mise a jour de l'avenant : %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return AmendmentDetail{}, fmt.Errorf("validation de la transaction : %w", err)
	}
	return s.Get(ctx, id, access)
}

// Delete supprime un brouillon. Un avenant emis se retire, il ne se supprime
// pas.
func (s *AmendmentService) Delete(ctx context.Context, id uuid.UUID) error {
	n, err := s.q.SoftDeleteAmendment(ctx, id)
	if err != nil {
		return fmt.Errorf("suppression de l'avenant : %w", err)
	}
	if n == 0 {
		if _, err := s.q.GetAmendment(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return ErrAmendmentIssued
	}
	return nil
}

// amendmentContent est le contenu exact presente au client. Comme celui du
// PV, son encodage est deterministe et ses octets sont gardes tels quels.
type amendmentContent struct {
	Type    string     `json:"type"`
	Format  int        `json:"format"`
	Numero  int32      `json:"numero"`
	Title   string     `json:"title"`
	Scope   string     `json:"scope"`
	Project contentRef `json:"project"`
	Client  contentRef `json:"client"`
	// Le ticket d'origine, quand le client le voit ; absent sinon.
	Ticket      *contentRef `json:"ticket,omitempty"`
	AmountCents int64       `json:"amount_cents"`
	Currency    string      `json:"currency"`
	HoursAdded  *float64    `json:"hours_added,omitempty"`
	DelayDays   int32       `json:"delay_days"`
	IssuedAt    string      `json:"issued_at"`
	// Alea tire a l'emission. Sans lui, qui lit tout le contenu sauf le
	// montant (un compte sans budgets.read) le retrouverait en essayant les
	// montants jusqu'a retomber sur l'empreinte affichee.
	Nonce string `json:"nonce"`
}

func (c amendmentContent) encode() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(c); err != nil {
		return nil, fmt.Errorf("encodage de l'avenant : %w", err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func decodeAmendmentContent(raw []byte) (amendmentContent, error) {
	var c amendmentContent
	if err := json.Unmarshal(raw, &c); err != nil {
		return amendmentContent{}, fmt.Errorf("lecture du contenu de l'avenant : %w", err)
	}
	return c, nil
}

// Issue emet un brouillon chiffre : le contenu se fige avec son empreinte, le
// numero s'attribue, et les comptes du portail sont prevenus. Il demande
// budgets.read : on n'emet pas un montant qu'on ne voit pas.
func (s *AmendmentService) Issue(ctx context.Context, id, actor uuid.UUID, access DocumentAccess) (AmendmentDetail, error) {
	if !access.Commercial {
		return AmendmentDetail{}, domain.ErrForbidden.WithMessage("Émettre un avenant demande la permission budgets.read")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AmendmentDetail{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := s.issueIn(ctx, s.q.WithTx(tx), id, actor, true); err != nil {
		return AmendmentDetail{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return AmendmentDetail{}, fmt.Errorf("validation de la transaction : %w", err)
	}
	return s.Get(ctx, id, access)
}

// issueIn emet un brouillon dans la transaction de l'appelant. announce : le
// client est prevenu par e-mail, ce qui exige un compte du portail. Faux pour
// un avenant dont l'exemplaire signe arrive avec l'emission : rien ne part.
// L'appelant a verifie budgets.read.
func (s *AmendmentService) issueIn(ctx context.Context, q *db.Queries, id, actor uuid.UUID, announce bool) error {
	m, err := q.LockAmendment(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("verrou de l'avenant : %w", err)
	}
	if m.IssuedAt != nil {
		return ErrAmendmentIssued
	}
	if m.AmountCents == nil {
		return domain.ErrValidation.WithDetails(map[string]any{"amount_cents": "Chiffrez l'avenant avant de l'émettre"})
	}
	if strings.TrimSpace(m.Scope) == "" {
		return domain.ErrValidation.WithDetails(map[string]any{"scope": "Décrivez le périmètre avant d'émettre l'avenant"})
	}

	about, err := q.GetAmendment(ctx, id)
	if err != nil {
		return fmt.Errorf("lecture de l'avenant : %w", err)
	}
	var recipients []db.ListPortalRecipientsOfProjectRow
	if announce {
		recipients, err = q.ListPortalRecipientsOfProject(ctx, m.ProjectID)
		if err != nil {
			return fmt.Errorf("comptes du portail : %w", err)
		}
		if len(recipients) == 0 {
			return ErrNoPortalRecipient
		}
	}
	numero, err := q.NextAmendmentNumero(ctx, m.ProjectID)
	if err != nil {
		return fmt.Errorf("numero de l'avenant : %w", err)
	}

	nonce := make([]byte, 16)
	if _, err := crand.Read(nonce); err != nil {
		return fmt.Errorf("alea de l'avenant : %w", err)
	}
	issuedAt := s.now().UTC().Truncate(time.Microsecond)
	content := amendmentContent{
		Type: "avenant", Format: 1, Numero: numero, Title: m.Title, Scope: m.Scope,
		Project:     contentRef{ID: m.ProjectID, Name: about.ProjectName},
		Client:      contentRef{ID: about.ClientID, Name: about.ClientName},
		AmountCents: *m.AmountCents, Currency: "EUR", HoursAdded: m.HoursAdded, DelayDays: m.DelayDays,
		IssuedAt: issuedAt.Format(time.RFC3339Nano), Nonce: hex.EncodeToString(nonce),
	}
	if about.TicketClientVisible {
		content.Ticket = &contentRef{ID: m.TicketID, Name: fmt.Sprintf("#%d %s", about.TicketNumero, about.TicketSubject)}
	}
	raw, err := content.encode()
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)

	n, err := q.IssueAmendment(ctx, db.IssueAmendmentParams{
		ID: id, Numero: numero, Content: raw, ContentSha256: sum[:], IssuedAt: issuedAt, IssuedBy: &actor,
	})
	if err != nil {
		return fmt.Errorf("emission de l'avenant : %w", err)
	}
	if n == 0 {
		return ErrAmendmentIssued
	}

	if announce && s.mailEnabled {
		for _, rc := range recipients {
			msg, err := mailer.AmendmentIssued(mailer.AcceptanceMail{
				To: rc.Email, Firstname: rc.Firstname, ProjectName: about.ProjectName, Title: m.Title,
				Numero: int(numero), URL: s.portalURL(id),
			}, formatEuros(*m.AmountCents))
			if err != nil {
				return err
			}
			if err := enqueue(ctx, q, msg); err != nil {
				return err
			}
		}
	}

	return nil
}

// Withdraw retire un avenant emis qui n'a pas recu de reponse : il ne vaut
// plus, et un nouveau brouillon du meme ticket le remplacera.
func (s *AmendmentService) Withdraw(ctx context.Context, id uuid.UUID, access DocumentAccess) (AmendmentDetail, error) {
	n, err := s.q.WithdrawAmendment(ctx, id)
	if err != nil {
		return AmendmentDetail{}, fmt.Errorf("retrait de l'avenant : %w", err)
	}
	if n == 0 {
		if _, err := s.q.GetAmendment(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return AmendmentDetail{}, domain.ErrNotFound
		}
		return AmendmentDetail{}, ErrAmendmentNotPending
	}
	return s.Get(ctx, id, access)
}

// Apply reporte un avenant accepte sur le projet : ses heures s'ajoutent aux
// heures vendues, ses jours reculent l'echeance. Une fois, dans une
// transaction, et jamais tout seul : l'equipe a pu ajuster le projet
// entre-temps (decision 8).
func (s *AmendmentService) Apply(ctx context.Context, id, actor uuid.UUID, access DocumentAccess) (AmendmentDetail, error) {
	if !access.Commercial {
		return AmendmentDetail{}, domain.ErrForbidden.WithMessage("Reporter un avenant demande la permission budgets.read")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AmendmentDetail{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	m, err := q.LockAmendment(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AmendmentDetail{}, domain.ErrNotFound
		}
		return AmendmentDetail{}, fmt.Errorf("verrou de l'avenant : %w", err)
	}
	if m.Outcome == nil || *m.Outcome != AmendmentAccepted || m.AppliedAt != nil {
		return AmendmentDetail{}, ErrAmendmentNotApplicable
	}

	if _, err := q.ApplyAmendmentToProject(ctx, db.ApplyAmendmentToProjectParams{
		ID: m.ProjectID, HoursAdded: m.HoursAdded, DelayDays: m.DelayDays,
	}); err != nil {
		return AmendmentDetail{}, fmt.Errorf("report sur le projet : %w", err)
	}
	n, err := q.MarkAmendmentApplied(ctx, db.MarkAmendmentAppliedParams{ID: id, AppliedBy: &actor})
	if err != nil {
		return AmendmentDetail{}, fmt.Errorf("report de l'avenant : %w", err)
	}
	if n == 0 {
		return AmendmentDetail{}, ErrAmendmentNotApplicable
	}

	if err := tx.Commit(ctx); err != nil {
		return AmendmentDetail{}, fmt.Errorf("validation de la transaction : %w", err)
	}
	return s.Get(ctx, id, access)
}

// amendmentStatement compose la phrase que le client valide, a partir du
// contenu fige et du nom du client.
func amendmentStatement(decision string, c amendmentContent, issuedAt time.Time, fingerprint, clientName string) string {
	d := issuedAt.In(zone.Location())
	date := fmt.Sprintf("%d %s %d", d.Day(), frenchMonths[d.Month()-1], d.Year())
	if decision == AmendmentAccepted {
		return fmt.Sprintf("J'accepte l'avenant n° %d « %s » au projet %s, d'un montant de %s, émis le %s, d'empreinte SHA-256 %s, au nom de %s.",
			c.Numero, c.Title, c.Project.Name, formatEuros(c.AmountCents), date, fingerprint, clientName)
	}
	return fmt.Sprintf("Je refuse l'avenant n° %d « %s » au projet %s, émis le %s, d'empreinte SHA-256 %s, au nom de %s.",
		c.Numero, c.Title, c.Project.Name, date, fingerprint, clientName)
}

// --- Portail --------------------------------------------------------------------

// PortalAmendmentSummary est un avenant emis, tel que le client le voit dans
// une liste. Le montant est le sien.
type PortalAmendmentSummary struct {
	ID          uuid.UUID  `json:"id"`
	Numero      *int32     `json:"numero"`
	Title       string     `json:"title"`
	Status      string     `json:"status"`
	AmountCents *int64     `json:"amount_cents"`
	IssuedAt    *time.Time `json:"issued_at"`
	DecidedAt   *time.Time `json:"decided_at"`
}

// PortalAmendmentStatements sont les phrases des deux reponses.
type PortalAmendmentStatements struct {
	Accept string `json:"accepte"`
	Refuse string `json:"refuse"`
}

// PortalAmendmentDecision est la reponse donnee, telle que le client la lit.
type PortalAmendmentDecision struct {
	Decision  string    `json:"decision"`
	At        time.Time `json:"at"`
	ActorName string    `json:"actor_name"`
	Mine      bool      `json:"mine"`
	Reason    string    `json:"reason"`
}

// PortalAmendment est la page d'un avenant sur le portail.
type PortalAmendment struct {
	ID          uuid.UUID                  `json:"id"`
	Numero      int32                      `json:"numero"`
	Title       string                     `json:"title"`
	Scope       string                     `json:"scope"`
	Status      string                     `json:"status"`
	Project     DeliverableRef             `json:"project"`
	ClientName  string                     `json:"client_name"`
	Ticket      *AmendmentTicket           `json:"ticket"`
	AmountCents int64                      `json:"amount_cents"`
	HoursAdded  *float64                   `json:"hours_added"`
	DelayDays   int32                      `json:"delay_days"`
	IssuedAt    time.Time                  `json:"issued_at"`
	Sha256      string                     `json:"sha256"`
	Statements  *PortalAmendmentStatements `json:"statements"`
	Decision    *PortalAmendmentDecision   `json:"decision"`
	WithdrawnAt *time.Time                 `json:"withdrawn_at"`
	// L'exemplaire signe hors plateforme en vigueur, s'il y en a un.
	SignedCopy *PortalSignedCopy `json:"signed_copy"`
}

func portalAmendmentSummary(id uuid.UUID, numero *int32, title string, amount *int64, issuedAt *time.Time, outcome *string, decidedAt, withdrawnAt *time.Time) PortalAmendmentSummary {
	return PortalAmendmentSummary{
		ID: id, Numero: numero, Title: title, Status: amendmentStatus(issuedAt, outcome, withdrawnAt),
		AmountCents: amount, IssuedAt: issuedAt, DecidedAt: decidedAt,
	}
}

// portalProjectAmendments rend les avenants emis d'un projet de l'appelant.
func portalProjectAmendments(ctx context.Context, q *db.Queries, projectID uuid.UUID) ([]PortalAmendmentSummary, error) {
	rows, err := q.PortalListProjectAmendments(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("avenants du projet : %w", err)
	}
	out := make([]PortalAmendmentSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, portalAmendmentSummary(r.ID, r.Numero, r.Title, r.AmountCents, r.IssuedAt, r.Outcome, r.DecidedAt, r.WithdrawnAt))
	}
	return out, nil
}

// portalTicketAmendments rend les avenants emis d'un ticket de l'appelant.
func portalTicketAmendments(ctx context.Context, q *db.Queries, ticketID uuid.UUID) ([]PortalAmendmentSummary, error) {
	rows, err := q.PortalListTicketAmendments(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("avenants du ticket : %w", err)
	}
	out := make([]PortalAmendmentSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, portalAmendmentSummary(r.ID, r.Numero, r.Title, r.AmountCents, r.IssuedAt, r.Outcome, r.DecidedAt, r.WithdrawnAt))
	}
	return out, nil
}

// PortalGet rend la page d'un avenant emis d'un projet de l'appelant.
func (s *AmendmentService) PortalGet(ctx context.Context, userID, id uuid.UUID) (PortalAmendment, error) {
	row, err := s.q.PortalGetAmendment(ctx, db.PortalGetAmendmentParams{UserID: userID, AmendmentID: id})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalAmendment{}, domain.ErrNotFound
		}
		return PortalAmendment{}, fmt.Errorf("lecture de l'avenant : %w", err)
	}
	m := row.ProjectAmendment
	if m.IssuedAt == nil || m.Numero == nil {
		return PortalAmendment{}, domain.ErrNotFound
	}
	content, err := decodeAmendmentContent(m.Content)
	if err != nil {
		return PortalAmendment{}, err
	}
	fingerprint := hex.EncodeToString(m.ContentSha256)

	out := PortalAmendment{
		ID: m.ID, Numero: *m.Numero, Title: content.Title, Scope: content.Scope,
		Status:  amendmentStatus(m.IssuedAt, m.Outcome, m.WithdrawnAt),
		Project: DeliverableRef{ID: m.ProjectID, Name: row.ProjectName}, ClientName: row.ClientName,
		AmountCents: content.AmountCents, HoursAdded: content.HoursAdded, DelayDays: content.DelayDays,
		IssuedAt: *m.IssuedAt, Sha256: fingerprint, WithdrawnAt: m.WithdrawnAt,
	}
	// Le ticket n'est montre que s'il est visible du client.
	if row.TicketVisible {
		out.Ticket = &AmendmentTicket{ID: m.TicketID, Numero: row.TicketNumero, Subject: row.TicketSubject}
	}
	if m.Outcome == nil && m.WithdrawnAt == nil {
		out.Statements = &PortalAmendmentStatements{
			Accept: amendmentStatement(AmendmentAccepted, content, *m.IssuedAt, fingerprint, row.ClientName),
			Refuse: amendmentStatement(AmendmentRefused, content, *m.IssuedAt, fingerprint, row.ClientName),
		}
	}

	decision, err := s.q.GetAmendmentDecision(ctx, &id)
	switch {
	case err == nil:
		out.Decision = &PortalAmendmentDecision{
			Decision: decision.Decision, At: decision.At, ActorName: decision.ActorName,
			Mine: decision.UserID != nil && *decision.UserID == userID, Reason: decisionReason(decision.Input),
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return PortalAmendment{}, fmt.Errorf("reponse a l'avenant : %w", err)
	}

	copies, err := listSignedCopies(ctx, s.q, db.ListSignedCopiesParams{AmendmentID: &id})
	if err != nil {
		return PortalAmendment{}, err
	}
	out.SignedCopy = portalSignedCopyFor(copies, func(db.ListSignedCopiesRow) bool { return true })
	return out, nil
}

// AmendmentDecisionInput est la reponse du client a un avenant.
type AmendmentDecisionInput struct {
	UserID      uuid.UUID
	AmendmentID uuid.UUID
	Decision    string
	// Motif d'un refus.
	Reason string
	// L'empreinte et la phrase que le portail a affichees.
	Sha256    string
	Statement string
	IP        string
	UserAgent string
}

// Decide enregistre la reponse du client a un avenant.
func (s *AmendmentService) Decide(ctx context.Context, in AmendmentDecisionInput) (PortalAmendment, error) {
	if in.Decision != AmendmentAccepted && in.Decision != AmendmentRefused {
		return PortalAmendment{}, domain.ErrValidation.WithDetails(map[string]any{"decision": "Valeur attendue : accepte ou refuse"})
	}
	reason := strings.TrimSpace(in.Reason)
	if in.Decision == AmendmentRefused && reason == "" {
		return PortalAmendment{}, domain.ErrValidation.WithDetails(map[string]any{"reason": "Indiquez le motif du refus"})
	}
	if in.Decision == AmendmentAccepted {
		reason = ""
	}
	if len([]rune(reason)) > maxAmendmentReason {
		return PortalAmendment{}, domain.ErrValidation.WithDetails(map[string]any{
			"reason": fmt.Sprintf("Le motif ne dépasse pas %d caractères", maxAmendmentReason),
		})
	}
	seen, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(in.Sha256)))
	if err != nil || len(seen) != sha256.Size {
		return PortalAmendment{}, domain.ErrValidation.WithDetails(map[string]any{"sha256": "Empreinte SHA-256 attendue, en hexadécimal"})
	}

	row, err := s.q.PortalGetAmendment(ctx, db.PortalGetAmendmentParams{UserID: in.UserID, AmendmentID: in.AmendmentID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalAmendment{}, domain.ErrNotFound
		}
		return PortalAmendment{}, fmt.Errorf("lecture de l'avenant : %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PortalAmendment{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	m, err := q.LockAmendment(ctx, in.AmendmentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalAmendment{}, domain.ErrNotFound
		}
		return PortalAmendment{}, fmt.Errorf("verrou de l'avenant : %w", err)
	}
	if m.IssuedAt == nil || m.Numero == nil {
		return PortalAmendment{}, domain.ErrNotFound
	}
	if m.Outcome != nil || m.WithdrawnAt != nil {
		return PortalAmendment{}, ErrAmendmentNotPending
	}
	if !bytes.Equal(seen, m.ContentSha256) {
		return PortalAmendment{}, ErrDocumentVersionChanged
	}
	content, err := decodeAmendmentContent(m.Content)
	if err != nil {
		return PortalAmendment{}, err
	}
	fingerprint := hex.EncodeToString(m.ContentSha256)
	statement := amendmentStatement(in.Decision, content, *m.IssuedAt, fingerprint, row.ClientName)
	if strings.TrimSpace(in.Statement) != statement {
		return PortalAmendment{}, ErrDocumentVersionChanged
	}

	who, err := q.GetAcknowledgingUser(ctx, in.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalAmendment{}, domain.ErrUnauthorized
		}
		return PortalAmendment{}, fmt.Errorf("lecture du compte : %w", err)
	}
	user, err := q.GetUserByID(ctx, in.UserID)
	if err != nil {
		return PortalAmendment{}, fmt.Errorf("lecture du compte : %w", err)
	}

	input, err := json.Marshal(map[string]any{"reason": reason})
	if err != nil {
		return PortalAmendment{}, fmt.Errorf("encodage de la saisie : %w", err)
	}
	amendmentID, userID, clientID := in.AmendmentID, in.UserID, row.ClientID
	ack, err := q.InsertAmendmentAcknowledgement(ctx, db.InsertAmendmentAcknowledgementParams{
		ProjectID: m.ProjectID, AmendmentID: &amendmentID, Decision: in.Decision,
		ContentSha256: m.ContentSha256, Statement: statement, Input: input,
		UserID: &userID, ActorEmail: who.Email, ActorName: who.Name, ClientID: &clientID, ClientName: row.ClientName,
		Ip: truncate(in.IP, 64), UserAgent: truncate(in.UserAgent, 300),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PortalAmendment{}, ErrAmendmentNotPending
		}
		return PortalAmendment{}, fmt.Errorf("enregistrement de la reponse : %w", err)
	}

	recipients, err := q.ListAmendmentNotificationRecipients(ctx, in.AmendmentID)
	if err != nil {
		return PortalAmendment{}, fmt.Errorf("recherche des destinataires : %w", err)
	}
	projectID, ticketID := m.ProjectID, m.TicketID
	if err := deliver(ctx, q, s.bus, notice{
		Kind: NotifyAmendmentDecided, ActorID: in.UserID,
		Payload: map[string]any{
			"title": m.Title, "project": row.ProjectName, "numero": *m.Numero, "decision": in.Decision, "amendment_id": m.ID,
		},
		ProjectID: &projectID, TicketID: &ticketID, Recipients: recipients,
	}); err != nil {
		return PortalAmendment{}, err
	}

	if s.mailEnabled {
		msg, err := mailer.AmendmentReceipt(mailer.AcceptanceMail{
			To: who.Email, Firstname: user.Firstname, ProjectName: row.ProjectName, Title: m.Title,
			Numero: int(*m.Numero), URL: s.portalURL(m.ID),
		}, in.Decision, fingerprint, ack.At)
		if err != nil {
			return PortalAmendment{}, err
		}
		if err := enqueue(ctx, q, msg); err != nil {
			return PortalAmendment{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return PortalAmendment{}, fmt.Errorf("validation de la transaction : %w", err)
	}
	return s.PortalGet(ctx, in.UserID, in.AmendmentID)
}
