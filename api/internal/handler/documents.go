package handler

import (
	"bufio"
	"context"
	"fmt"
	"io"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/middleware"
	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// DocumentService est le contrat des documents de projet.
type DocumentService interface {
	ProjectDocuments(ctx context.Context, projectID uuid.UUID, access usecase.DocumentAccess, page int) (usecase.ProjectDocumentsPage, error)
	Create(ctx context.Context, in usecase.CreateDocumentInput, access usecase.DocumentAccess) (usecase.ProjectDocumentDetail, error)
	Get(ctx context.Context, documentID uuid.UUID, access usecase.DocumentAccess) (usecase.ProjectDocumentDetail, error)
	Update(ctx context.Context, documentID uuid.UUID, in usecase.UpdateDocumentInput, access usecase.DocumentAccess) (usecase.ProjectDocumentDetail, error)
	Delete(ctx context.Context, documentID uuid.UUID, access usecase.DocumentAccess) error
	AddVersion(ctx context.Context, documentID uuid.UUID, file usecase.UploadedFile, actor uuid.UUID, access usecase.DocumentAccess) (usecase.ProjectDocumentDetail, error)
	Publish(ctx context.Context, versionID, actor uuid.UUID, access usecase.DocumentAccess) (usecase.ProjectDocumentDetail, error)
	DeleteVersion(ctx context.Context, versionID uuid.UUID, access usecase.DocumentAccess) (usecase.ProjectDocumentDetail, error)
	OpenVersion(ctx context.Context, versionID uuid.UUID, access usecase.DocumentAccess) (usecase.DocumentFile, io.ReadCloser, error)
	Evidence(ctx context.Context, projectID uuid.UUID) (usecase.ProjectEvidence, error)
	WriteEvidence(w io.Writer, ev usecase.ProjectEvidence) error

	PortalDocument(ctx context.Context, userID, documentID uuid.UUID) (usecase.PortalDocumentDetail, error)
	PortalOpenVersion(ctx context.Context, userID, versionID uuid.UUID) (usecase.DocumentFile, io.ReadCloser, error)
	Acknowledge(ctx context.Context, in usecase.AcknowledgeInput) (usecase.PortalDocumentDetail, bool, error)
}

// Documents porte les endpoints des documents de projet : l'onglet du
// back-office et la page du portail.
type Documents struct {
	svc DocumentService
}

// NewDocuments construit le handler.
func NewDocuments(svc DocumentService) *Documents {
	return &Documents{svc: svc}
}

// documentAccess lit ce que l'appelant peut voir : les fichiers chiffres
// (budgets.read, D1) et le detail technique des accuses (documents.manage).
func documentAccess(c fiber.Ctx) (usecase.DocumentAccess, error) {
	commercial, err := middleware.Can(c, "budgets.read")
	if err != nil {
		return usecase.DocumentAccess{}, err
	}
	evidence, err := middleware.Can(c, "documents.manage")
	if err != nil {
		return usecase.DocumentAccess{}, err
	}
	return usecase.DocumentAccess{Commercial: commercial, Evidence: evidence}, nil
}

// ProjectList sert l'onglet Documents d'un projet.
func (h *Documents) ProjectList(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}

	page, err := h.svc.ProjectDocuments(c.Context(), id, access, queryInt(c, "page", 1))
	if err != nil {
		return err
	}

	return c.JSON(page)
}

// uploadedFile lit le fichier du champ « file ». A l'appelant de le fermer.
func uploadedFile(c fiber.Ctx) (usecase.UploadedFile, io.Closer, error) {
	header, err := c.FormFile("file")
	if err != nil {
		return usecase.UploadedFile{}, nil, domain.ErrValidation.WithDetails(map[string]any{
			"file": "Aucun fichier reçu sous le champ « file »",
		})
	}
	content, err := header.Open()
	if err != nil {
		return usecase.UploadedFile{}, nil, fmt.Errorf("lecture du fichier envoye : %w", err)
	}

	return usecase.UploadedFile{Filename: header.Filename, Content: content}, content, nil
}

// Create depose un document et son premier brouillon.
func (h *Documents) Create(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	actor, ok := middleware.UserIDFrom(c)
	if !ok {
		return domain.ErrUnauthorized
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}

	file, closer, err := uploadedFile(c)
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()

	doc, err := h.svc.Create(c.Context(), usecase.CreateDocumentInput{
		ProjectID: id, Kind: c.FormValue("kind"), Title: c.FormValue("title"), Expects: c.FormValue("expects"),
		File: file, Actor: actor,
	}, access)
	if err != nil {
		return err
	}

	return c.Status(fiber.StatusCreated).JSON(doc)
}

// Get sert le panneau d'un document.
func (h *Documents) Get(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}

	doc, err := h.svc.Get(c.Context(), id, access)
	if err != nil {
		return err
	}

	return c.JSON(doc)
}

// Update renomme un document, ou change ce qu'il attend avant publication.
func (h *Documents) Update(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}

	var body struct {
		Title   *string `json:"title"`
		Expects *string `json:"expects"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return domain.ErrValidation.WithCause(err)
	}

	doc, err := h.svc.Update(c.Context(), id, usecase.UpdateDocumentInput{Title: body.Title, Expects: body.Expects}, access)
	if err != nil {
		return err
	}

	return c.JSON(doc)
}

// Delete supprime un document jamais publie.
func (h *Documents) Delete(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}

	if err := h.svc.Delete(c.Context(), id, access); err != nil {
		return err
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// AddVersion depose un nouveau brouillon.
func (h *Documents) AddVersion(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	actor, ok := middleware.UserIDFrom(c)
	if !ok {
		return domain.ErrUnauthorized
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}

	file, closer, err := uploadedFile(c)
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()

	doc, err := h.svc.AddVersion(c.Context(), id, file, actor, access)
	if err != nil {
		return err
	}

	return c.Status(fiber.StatusCreated).JSON(doc)
}

// Publish publie un brouillon.
func (h *Documents) Publish(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	actor, ok := middleware.UserIDFrom(c)
	if !ok {
		return domain.ErrUnauthorized
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}

	doc, err := h.svc.Publish(c.Context(), id, actor, access)
	if err != nil {
		return err
	}

	return c.JSON(doc)
}

// DeleteVersion jette un brouillon.
func (h *Documents) DeleteVersion(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}

	doc, err := h.svc.DeleteVersion(c.Context(), id, access)
	if err != nil {
		return err
	}

	return c.JSON(doc)
}

// sendDocument ecrit un PDF depose.
//
// En piece jointe et sous une politique « sandbox » : le fichier vient d'un
// tiers, et un PDF peut porter du script. `nosniff` empeche le navigateur de
// lui deviner un type plus permissif.
func sendDocument(c fiber.Ctx, file usecase.DocumentFile, content io.ReadCloser) error {
	c.Set(fiber.HeaderContentType, "application/pdf")
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set("Content-Security-Policy", "sandbox")
	c.Set(fiber.HeaderContentDisposition, contentDisposition(file.Filename))

	// Fiber referme le lecteur une fois le corps ecrit : voir
	// Projects.DownloadFile.
	return c.SendStream(content, int(file.SizeBytes))
}

// Download sert le fichier d'une version, brouillon compris.
func (h *Documents) Download(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}

	file, content, err := h.svc.OpenVersion(c.Context(), id, access)
	if err != nil {
		return err
	}

	return sendDocument(c, file, content)
}

// Evidence sert le dossier de preuve d'un projet, en archive zip ecrite en
// flux. Les lignes sont lues avant de repondre : une erreur de lecture rend
// encore un code d'erreur, pas une archive tronquee.
func (h *Documents) Evidence(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}

	ev, err := h.svc.Evidence(c.Context(), id)
	if err != nil {
		return err
	}

	c.Set(fiber.HeaderContentType, "application/zip")
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set(fiber.HeaderContentDisposition, contentDisposition(ev.Filename()))

	return c.SendStreamWriter(func(w *bufio.Writer) {
		// L'en-tete est parti : une erreur ici ne peut plus changer le code
		// de reponse. L'archive arrive incomplete, et le zip ne s'ouvre pas.
		_ = h.svc.WriteEvidence(w, ev)
		_ = w.Flush()
	})
}

// PortalGet sert la page d'un document sur le portail.
func (h *Documents) PortalGet(c fiber.Ctx) error {
	userID, err := caller(c)
	if err != nil {
		return err
	}
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}

	doc, err := h.svc.PortalDocument(c.Context(), userID, id)
	if err != nil {
		return err
	}

	return c.JSON(doc)
}

// PortalDownload sert le fichier d'une version publiee au client.
func (h *Documents) PortalDownload(c fiber.Ctx) error {
	userID, err := caller(c)
	if err != nil {
		return err
	}
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}

	file, content, err := h.svc.PortalOpenVersion(c.Context(), userID, id)
	if err != nil {
		return err
	}

	return sendDocument(c, file, content)
}

// Acknowledge enregistre « lu » ou « accepte » sur une version. 201 quand
// l'accuse vient d'etre cree, 200 quand il existait deja.
func (h *Documents) Acknowledge(c fiber.Ctx) error {
	userID, err := caller(c)
	if err != nil {
		return err
	}
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}

	var body struct {
		Decision  string `json:"decision"`
		Sha256    string `json:"sha256"`
		Statement string `json:"statement"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return domain.ErrValidation.WithCause(err)
	}

	doc, created, err := h.svc.Acknowledge(c.Context(), usecase.AcknowledgeInput{
		UserID: userID, VersionID: id, Decision: body.Decision, Sha256: body.Sha256, Statement: body.Statement,
		IP: c.IP(), UserAgent: c.Get(fiber.HeaderUserAgent),
	})
	if err != nil {
		return err
	}

	status := fiber.StatusOK
	if created {
		status = fiber.StatusCreated
	}

	return c.Status(status).JSON(doc)
}
