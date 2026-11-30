package repository

import (
	"context"
	"log/slog"
	"time"
)

// Rythme de l'e-mail entrant.
const (
	// inboundTick : le rangement tourne toutes les dix secondes — un e-mail
	// pousse par webhook rejoint son ticket aussitot.
	inboundTick = 10 * time.Second
	// inboundPollEvery : la boite IMAP est relevee chaque minute, plus tot
	// quand un admin le demande.
	inboundPollEvery = time.Minute
)

// InboundWorker est ce que la tache attend du service de l'e-mail entrant.
type InboundWorker interface {
	PollDue(ctx context.Context, every time.Duration) bool
	PollIMAP(ctx context.Context) error
	ProcessPending(ctx context.Context)
}

// StartInboundMail releve la boite et range les e-mails recus. Tout se passe
// ici, hors de toute requete HTTP : c'est le seul endroit ou Piilot parle a
// un serveur IMAP.
func StartInboundMail(ctx context.Context, w InboundWorker, log *slog.Logger) {
	go every(ctx, inboundTick, func() {
		pollCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		if w.PollDue(pollCtx, inboundPollEvery) {
			if err := w.PollIMAP(pollCtx); err != nil {
				log.Warn("releve IMAP", "error", err)
			}
		}
		w.ProcessPending(pollCtx)
	})
}

// EvidencePurger est ce que la purge attend des documents de projet.
type EvidencePurger interface {
	PurgeEvidence(ctx context.Context) (int64, error)
}

// StartEvidencePurge retire chaque jour l'identite des accuses plus vieux
// que la duree de conservation des preuves. Rien quand la duree est nulle.
func StartEvidencePurge(ctx context.Context, p EvidencePurger, log *slog.Logger) {
	go every(ctx, 24*time.Hour, func() {
		purgeCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		n, err := p.PurgeEvidence(purgeCtx)
		if err != nil {
			log.Warn("purge des preuves", "error", err)
			return
		}
		if n > 0 {
			log.Info("accuses anonymises au terme de leur conservation", "lignes", n)
		}
	})
}

// AcceptanceWorker est ce que la tache de la recette attend des PV.
type AcceptanceWorker interface {
	RunAcceptance(ctx context.Context) (reminders, tacit, closures int, err error)
}

// acceptanceTick : la recette passe tous les quarts d'heure. Une relance ou
// une recette tacite n'ont pas besoin d'etre plus precises.
const acceptanceTick = 15 * time.Minute

// StartAcceptanceJob envoie les relances dues des PV de recette, declare
// reputes acceptes ceux qui en remplissent les conditions, et annonce les PV
// clos par la levee de leur derniere reserve.
func StartAcceptanceJob(ctx context.Context, w AcceptanceWorker, log *slog.Logger) {
	go every(ctx, acceptanceTick, func() {
		tickCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		reminders, tacit, closures, err := w.RunAcceptance(tickCtx)
		if err != nil {
			log.Warn("recette des PV", "error", err)
			return
		}
		if reminders+tacit+closures > 0 {
			log.Info("recette des PV", "relances", reminders, "tacites", tacit, "clotures", closures)
		}
	})
}

// AuditPurger est ce que la purge attend du journal d'audit.
type AuditPurger interface {
	Purge(ctx context.Context) (int64, error)
}

// StartAuditPurge efface chaque jour les lignes du journal d'audit plus
// vieilles que la retention.
func StartAuditPurge(ctx context.Context, p AuditPurger, log *slog.Logger) {
	go every(ctx, 24*time.Hour, func() {
		purgeCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		n, err := p.Purge(purgeCtx)
		if err != nil {
			log.Warn("purge du journal d'audit", "error", err)
			return
		}
		if n > 0 {
			log.Info("journal d'audit purge", "lignes", n)
		}
	})
}
