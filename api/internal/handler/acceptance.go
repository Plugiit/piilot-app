package handler

import (
	"context"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/middleware"
	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// AcceptanceService est le contrat des PV de recette.
type AcceptanceService interface {
	Settings(ctx context.Context) (usecase.DocumentSettings, error)
	UpdateSettings(ctx context.Context, in usecase.AcceptanceTerms) (usecase.DocumentSettings, error)
	Create(ctx context.Context, in usecase.CreateAcceptanceInput, access usecase.DocumentAccess) (usecase.AcceptanceReportDetail, error)
	Get(ctx context.Context, id uuid.UUID, access usecase.DocumentAccess) (usecase.AcceptanceReportDetail, error)
	Update(ctx context.Context, id uuid.UUID, in usecase.UpdateAcceptanceInput, access usecase.DocumentAccess) (usecase.AcceptanceReportDetail, error)
	Issue(ctx context.Context, id, actor uuid.UUID, access usecase.DocumentAccess) (usecase.AcceptanceReportDetail, error)
	Delete(ctx context.Context, id uuid.UUID) error

	PortalGet(ctx context.Context, userID, id uuid.UUID) (usecase.PortalAcceptanceReport, error)
	Decide(ctx context.Context, in usecase.AcceptanceDecisionInput) (usecase.PortalAcceptanceReport, error)
}

// Acceptance porte les endpoints des PV de recette : l'ecran du back-office,
// les reglages et la page du portail.
type Acceptance struct {
	svc AcceptanceService
}

// NewAcceptance construit le handler.
func NewAcceptance(svc AcceptanceService) *Acceptance {
	return &Acceptance{svc: svc}
}

// termsBody : les conditions d'un PV ou des reglages.
type termsBody struct {
	ReminderDays   []int `json:"reminder_days"`
	TacitAfterDays int   `json:"tacit_after_days"`
	WarrantyMonths int   `json:"warranty_months"`
}

// Settings sert les reglages de la recette.
func (h *Acceptance) Settings(c fiber.Ctx) error {
	settings, err := h.svc.Settings(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(settings)
}

// UpdateSettings remplace les reglages de la recette.
func (h *Acceptance) UpdateSettings(c fiber.Ctx) error {
	var body termsBody
	if err := c.Bind().Body(&body); err != nil {
		return domain.ErrValidation.WithCause(err)
	}
	settings, err := h.svc.UpdateSettings(c.Context(), usecase.AcceptanceTerms{
		ReminderDays: body.ReminderDays, TacitAfterDays: body.TacitAfterDays, WarrantyMonths: body.WarrantyMonths,
	})
	if err != nil {
		return err
	}
	return c.JSON(settings)
}

// Create ouvre un brouillon de PV sur un projet.
func (h *Acceptance) Create(c fiber.Ctx) error {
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

	var body struct {
		Title string `json:"title"`
	}
	// Le corps est facultatif : sans titre, le PV prend le titre par defaut.
	if len(c.Body()) > 0 {
		if err := c.Bind().Body(&body); err != nil {
			return domain.ErrValidation.WithCause(err)
		}
	}

	report, err := h.svc.Create(c.Context(), usecase.CreateAcceptanceInput{ProjectID: id, Title: body.Title, Actor: actor}, access)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(report)
}

// Get sert l'ecran d'un PV.
func (h *Acceptance) Get(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}
	report, err := h.svc.Get(c.Context(), id, access)
	if err != nil {
		return err
	}
	return c.JSON(report)
}

// Update modifie un brouillon : titre, notes, conditions, livrables.
func (h *Acceptance) Update(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	access, err := documentAccess(c)
	if err != nil {
		return err
	}

	var body struct {
		Title          *string      `json:"title"`
		Notes          *string      `json:"notes"`
		ReminderDays   *[]int       `json:"reminder_days"`
		TacitAfterDays *int         `json:"tacit_after_days"`
		WarrantyMonths *int         `json:"warranty_months"`
		Deliverables   *[]uuid.UUID `json:"deliverable_ids"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return domain.ErrValidation.WithCause(err)
	}

	report, err := h.svc.Update(c.Context(), id, usecase.UpdateAcceptanceInput{
		Title: body.Title, Notes: body.Notes, ReminderDays: body.ReminderDays,
		TacitAfterDays: body.TacitAfterDays, WarrantyMonths: body.WarrantyMonths, Items: body.Deliverables,
	}, access)
	if err != nil {
		return err
	}
	return c.JSON(report)
}

// Issue emet un brouillon.
func (h *Acceptance) Issue(c fiber.Ctx) error {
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
	report, err := h.svc.Issue(c.Context(), id, actor, access)
	if err != nil {
		return err
	}
	return c.JSON(report)
}

// Delete supprime un brouillon.
func (h *Acceptance) Delete(c fiber.Ctx) error {
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(c.Context(), id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// PortalGet sert la page d'un PV emis au client.
func (h *Acceptance) PortalGet(c fiber.Ctx) error {
	userID, err := caller(c)
	if err != nil {
		return err
	}
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}
	report, err := h.svc.PortalGet(c.Context(), userID, id)
	if err != nil {
		return err
	}
	return c.JSON(report)
}

// Decide enregistre la reponse du client a un PV.
func (h *Acceptance) Decide(c fiber.Ctx) error {
	userID, err := caller(c)
	if err != nil {
		return err
	}
	id, err := pathUUID(c, "id")
	if err != nil {
		return err
	}

	var body struct {
		Outcome      string                     `json:"outcome"`
		Reservations []usecase.ReservationInput `json:"reservations"`
		Reason       string                     `json:"reason"`
		Sha256       string                     `json:"sha256"`
		Statement    string                     `json:"statement"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return domain.ErrValidation.WithCause(err)
	}

	report, err := h.svc.Decide(c.Context(), usecase.AcceptanceDecisionInput{
		UserID: userID, ReportID: id, Outcome: body.Outcome, Reservations: body.Reservations, Reason: body.Reason,
		Sha256: body.Sha256, Statement: body.Statement, IP: c.IP(), UserAgent: c.Get(fiber.HeaderUserAgent),
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(report)
}
