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
	ProjectID   uuid.UUID
	ProjectName string
	ClientName  string
	GeneratedAt time.Time
	versions    []db.ListEvidenceVersionsRow
	acks        []db.ListEvidenceAcknowledgementsRow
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

	return ProjectEvidence{
		ProjectID: projectID, ProjectName: project.Name, ClientName: project.ClientName,
		GeneratedAt: s.now(), versions: versions, acks: acks,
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

type evidenceAck struct {
	ID         uuid.UUID       `json:"id"`
	At         time.Time       `json:"at"`
	VersionID  *uuid.UUID      `json:"document_version_id"`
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
			ID: a.ID, At: a.At, VersionID: a.DocumentVersionID, Decision: a.Decision,
			Sha256: hex.EncodeToString(a.ContentSha256), Statement: a.Statement, Input: json.RawMessage(a.Input),
			ActorEmail: a.ActorEmail, ActorName: a.ActorName, ClientName: a.ClientName, IP: a.Ip, UserAgent: a.UserAgent,
		})
	}

	manifest := map[string]any{
		"project":      map[string]any{"id": ev.ProjectID, "name": ev.ProjectName, "client": ev.ClientName},
		"generated_at": ev.GeneratedAt.UTC(),
		"documents":    documents,
	}

	if err := writeEvidenceJSON(zw, "MANIFEST.json", manifest, ev.GeneratedAt); err != nil {
		return err
	}
	if err := writeEvidenceJSON(zw, "acknowledgements.json", acks, ev.GeneratedAt); err != nil {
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
