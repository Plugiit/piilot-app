package handler

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/middleware"
	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// SignedCopyService est le contrat des exemplaires signes hors plateforme.
type SignedCopyService interface {
	CreateSigned(ctx context.Context, in usecase.CreateSignedDocumentInput, access usecase.DocumentAccess) (usecase.ProjectDocumentDetail, error)
	SignVersion(ctx context.Context, versionID uuid.UUID, in usecase.SignedCopyInput, access usecase.DocumentAccess) (usecase.ProjectDocumentDetail, error)
	SignAcceptance(ctx context.Context, id uuid.UUID, in usecase.SignAcceptanceInput, access usecase.DocumentAccess) (usecase.AcceptanceReportDetail, error)
	SignAmendment(ctx context.Context, id uuid.UUID, in usecase.SignedCopyInput, access usecase.DocumentAccess) (usecase.AmendmentDetail, error)
	Replace(ctx context.Context, id uuid.UUID, in usecase.ReplaceSignedCopyInput, access usecase.DocumentAccess) (usecase.SignedCopyTarget, error)
	Open(ctx context.Context, id uuid.UUID, access usecase.DocumentAccess) (usecase.DocumentFile, io.ReadCloser, error)
	PortalOpen(ctx context.Context, userID, id uuid.UUID) (usecase.DocumentFile, io.ReadCloser, error)
}

// SignedCopies porte les endpoints des exemplaires signes : le depot par
// l'admin (documents.manage, garde de la route), le remplacement, et les
// fichiers cote agence et cote portail.
type SignedCopies struct {
	svc SignedCopyService
}

// NewSignedCopies construit le handler.
func NewSignedCopies(svc SignedCopyService) *SignedCopies {
	return &SignedCopies{svc: svc}
}

// signedFile lit un fichier envoye sous le champ donne. A l'appelant de le
// fermer.
func signedFile(c fiber.Ctx, field string) (usecase.UploadedFile, io.Closer, error) {
	header, err := c.FormFile(field)
	if err != nil {
		return usecase.UploadedFile{}, nil, domain.ErrValidation.WithDetails(map[string]any{
			field: "Aucun fichier reçu sous le champ « " + field + " »",
		})
	}
	content, err := header.Open()
	if err != nil {
		return usecase.UploadedFile{}, nil, err
	}
	return usecase.UploadedFile{Filename: header.Filename, Content: content}, content, nil
}

// signedInput lit l'exemplaire (champ « file ») et ce qui le decrit.
func signedInput(c fiber.Ctx, field string) (usecase.SignedCopyInput, io.Closer, error) {
	actor, ok := middleware.UserIDFrom(c)
	if !ok {
		return usecase.SignedCopyInput{}, nil, domain.ErrUnauthorized
	}
	file, closer, err := signedFile(c, field)
	if err != nil {
		return usecase.SignedCopyInput{}, nil, err
	}
	return usecase.SignedCopyInput{
		File: file, SignedOn: c.FormValue("signed_on"), Channel: c.FormValue("channel"), Note: c.FormValue("note"),
		Actor: actor, IP: c.IP(), UserAgent: c.Get(fiber.HeaderUserAgent),
	}, closer, nil
}

// CreateDocument depose un document deja signe : l'original (« file ») et
// l'exemplaire signe (« signed_file ») d'un coup.
func (h *SignedCopies) CreateDocument(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}
	original, closer, err := signedFile(c, "file")
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	signed, signedCloser, err := signedInput(c, "signed_file")
	if err != nil {
		return err
	}
	defer func() { _ = signedCloser.Close() }()

	doc, err := h.svc.CreateSigned(c.Context(), usecase.CreateSignedDocumentInput{
		ProjectID: id, Kind: c.FormValue("kind"), Title: c.FormValue("title"), Original: original, Signed: signed,
	}, access)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(doc)
}

// SignVersion depose l'exemplaire signe d'une version de document.
func (h *SignedCopies) SignVersion(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}
	in, closer, err := signedInput(c, "file")
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()

	doc, err := h.svc.SignVersion(c.Context(), id, in, access)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(doc)
}

// SignAcceptance depose l'exemplaire signe d'un PV, avec l'issue qu'il porte.
// Les reserves arrivent en JSON dans le champ « reservations ».
func (h *SignedCopies) SignAcceptance(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}
	var reservations []usecase.ReservationInput
	if raw := strings.TrimSpace(c.FormValue("reservations")); raw != "" {
		if err := json.Unmarshal([]byte(raw), &reservations); err != nil {
			return domain.ErrValidation.WithDetails(map[string]any{"reservations": "Liste de réserves attendue, en JSON"})
		}
	}
	in, closer, err := signedInput(c, "file")
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()

	report, err := h.svc.SignAcceptance(c.Context(), id, usecase.SignAcceptanceInput{
		SignedCopyInput: in, Outcome: c.FormValue("outcome"), Reservations: reservations, Reason: c.FormValue("reason"),
	}, access)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(report)
}

// SignAmendment depose l'exemplaire signe d'un avenant, qui vaut acceptation.
func (h *SignedCopies) SignAmendment(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}
	in, closer, err := signedInput(c, "file")
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()

	amendment, err := h.svc.SignAmendment(c.Context(), id, in, access)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(amendment)
}

// Replace remplace un exemplaire depose par erreur, avec un motif.
func (h *SignedCopies) Replace(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}
	actor, ok := middleware.UserIDFrom(c)
	if !ok {
		return domain.ErrUnauthorized
	}
	file, closer, err := signedFile(c, "file")
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	otherClient, err := formFlag(c, "other_client")
	if err != nil {
		return err
	}

	target, err := h.svc.Replace(c.Context(), id, usecase.ReplaceSignedCopyInput{
		File: file, Note: c.FormValue("note"), Reason: c.FormValue("reason"), OtherClient: otherClient,
		Actor: actor, IP: c.IP(), UserAgent: c.Get(fiber.HeaderUserAgent),
	}, access)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(target)
}

// formFlag lit une case a cocher dans le corps multipart, jamais dans
// l'adresse (FormValue y cherche d'abord) : absente ou false, non ; true,
// oui. Une autre valeur, ou plusieurs, sont refusees : elle commande un
// effacement, elle ne se devine pas.
func formFlag(c fiber.Ctx, name string) (bool, error) {
	invalid := domain.ErrValidation.WithDetails(map[string]any{name: "Valeur attendue : true ou false"})
	form, err := c.MultipartForm()
	if err != nil {
		return false, invalid
	}
	values := form.Value[name]
	if len(values) > 1 {
		return false, invalid
	}
	value := ""
	if len(values) == 1 {
		value = strings.TrimSpace(values[0])
	}
	switch value {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	}
	return false, invalid
}

// Download sert le fichier d'un exemplaire, remplace compris.
func (h *SignedCopies) Download(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}
	file, content, err := h.svc.Open(c.Context(), id, access)
	if err != nil {
		return err
	}
	return sendDocument(c, file, content)
}

// PortalDownload sert l'exemplaire en vigueur d'une piece du client.
func (h *SignedCopies) PortalDownload(c fiber.Ctx) error {
	userID, err := caller(c)
	if err != nil {
		return err
	}
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	file, content, err := h.svc.PortalOpen(c.Context(), userID, id)
	if err != nil {
		return err
	}
	return sendDocument(c, file, content)
}
