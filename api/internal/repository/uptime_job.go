package repository

import (
	"context"
	"log/slog"
	"time"
)

// uptimeTick : la tache regarde toutes les quinze secondes s'il faut
// relever. L'intervalle reel (1 a 5 minutes) se regle dans le module ; une
// demande « Tester » est servie au tick suivant.
const uptimeTick = 15 * time.Second

// UptimeWorker est ce que la tache attend du module de disponibilite.
type UptimeWorker interface {
	PollDue(ctx context.Context) bool
	Poll(ctx context.Context) error
	AlertIncidents(ctx context.Context) error
}

// StartUptime releve le service de surveillance. C'est le seul endroit ou
// Piilot l'appelle : les ecrans lisent ce que la releve a ecrit.
//
// Chaque passage previent aussi l'equipe des incidents ouverts depuis le
// precedent, par le webhook ou par la releve : une panne se sait en quinze
// secondes, sans que le webhook ait a ecrire l'alerte lui-meme.
func StartUptime(ctx context.Context, w UptimeWorker, log *slog.Logger) {
	go every(ctx, uptimeTick, func() {
		pollCtx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if w.PollDue(pollCtx) {
			if err := w.Poll(pollCtx); err != nil {
				log.Warn("releve de disponibilite", "error", err)
			}
		}
		if err := w.AlertIncidents(pollCtx); err != nil {
			log.Warn("alerte des incidents", "error", err)
		}
	})
}
