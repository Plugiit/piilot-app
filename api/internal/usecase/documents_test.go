package usecase

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/repository/db"
	"github.com/plugiit/piilot-app/api/internal/storage"
)

func TestEtatDuDocumentSeDeduitDeSaVersionCourante(t *testing.T) {
	at := time.Now()
	cases := []struct {
		name       string
		expects    string
		published  bool
		read, acc  *time.Time
		wantStatus string
	}{
		{"brouillon", DocumentExpectsAccept, false, nil, nil, DocumentStatusDraft},
		{"a accepter", DocumentExpectsAccept, true, nil, nil, DocumentStatusPending},
		{"lu mais pas accepte", DocumentExpectsAccept, true, &at, nil, DocumentStatusPending},
		{"accepte", DocumentExpectsAccept, true, &at, &at, DocumentStatusAccepted},
		{"a lire", DocumentExpectsRead, true, nil, nil, DocumentStatusPending},
		{"lu", DocumentExpectsRead, true, &at, nil, DocumentStatusRead},
	}
	for _, c := range cases {
		if got := documentStatus(c.expects, c.published, c.read, c.acc); got != c.wantStatus {
			t.Errorf("%s : %q, attendu %q", c.name, got, c.wantStatus)
		}
	}
}

func TestLaPhraseValideePorteLEmpreinteEtLeClient(t *testing.T) {
	published := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
	fingerprint := strings.Repeat("ab", 32)

	accept := documentStatement(AckAccept, "Devis 2026-014", 2, published, fingerprint, "Exemple SARL")
	for _, want := range []string{"J'accepte", "« Devis 2026-014 »", "version 2", "3 mars 2026", fingerprint, "au nom de Exemple SARL"} {
		if !strings.Contains(accept, want) {
			t.Errorf("phrase d'acceptation sans %q : %s", want, accept)
		}
	}

	read := documentStatement(AckRead, "Compte rendu", 1, published, fingerprint, "Exemple SARL")
	if !strings.HasPrefix(read, "J'ai lu") || strings.Contains(read, "au nom de") {
		t.Errorf("phrase de lecture : %s", read)
	}

	// La meme entree donne la meme phrase : celle affichee avant le clic est
	// celle qui s'ecrit dans l'accuse.
	if documentStatement(AckAccept, "Devis 2026-014", 2, published, fingerprint, "Exemple SARL") != accept {
		t.Error("la phrase n'est pas deterministe")
	}
}

func TestLeNomDuFichierPerdSonCheminEtSesCaracteresDeControle(t *testing.T) {
	cases := map[string]string{
		"devis.pdf":                "devis.pdf",
		"../../etc/devis.pdf":      "devis.pdf",
		`C:\Users\x\devis.pdf`:     "devis.pdf",
		"de\x00vis\n.pdf":          "devis.pdf",
		"  cahier des charges.pdf": "cahier des charges.pdf",
		// Le nom ne promet jamais autre chose qu'un PDF.
		"rapport.html":        "rapport.pdf",
		"devis\u202efdp.html": "devisfdp.pdf",
		"sans extension":      "sans extension.pdf",
		".pdf":                "document.pdf",
		"/":                   "",
	}
	for in, want := range cases {
		if got := cleanDocumentFilename(in); got != want {
			t.Errorf("cleanDocumentFilename(%q) = %q, attendu %q", in, got, want)
		}
	}
}

func TestLeTitreEstRequisEtBorne(t *testing.T) {
	if _, err := cleanDocumentTitle("   "); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("titre vide : %v", err)
	}
	if _, err := cleanDocumentTitle(strings.Repeat("é", maxDocumentTitle+1)); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("titre trop long : %v", err)
	}
	if got, err := cleanDocumentTitle("  Devis  "); err != nil || got != "Devis" {
		t.Errorf("titre : %q, %v", got, err)
	}
}

// fakePDF est un PDF minimal, assez pour que le type se lise au contenu.
func fakePDF(body string) []byte {
	return []byte("%PDF-1.4\n" + body + "\n%%EOF\n")
}

func newStoreService(t *testing.T) *DocumentService {
	t.Helper()
	files, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &DocumentService{files: files, maxFile: 1 << 20, now: time.Now}
}

func TestLeDepotNAccepteQueDesPDFEtEnCalculeLEmpreinte(t *testing.T) {
	s := newStoreService(t)
	content := fakePDF("devis")

	stored, err := s.store(UploadedFile{Filename: "devis.pdf", Content: bytes.NewReader(content)})
	if err != nil {
		t.Fatalf("depot d'un PDF : %v", err)
	}
	want := sha256.Sum256(content)
	if !bytes.Equal(stored.sha256, want[:]) {
		t.Errorf("empreinte %x, attendu %x", stored.sha256, want)
	}
	if stored.size != int64(len(content)) {
		t.Errorf("taille %d, attendu %d", stored.size, len(content))
	}

	// Le fichier sur le disque est bien celui dont on a pris l'empreinte.
	f, err := s.files.Open(stored.key)
	if err != nil {
		t.Fatal(err)
	}
	onDisk, _ := io.ReadAll(f)
	_ = f.Close()
	if !bytes.Equal(onDisk, content) {
		t.Error("le fichier ecrit differe du fichier recu")
	}

	for name, data := range map[string][]byte{
		"html deguise":  []byte("<html><body>%PDF-</body></html>"),
		"image":         {0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a},
		"vide":          {},
		"texte":         []byte("bonjour"),
		"pdf sans tete": []byte("1.4 %PDF-"),
	} {
		if _, err := s.store(UploadedFile{Filename: "x.pdf", Content: bytes.NewReader(data)}); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s : %v, attendu un refus", name, err)
		}
	}
}

func TestLeDepotRefuseUnFichierTropGros(t *testing.T) {
	s := newStoreService(t)
	s.maxFile = 64
	big := fakePDF(strings.Repeat("x", 200))

	if _, err := s.store(UploadedFile{Filename: "gros.pdf", Content: bytes.NewReader(big)}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("fichier trop gros : %v", err)
	}
}

func TestLeDossierDePreuveVerifieChaqueEmpreinte(t *testing.T) {
	s := newStoreService(t)
	intact := fakePDF("intact")
	altered := fakePDF("altere")

	keyIntact, _, err := s.files.Save(bytes.NewReader(intact), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	keyAltered, _, err := s.files.Save(bytes.NewReader(altered), 1<<20)
	if err != nil {
		t.Fatal(err)
	}

	sumIntact := sha256.Sum256(intact)
	// L'empreinte enregistree ne correspond plus au fichier sur le disque.
	sumOther := sha256.Sum256([]byte("autre chose"))
	one := int32(1)
	published := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)

	ev := ProjectEvidence{
		ProjectID: uuid.New(), ProjectName: "Refonte du site", ClientName: "Exemple", GeneratedAt: published,
		versions: []db.ListEvidenceVersionsRow{
			{ID: uuid.New(), Numero: &one, Filename: "devis.pdf", StorageKey: keyIntact, Sha256: sumIntact[:], PublishedAt: &published, DocumentID: uuid.New(), Kind: "devis", Title: "Devis"},
			{ID: uuid.New(), Numero: &one, Filename: "cdc.pdf", StorageKey: keyAltered, Sha256: sumOther[:], PublishedAt: &published, DocumentID: uuid.New(), Kind: "cahier_des_charges", Title: "CdC"},
			{ID: uuid.New(), Numero: &one, Filename: "dpa.pdf", StorageKey: "absente", Sha256: sumIntact[:], PublishedAt: &published, DocumentID: uuid.New(), Kind: "dpa", Title: "DPA"},
		},
	}

	var buf bytes.Buffer
	if err := s.WriteEvidence(&buf, ev); err != nil {
		t.Fatalf("ecriture de l'archive : %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("archive illisible : %v", err)
	}
	names := map[string]bool{}
	var manifest []byte
	for _, f := range zr.File {
		names[f.Name] = true
		if f.Name == "MANIFEST.json" {
			rc, _ := f.Open()
			manifest, _ = io.ReadAll(rc)
			_ = rc.Close()
		}
	}
	for _, want := range []string{"MANIFEST.json", "acknowledgements.json", "LISEZMOI.txt"} {
		if !names[want] {
			t.Errorf("archive sans %s", want)
		}
	}

	m := string(manifest)
	if !strings.Contains(m, hex.EncodeToString(sumIntact[:])) {
		t.Error("le manifeste ne donne pas l'empreinte du fichier intact")
	}
	if strings.Count(m, `"verified": true`) != 1 || strings.Count(m, `"verified": false`) != 2 {
		t.Errorf("verifications attendues : 1 vraie, 2 fausses\n%s", m)
	}
	if !strings.Contains(m, `"missing": true`) {
		t.Error("le fichier absent n'est pas signale")
	}
}

func TestLeNomDeLArchiveEstSansAccentNiEspace(t *testing.T) {
	ev := ProjectEvidence{ProjectName: "Refonte été — Site & Boutique", GeneratedAt: time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)}
	if got, want := ev.Filename(), "preuves-refonte-ete-site-boutique-2026-11-27.zip"; got != want {
		t.Errorf("nom %q, attendu %q", got, want)
	}
}
