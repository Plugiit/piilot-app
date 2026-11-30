package handler

import (
	"context"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/middleware"
	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// AmendmentService est le contrat des avenants.
type AmendmentService interface {
	CreateFromTicket(ctx context.Context, ticketID, actor uuid.UUID, access usecase.DocumentAccess) (usecase.AmendmentDetail, error)
	Get(ctx context.Context, id uuid.UUID, access usecase.DocumentAccess) (usecase.AmendmentDetail, error)
	Update(ctx context.Context, id uuid.UUID, in usecase.UpdateAmendmentInput, access usecase.DocumentAccess) (usecase.AmendmentDetail, error)
	Delete(ctx context.Context, id uuid.UUID) error
	Issue(ctx context.Context, id, actor uuid.UUID, access usecase.DocumentAccess) (usecase.AmendmentDetail, error)
	Withdraw(ctx context.Context, id uuid.UUID, access usecase.DocumentAccess) (usecase.AmendmentDetail, error)
	Apply(ctx context.Context, id, actor uuid.UUID, access usecase.DocumentAccess) (usecase.AmendmentDetail, error)

	PortalGet(ctx context.Context, userID, id uuid.UUID) (usecase.PortalAmendment, error)
	Decide(ctx context.Context, in usecase.AmendmentDecisionInput) (usecase.PortalAmendment, error)
}

// Amendments porte les endpoints des avenants : la creation depuis un ticket,
// l'ecran du back-office et la page du portail. Le montant et les heures
// suivent budgets.read, lu ici par documentAccess.
type Amendments struct {
	svc AmendmentService
}

// NewAmendments construit le handler.
func NewAmendments(svc AmendmentService) *Amendments {
	return &Amendments{svc: svc}
}

// Create ouvre un brouillon d'avenant sur un ticket d'evolution.
func (h *Amendments) Create(c fiber.Ctx) error {
	ticketID, err := pathUUID(c, "id")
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
	amendment, err := h.svc.CreateFromTicket(c.Context(), ticketID, actor, access)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(amendment)
}

// Get sert l'ecran d'un avenant.
func (h *Amendments) Get(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}
	amendment, err := h.svc.Get(c.Context(), id, access)
	if err != nil {
		return err
	}
	return c.JSON(amendment)
}

// Update modifie un brouillon.
func (h *Amendments) Update(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}
	var body struct {
		Title       *string  `json:"title"`
		Scope       *string  `json:"scope"`
		AmountCents *int64   `json:"amount_cents"`
		HoursAdded  *float64 `json:"hours_added"`
		DelayDays   *int     `json:"delay_days"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return domain.ErrValidation.WithCause(err)
	}
	amendment, err := h.svc.Update(c.Context(), id, usecase.UpdateAmendmentInput{
		Title: body.Title, Scope: body.Scope, AmountCents: body.AmountCents, HoursAdded: body.HoursAdded, DelayDays: body.DelayDays,
	}, access)
	if err != nil {
		return err
	}
	return c.JSON(amendment)
}

// Delete supprime un brouillon.
func (h *Amendments) Delete(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(c.Context(), id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// Issue emet un brouillon chiffre.
func (h *Amendments) Issue(c fiber.Ctx) error {
	return h.withActor(c, h.svc.Issue)
}

// Apply reporte un avenant accepte sur le projet.
func (h *Amendments) Apply(c fiber.Ctx) error {
	return h.withActor(c, h.svc.Apply)
}

// Withdraw retire un avenant emis sans reponse.
func (h *Amendments) Withdraw(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}
	amendment, err := h.svc.Withdraw(c.Context(), id, access)
	if err != nil {
		return err
	}
	return c.JSON(amendment)
}

func (h *Amendments) withActor(
	c fiber.Ctx, gesture func(context.Context, uuid.UUID, uuid.UUID, usecase.DocumentAccess) (usecase.AmendmentDetail, error),
) error {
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
	amendment, err := gesture(c.Context(), id, actor, access)
	if err != nil {
		return err
	}
	return c.JSON(amendment)
}

// PortalGet sert la page d'un avenant emis au client.
func (h *Amendments) PortalGet(c fiber.Ctx) error {
	userID, err := caller(c)
	if err != nil {
		return err
	}
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	amendment, err := h.svc.PortalGet(c.Context(), userID, id)
	if err != nil {
		return err
	}
	return c.JSON(amendment)
}

// Decide enregistre la reponse du client a un avenant.
func (h *Amendments) Decide(c fiber.Ctx) error {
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
		Reason    string `json:"reason"`
		Sha256    string `json:"sha256"`
		Statement string `json:"statement"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return domain.ErrValidation.WithCause(err)
	}
	amendment, err := h.svc.Decide(c.Context(), usecase.AmendmentDecisionInput{
		UserID: userID, AmendmentID: id, Decision: body.Decision, Reason: body.Reason,
		Sha256: body.Sha256, Statement: body.Statement, IP: c.IP(), UserAgent: c.Get(fiber.HeaderUserAgent),
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(amendment)
}
