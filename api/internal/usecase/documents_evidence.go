package usecase

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/repository/db"
)

// Dossier de preuve d'un projet : tous les PDF publies, les accuses et un
// manifeste des empreintes, dans une archive que l'agence remet a son conseil
// en cas de litige.
//
// Les lignes sont lues avant d'ecrire : l'archive part en flux apres la
// reponse du handler, et ne doit plus rien demander a la base.

// ProjectEvidence est ce que l'archive contiendra.
type ProjectEvidence struct {
	ProjectID    uuid.UUID
	ProjectName  string
	ClientName   string
	GeneratedAt  time.Time
	versions     []db.ListEvidenceVersionsRow
	acks         []db.ListEvidenceAcknowledgementsRow
	reports      []db.ListEvidenceAcceptanceReportsRow
	reminders    []db.ListEvidenceAcceptanceRemindersRow
	reservations []db.ListEvidenceAcceptanceReservationsRow
	overrides    []db.ListEvidenceStageOverridesRow
	amendments   []db.ListEvidenceAmendmentsRow
	signed       []db.ListEvidenceSignedCopiesRow
}

// Filename est le nom propose au telechargement.
func (e ProjectEvidence) Filename() string {
	return fmt.Sprintf("preuves-%s-%s.zip", slugify(e.ProjectName), e.GeneratedAt.In(time.UTC).Format("2006-01-02"))
}

// Evidence lit ce que le dossier de preuve d'un projet archive.
func (s *DocumentService) Evidence(ctx context.Context, projectID uuid.UUID) (ProjectEvidence, error) {
	project, err := s.q.GetProjectForDocuments(ctx, projectID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectEvidence{}, domain.ErrNotFound
		}
		return ProjectEvidence{}, fmt.Errorf("lecture du projet : %w", err)
	}

	versions, err := s.q.ListEvidenceVersions(ctx, projectID)
	if err != nil {
		return ProjectEvidence{}, fmt.Errorf("lecture des versions : %w", err)
	}
	acks, err := s.q.ListEvidenceAcknowledgements(ctx, projectID)
	if err != nil {
		return ProjectEvidence{}, fmt.Errorf("lecture des accuses : %w", err)
	}
	reports, err := s.q.ListEvidenceAcceptanceReports(ctx, projectID)
	if err != nil {
		return ProjectEvidence{}, fmt.Errorf("lecture des PV : %w", err)
	}
	reminders, err := s.q.ListEvidenceAcceptanceReminders(ctx, projectID)
	if err != nil {
		return ProjectEvidence{}, fmt.Errorf("lecture des relances : %w", err)
	}
	reservations, err := s.q.ListEvidenceAcceptanceReservations(ctx, projectID)
	if err != nil {
		return ProjectEvidence{}, fmt.Errorf("lecture des reserves : %w", err)
	}

	overrides, err := s.q.ListEvidenceStageOverrides(ctx, projectID)
	if err != nil {
		return ProjectEvidence{}, fmt.Errorf("lecture des derogations : %w", err)
	}
	amendments, err := s.q.ListEvidenceAmendments(ctx, projectID)
	if err != nil {
		return ProjectEvidence{}, fmt.Errorf("lecture des avenants : %w", err)
	}
	signed, err := s.q.ListEvidenceSignedCopies(ctx, projectID)
	if err != nil {
		return ProjectEvidence{}, fmt.Errorf("lecture des exemplaires signes : %w", err)
	}

	return ProjectEvidence{
		ProjectID: projectID, ProjectName: project.Name, ClientName: project.ClientName,
		GeneratedAt: s.now(), versions: versions, acks: acks,
		reports: reports, reminders: reminders, reservations: reservations, overrides: overrides, amendments: amendments,
		signed: signed,
	}, nil
}

// evidenceDocument est une ligne du manifeste.
type evidenceDocument struct {
	DocumentID  uuid.UUID `json:"document_id"`
	VersionID   uuid.UUID `json:"version_id"`
	Kind        string    `json:"kind"`
	Title       string    `json:"title"`
	Expects     string    `json:"expects"`
	Version     int32     `json:"version"`
	Filename    string    `json:"filename"`
	Path        string    `json:"path"`
	SizeBytes   int64     `json:"size_bytes"`
	Sha256      string    `json:"sha256"`
	PublishedAt time.Time `json:"published_at"`
	// L'empreinte recalculee a l'export est celle qui avait ete enregistree :
	// le fichier sur le disque est bien celui qui a ete publie.
	Verified bool `json:"verified"`
	// Le fichier n'a pas ete trouve sur le disque.
	Missing bool `json:"missing,omitempty"`
}

// evidenceReport est un PV de recette dans le manifeste.
type evidenceReport struct {
	ID             uuid.UUID  `json:"id"`
	Numero         int32      `json:"numero"`
	Title          string     `json:"title"`
	Path           string     `json:"path"`
	Sha256         string     `json:"sha256"`
	IssuedAt       time.Time  `json:"issued_at"`
	TacitDueAt     *time.Time `json:"tacit_due_at"`
	Outcome        *string    `json:"outcome"`
	DecidedAt      *time.Time `json:"decided_at"`
	WarrantyEndsOn *string    `json:"warranty_ends_on"`
	ClosedAt       *time.Time `json:"closed_at"`
	ReplacesID     *uuid.UUID `json:"replaces_id"`
	// L'empreinte des octets gardes est celle enregistree a l'emission.
	Verified bool `json:"verified"`
}

// evidenceAmendment est un avenant dans le manifeste.
type evidenceAmendment struct {
	ID          uuid.UUID  `json:"id"`
	Numero      int32      `json:"numero"`
	Title       string     `json:"title"`
	Path        string     `json:"path"`
	Sha256      string     `json:"sha256"`
	IssuedAt    time.Time  `json:"issued_at"`
	Outcome     *string    `json:"outcome"`
	DecidedAt   *time.Time `json:"decided_at"`
	WithdrawnAt *time.Time `json:"withdrawn_at"`
	AppliedAt   *time.Time `json:"applied_at"`
	ReplacesID  *uuid.UUID `json:"replaces_id"`
	Verified    bool       `json:"verified"`
}

// evidenceSignedCopy est un exemplaire signe hors plateforme dans le manifeste.
type evidenceSignedCopy struct {
	ID         uuid.UUID  `json:"id"`
	UploadedAt time.Time  `json:"uploaded_at"`
	VersionID  *uuid.UUID `json:"document_version_id"`
	ReportID   *uuid.UUID `json:"acceptance_report_id"`
	AmendID    *uuid.UUID `json:"amendment_id"`
	// Empreinte de l'original que l'exemplaire signe.
	OriginalSha256 string          `json:"original_sha256"`
	Decision       *string         `json:"decision"`
	Input          json.RawMessage `json:"input"`
	SignedOn       string          `json:"signed_on"`
	Channel        string          `json:"channel"`
	Note           string          `json:"note"`
	Filename       string          `json:"filename"`
	Path           string          `json:"path"`
	SizeBytes      int64           `json:"size_bytes"`
	Sha256         string          `json:"sha256"`
	UploaderEmail  string          `json:"uploader_email"`
	UploaderName   string          `json:"uploader_name"`
	ReplacesID     *uuid.UUID      `json:"replaces_id"`
	ReplaceReason  string          `json:"replace_reason"`
	// Piece d'un autre client, effacee au remplacement : la ligne reste, sans
	// fichier, ni nom, ni note.
	FileErasedAt *time.Time `json:"file_erased_at"`
	Verified     bool       `json:"verified"`
	Missing      bool       `json:"missing,omitempty"`
}

type evidenceReminder struct {
	ReportID       uuid.UUID `json:"acceptance_report_id"`
	Rank           int32     `json:"rank"`
	SentAt         time.Time `json:"sent_at"`
	Recipients     []string  `json:"recipients"`
	RecipientCount int32     `json:"recipient_count"`
}

type evidenceReservation struct {
	ReportID      uuid.UUID  `json:"acceptance_report_id"`
	ID            uuid.UUID  `json:"id"`
	DeliverableID *uuid.UUID `json:"deliverable_id"`
	Description   string     `json:"description"`
	TicketNumero  *int64     `json:"ticket_numero"`
	LiftedAt      *time.Time `json:"lifted_at"`
	LiftedHow     *string    `json:"lifted_how"`
	CreatedAt     time.Time  `json:"created_at"`
}

type evidenceAck struct {
	ID         uuid.UUID       `json:"id"`
	At         time.Time       `json:"at"`
	VersionID  *uuid.UUID      `json:"document_version_id"`
	ReportID   *uuid.UUID      `json:"acceptance_report_id"`
	AmendID    *uuid.UUID      `json:"amendment_id"`
	Decision   string          `json:"decision"`
	Sha256     string          `json:"sha256"`
	Statement  string          `json:"statement"`
	Input      json.RawMessage `json:"input"`
	ActorEmail string          `json:"actor_email"`
	ActorName  string          `json:"actor_name"`
	ClientName string          `json:"client_name"`
	IP         string          `json:"ip"`
	UserAgent  string          `json:"user_agent"`
}

const evidenceReadme = `Dossier de preuve Piilot

Ce dossier rassemble les documents publiés sur le projet, et ce que le client
en a dit depuis son espace : lecture ou acceptation, horodatées, depuis un
compte connecté.

- documents/ : chaque version publiée, telle qu'elle a été déposée.
- MANIFEST.json : pour chaque fichier, son empreinte SHA-256 enregistrée à la
  publication, et le résultat de sa vérification au moment de l'export
  (verified).
- acknowledgements.json : les accusés du client. Chacun porte l'empreinte du
  fichier vu, la phrase exacte validée, le compte, l'heure et l'adresse IP.
- recettes/ : le contenu exact de chaque procès-verbal de recette émis, tel
  qu'il a été présenté au client ; son empreinte est dans le manifeste et
  dans la décision du client (acknowledgements.json).
- acceptance_reminders.json : les envois du PV au client (rang 0 à
  l'émission, puis chaque relance), avec leurs destinataires.
- acceptance_reservations.json : les réserves du client et le ticket qui
  les a traitées.
- stage_overrides.json : les passages d'étape faits malgré une pièce
  manquante, avec leur motif et leur auteur.
- avenants/ : le contenu exact de chaque avenant émis ; son empreinte est
  dans le manifeste et dans la réponse du client.
- exemplaires-signes/ : les exemplaires signés hors plateforme (papier,
  e-mail, signature électronique tierce), déposés par l'agence à côté de
  l'original, remplacés compris. Le manifeste (signed_copies) donne pour
  chacun l'empreinte de l'original qu'il signe, la date de signature, le
  canal de réception, qui l'a déposé et, pour un remplacement, le motif. Ce
  ne sont pas des accusés du client : ils n'en portent ni la phrase ni l'IP.
  Un fichier remplacé parce qu'il était la pièce d'un autre client a été
  effacé : le manifeste garde sa ligne (file_erased_at), avec son empreinte
  et ses dates, sans fichier ; le motif est sur la ligne qui le remplace.

Vérifier un fichier : son empreinte SHA-256 doit être celle du manifeste et de
l'accusé. Par exemple, sous macOS ou Linux :

    shasum -a 256 documents/devis/xxxxxxxx-v1-devis.pdf
`

// WriteEvidence ecrit l'archive. Chaque fichier est relu et son empreinte
// recalculee : un ecart se voit dans le manifeste plutot que de passer
// inapercu.
func (s *DocumentService) WriteEvidence(w io.Writer, ev ProjectEvidence) error {
	zw := zip.NewWriter(w)

	documents := make([]evidenceDocument, 0, len(ev.versions))
	for _, v := range ev.versions {
		if v.Numero == nil || v.PublishedAt == nil {
			continue
		}
		entry := evidenceDocument{
			DocumentID: v.DocumentID, VersionID: v.ID, Kind: v.Kind, Title: v.Title, Expects: v.Expects,
			Version: *v.Numero, Filename: v.Filename, SizeBytes: v.SizeBytes,
			Sha256: hex.EncodeToString(v.Sha256), PublishedAt: *v.PublishedAt,
			Path: fmt.Sprintf("documents/%s/%s-v%d-%s", v.Kind, v.DocumentID.String()[:8], *v.Numero, v.Filename),
		}

		verified, err := s.copyEvidenceFile(zw, entry.Path, v.StorageKey, v.Sha256, *v.PublishedAt)
		if err != nil {
			if !errors.Is(err, errEvidenceMissing) {
				return err
			}
			entry.Missing = true
		}
		entry.Verified = verified
		documents = append(documents, entry)
	}

	acks := make([]evidenceAck, 0, len(ev.acks))
	for _, a := range ev.acks {
		acks = append(acks, evidenceAck{
			ID: a.ID, At: a.At, VersionID: a.DocumentVersionID, ReportID: a.AcceptanceReportID, AmendID: a.AmendmentID, Decision: a.Decision,
			Sha256: hex.EncodeToString(a.ContentSha256), Statement: a.Statement, Input: json.RawMessage(a.Input),
			ActorEmail: a.ActorEmail, ActorName: a.ActorName, ClientName: a.ClientName, IP: a.Ip, UserAgent: a.UserAgent,
		})
	}

	reports := make([]evidenceReport, 0, len(ev.reports))
	for _, r := range ev.reports {
		if r.Numero == nil || r.IssuedAt == nil {
			continue
		}
		entry := evidenceReport{
			ID: r.ID, Numero: *r.Numero, Title: r.Title, Path: fmt.Sprintf("recettes/pv-%d.json", *r.Numero),
			Sha256: hex.EncodeToString(r.ContentSha256), IssuedAt: *r.IssuedAt, TacitDueAt: r.TacitDueAt,
			Outcome: r.Outcome, DecidedAt: r.DecidedAt, WarrantyEndsOn: formatDate(r.WarrantyEndsOn),
			ClosedAt: r.ClosedAt, ReplacesID: r.ReplacesID,
		}
		sum := sha256.Sum256(r.Content)
		entry.Verified = bytes.Equal(sum[:], r.ContentSha256)
		// Les octets tels qu'ils ont ete presentes : leur empreinte se
		// recalcule sur le fichier de l'archive.
		f, err := zw.CreateHeader(&zip.FileHeader{Name: entry.Path, Method: zip.Deflate, Modified: *r.IssuedAt})
		if err != nil {
			return fmt.Errorf("archive : %w", err)
		}
		if _, err := f.Write(r.Content); err != nil {
			return fmt.Errorf("archive : %w", err)
		}
		reports = append(reports, entry)
	}

	reminders := make([]evidenceReminder, 0, len(ev.reminders))
	for _, m := range ev.reminders {
		reminders = append(reminders, evidenceReminder{
			ReportID: m.ReportID, Rank: m.Rank, SentAt: m.SentAt, Recipients: m.Recipients, RecipientCount: m.RecipientCount,
		})
	}
	reservations := make([]evidenceReservation, 0, len(ev.reservations))
	for _, r := range ev.reservations {
		reservations = append(reservations, evidenceReservation{
			ReportID: r.ReportID, ID: r.ID, DeliverableID: r.DeliverableID, Description: r.Description,
			TicketNumero: r.TicketNumero, LiftedAt: r.LiftedAt, LiftedHow: r.LiftedHow, CreatedAt: r.CreatedAt,
		})
	}

	amendments := make([]evidenceAmendment, 0, len(ev.amendments))
	for _, m := range ev.amendments {
		if m.Numero == nil || m.IssuedAt == nil {
			continue
		}
		entry := evidenceAmendment{
			ID: m.ID, Numero: *m.Numero, Title: m.Title, Path: fmt.Sprintf("avenants/avenant-%d.json", *m.Numero),
			Sha256: hex.EncodeToString(m.ContentSha256), IssuedAt: *m.IssuedAt, Outcome: m.Outcome,
			DecidedAt: m.DecidedAt, WithdrawnAt: m.WithdrawnAt, AppliedAt: m.AppliedAt, ReplacesID: m.ReplacesID,
		}
		sum := sha256.Sum256(m.Content)
		entry.Verified = bytes.Equal(sum[:], m.ContentSha256)
		f, err := zw.CreateHeader(&zip.FileHeader{Name: entry.Path, Method: zip.Deflate, Modified: *m.IssuedAt})
		if err != nil {
			return fmt.Errorf("archive : %w", err)
		}
		if _, err := f.Write(m.Content); err != nil {
			return fmt.Errorf("archive : %w", err)
		}
		amendments = append(amendments, entry)
	}

	signed := make([]evidenceSignedCopy, 0, len(ev.signed))
	for _, c := range ev.signed {
		entry := evidenceSignedCopy{
			ID: c.ID, UploadedAt: c.CreatedAt, VersionID: c.DocumentVersionID, ReportID: c.AcceptanceReportID,
			AmendID: c.AmendmentID, OriginalSha256: hex.EncodeToString(c.OriginalSha256), Decision: c.Decision,
			Input: json.RawMessage(c.Input), SignedOn: c.SignedOn.Format(dateLayout), Channel: c.Channel, Note: c.Note,
			Filename: c.Filename, SizeBytes: c.SizeBytes, Sha256: hex.EncodeToString(c.Sha256),
			UploaderEmail: c.UploaderEmail, UploaderName: c.UploaderName, ReplacesID: c.ReplacesID, ReplaceReason: c.ReplaceReason,
			FileErasedAt: c.FileErasedAt,
		}
		if c.FileErasedAt != nil {
			signed = append(signed, entry)
			continue
		}
		entry.Path = fmt.Sprintf("exemplaires-signes/%s-%s", c.ID.String()[:8], c.Filename)
		verified, err := s.copyEvidenceFile(zw, entry.Path, c.StorageKey, c.Sha256, c.CreatedAt)
		if err != nil {
			if !errors.Is(err, errEvidenceMissing) {
				return err
			}
			entry.Missing = true
		}
		entry.Verified = verified
		signed = append(signed, entry)
	}

	manifest := map[string]any{
		"project":            map[string]any{"id": ev.ProjectID, "name": ev.ProjectName, "client": ev.ClientName},
		"generated_at":       ev.GeneratedAt.UTC(),
		"documents":          documents,
		"acceptance_reports": reports,
		"amendments":         amendments,
		"signed_copies":      signed,
	}

	if err := writeEvidenceJSON(zw, "MANIFEST.json", manifest, ev.GeneratedAt); err != nil {
		return err
	}
	if err := writeEvidenceJSON(zw, "acknowledgements.json", acks, ev.GeneratedAt); err != nil {
		return err
	}
	if err := writeEvidenceJSON(zw, "acceptance_reminders.json", reminders, ev.GeneratedAt); err != nil {
		return err
	}
	if err := writeEvidenceJSON(zw, "acceptance_reservations.json", reservations, ev.GeneratedAt); err != nil {
		return err
	}
	overrides := make([]StageOverride, 0, len(ev.overrides))
	for _, o := range ev.overrides {
		overrides = append(overrides, StageOverride{
			ID: o.ID, FromStatus: o.FromStatus, ToStatus: o.ToStatus, Missing: o.Missing,
			Reason: o.Reason, By: o.CreatedByEmail, At: o.CreatedAt,
		})
	}
	if err := writeEvidenceJSON(zw, "stage_overrides.json", overrides, ev.GeneratedAt); err != nil {
		return err
	}
	readme, err := zw.CreateHeader(&zip.FileHeader{Name: "LISEZMOI.txt", Method: zip.Deflate, Modified: ev.GeneratedAt})
	if err != nil {
		return fmt.Errorf("archive : %w", err)
	}
	if _, err := io.WriteString(readme, evidenceReadme); err != nil {
		return fmt.Errorf("archive : %w", err)
	}

	return zw.Close()
}

var errEvidenceMissing = errors.New("fichier absent du disque")

// copyEvidenceFile ajoute un fichier a l'archive en recalculant son empreinte.
func (s *DocumentService) copyEvidenceFile(zw *zip.Writer, path, key string, want []byte, modified time.Time) (bool, error) {
	content, err := s.files.Open(key)
	if err != nil {
		return false, errEvidenceMissing
	}
	defer func() { _ = content.Close() }()

	// Un PDF est deja compresse : le stocker tel quel.
	dst, err := zw.CreateHeader(&zip.FileHeader{Name: path, Method: zip.Store, Modified: modified})
	if err != nil {
		return false, fmt.Errorf("archive : %w", err)
	}

	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(dst, hash), content); err != nil {
		return false, fmt.Errorf("copie de %s : %w", path, err)
	}

	return bytes.Equal(hash.Sum(nil), want), nil
}

func writeEvidenceJSON(zw *zip.Writer, name string, v any, modified time.Time) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encodage de %s : %w", name, err)
	}
	f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: modified})
	if err != nil {
		return fmt.Errorf("archive : %w", err)
	}
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("archive : %w", err)
	}

	return nil
}

// slugify ecrit un nom de fichier sans accent ni espace.
func slugify(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case strings.ContainsRune("àâä", r):
			b.WriteRune('a')
			dash = false
		case strings.ContainsRune("éèêë", r):
			b.WriteRune('e')
			dash = false
		case strings.ContainsRune("îï", r):
			b.WriteRune('i')
			dash = false
		case strings.ContainsRune("ôö", r):
			b.WriteRune('o')
			dash = false
		case strings.ContainsRune("ùûü", r):
			b.WriteRune('u')
			dash = false
		case r == 'ç':
			b.WriteRune('c')
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteRune('-')
				dash = true
			}
		}
	}

	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "projet"
	}
	return truncateRunes(out, 60)
}
