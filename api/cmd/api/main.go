// Commande api : point d'entree du backend Piilot.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	netmail "net/mail"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"github.com/gofiber/fiber/v3/middleware/logger"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/joho/godotenv"

	"github.com/plugiit/piilot-app/api/internal/claude"
	"github.com/plugiit/piilot-app/api/internal/config"
	"github.com/plugiit/piilot-app/api/internal/githubactions"
	"github.com/plugiit/piilot-app/api/internal/handler"
	"github.com/plugiit/piilot-app/api/internal/mail"
	"github.com/plugiit/piilot-app/api/internal/middleware"
	"github.com/plugiit/piilot-app/api/internal/rdap"
	"github.com/plugiit/piilot-app/api/internal/repository"
	"github.com/plugiit/piilot-app/api/internal/repository/db"
	"github.com/plugiit/piilot-app/api/internal/security"
	"github.com/plugiit/piilot-app/api/internal/spaces"
	"github.com/plugiit/piilot-app/api/internal/storage"
	"github.com/plugiit/piilot-app/api/internal/usecase"
	"github.com/plugiit/piilot-app/api/internal/zone"
)

// Injectes au build via -ldflags (voir Dockerfile et Makefile).
var (
	version = "dev"
	commit  = "none"
)

func main() {
	// En local uniquement : en conteneur, les variables viennent de Coolify.
	_ = godotenv.Load()

	log := newLogger()

	cfg, err := config.Load()
	if err != nil {
		log.Error("configuration invalide", "error", err)
		os.Exit(1)
	}

	if err := run(cfg, log); err != nil {
		// La version dans le log d'arret : c'est la premiere chose a verifier
		// quand le demarrage echoue sur le schema.
		log.Error("arret sur erreur", "error", err, "version", version)
		os.Exit(1)
	}
}

func run(cfg config.Config, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Les migrations tournent avant l'ouverture du pool applicatif : si le
	// schema ne peut pas etre amene a jour, le conteneur echoue au demarrage et
	// Coolify garde la version precedente en ligne.
	if cfg.RunMigrations {
		if err := repository.Migrate(cfg.DatabaseURL, log); err != nil {
			return err
		}
	}

	pool, err := repository.NewPool(ctx, cfg.DatabaseURL, repository.DefaultPoolConfig())
	if err != nil {
		return err
	}
	defer pool.Close()

	// Le fuseau de l'agence : pour le Go, et recopie en base pour les
	// declencheurs qui datent un agregat.
	zone.Set(cfg.Timezone)
	if err := db.New(pool).SetAppTimezone(ctx, cfg.Timezone.String()); err != nil {
		return fmt.Errorf("fuseau de l'agence : %w", err)
	}

	rdb, err := repository.NewRedis(ctx, cfg.RedisURL)
	if err != nil {
		return err
	}
	defer func() { _ = rdb.Close() }()

	app := newApp(cfg, log)

	signer := security.NewTokenSigner(cfg.JWTSecret, "piilot-api")
	files, err := storage.NewLocal(cfg.FilesDir)
	if err != nil {
		return err
	}

	// Une photo de profil se borne plus serre qu'une piece jointe : elle est
	// relue a chaque affichage de liste, et deux megaoctets suffisent largement
	// a un portrait.
	authService := usecase.NewAuthService(
		pool, signer, cfg.AccessTTL, cfg.RefreshTTL, files, 2*(1<<20),
	)

	sender := mail.SMTP{
		Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword,
		From: cfg.SMTPFrom, Security: cfg.SMTPSecurity,
	}
	if err := sender.Validate(); err != nil {
		return err
	}
	// Liens des e-mails (invitations, reinitialisations) : adresse publique de
	// l'application, et envoi actif seulement avec un serveur SMTP.
	authService.SetLinks(cfg.URLFor(spaces.Auth), sender.Configured())

	projectService := usecase.NewProjectService(pool, files, cfg.MaxUploadMiB*(1<<20))
	// Le bus porte les notifications jusqu'aux flux ouverts ; le service les
	// ecrit et les relit.
	notifyBus := repository.NewNotifyBus(rdb)
	notificationService := usecase.NewNotificationService(pool, notifyBus)

	taskService := usecase.NewTaskService(pool, files, cfg.MaxUploadMiB*(1<<20), notifyBus)
	// Un seul service des livrables pour le back-office et le portail : la
	// decision du client passe par les memes notifications et le meme journal.
	deliverableService := usecase.NewDeliverableService(pool, notifyBus)
	deliverableService.SetMail(cfg.URLFor(spaces.Client), sender.Configured())
	// Les liens « Valider » et « Faire un retour » des e-mails de depot sont
	// signes avec une cle derivee du secret des jetons.
	deliverableService.SetLinkSecret(cfg.JWTSecret)
	ticketService := usecase.NewTicketService(pool, notifyBus)
	ticketService.SetMail(cfg.URLFor(spaces.Client), cfg.URLFor(spaces.Team), cfg.URLFor(spaces.Admin), sender.Configured())
	// Les e-mails des tickets portent une adresse de reponse signee : la
	// reponse du client rejoint le ticket.
	ticketService.SetThreading(cfg.JWTSecret, cfg.Inbound.Address)
	inboundService := usecase.NewInboundService(
		pool, ticketService, files, cfg.MaxUploadMiB*(1<<20), notifyBus, cfg.Inbound, cfg.JWTSecret,
		cfg.URLFor(spaces.Team), smtpFromAddress(cfg.SMTPFrom), log,
	)
	auditService := usecase.NewAuditService(pool, cfg.AuditRetention)
	dataImportService := usecase.NewDataImportService(pool, files, cfg.ImportMaxMiB*(1<<20), cfg.ImportMaxRows, log)
	dataImportService.SetFileTTL(cfg.ImportFileTTL)
	reportService := usecase.NewReportService(pool, cfg.URLFor(spaces.Client), sender.Configured(), log)
	siteSourcesService := usecase.NewSiteSourcesService(pool, rdap.New(), cfg.URLFor(spaces.Team), sender.Configured(), log)
	siteUpdateService := usecase.NewSiteUpdateService(pool, githubactions.New(), cfg.JWTSecret, cfg.URLFor(spaces.Team), sender.Configured(), log)
	analyticsService := usecase.NewAnalyticsService(pool, cfg.Analytics, cfg.JWTSecret, log)
	uptimeService := usecase.NewUptimeService(pool, cfg.Uptime, cfg.JWTSecret, cfg.URLFor(spaces.Team), sender.Configured(), log)
	gitSyncService := usecase.NewGitSyncService(pool, cfg.JWTSecret, log)
	coolifyService := usecase.NewCoolifyService(pool, cfg.Coolify, cfg.JWTSecret, log)
	portalService := usecase.NewPortalService(pool, files, cfg.MaxUploadMiB*(1<<20), deliverableService, ticketService)
	// Documents de projet : le client est prevenu d'une publication et recoit
	// le recu de son acceptation, par la meme file d'envoi.
	documentService := usecase.NewDocumentService(pool, files, cfg.MaxUploadMiB*(1<<20), notifyBus, cfg.EvidenceRetention)
	documentService.SetMail(cfg.URLFor(spaces.Client), sender.Configured())
	acceptanceService := usecase.NewAcceptanceService(pool, files, ticketService, notifyBus)
	acceptanceService.SetMail(cfg.URLFor(spaces.Client), sender.Configured())
	amendmentService := usecase.NewAmendmentService(pool, notifyBus)
	amendmentService.SetMail(cfg.URLFor(spaces.Client), sender.Configured())
	// Exemplaires signes hors plateforme : deposes par l'admin, ils publient
	// ou emettent la piece au besoin, sans e-mail au client.
	signedCopyService := usecase.NewSignedCopyService(pool, documentService, acceptanceService, amendmentService, notifyBus, log)
	portalService.SetLinkSecret(cfg.JWTSecret)

	// Le bot Discord : ses cles, la liaison des comptes et le flux qu'il relit.
	// Les codes de liaison sont haches sous une cle derivee du secret des jetons.
	discordService := usecase.NewDiscordService(pool, cfg.JWTSecret)
	rgpdErasureService := usecase.NewRgpdErasureService(pool, files, discordService, cfg.RgpdErasureGrace, cfg.RgpdInactiveAfter, log)
	rgpdErasureService.SetNotice(cfg.URLFor(spaces.Auth), sender.Configured())
	rgpdErasureService.SetEvidenceRetention(cfg.EvidenceRetention)
	rgpdExportService := usecase.NewRgpdExportService(pool, files, discordService, cfg.RgpdExportTTL, cfg.RgpdExportMaxMiB*(1<<20), log)
	botEventService := usecase.NewBotEventService(pool)
	guard := middleware.NewGuard(signer, authService)
	guard.SetBotKeys(usecase.NewBotKeyService(pool))

	clientService := usecase.NewClientService(pool)
	timeEntries := usecase.NewTimeEntryService(pool)
	milestoneService := usecase.NewMilestoneService(pool)
	// Les webhooks GitHub et GitLab : l'adresse publique du back-office est
	// celle qu'ils appellent.
	gitService := usecase.NewGitService(pool, ticketService, milestoneService, cfg.GitWebhookSecret, cfg.URLFor(spaces.Team), log)
	contactService := usecase.NewContactService(pool)

	// Connecteur Claude : Piilot autorise Claude (OAuth 2.1) et lui sert ses
	// outils sur /mcp. L'emetteur et la ressource vivent sur l'espace de
	// connexion, la ou le compte consent.
	oauthService := usecase.NewOAuthService(pool, usecase.NewOAuthConfig(cfg.URLFor(spaces.Auth)))
	claudeServer := claude.New(claude.Config{
		Resource:         oauthService.Config().Resource,
		ResourceMetadata: oauthService.Config().Issuer + "/.well-known/oauth-protected-resource/mcp",
		// Claude n'envoie pas d'origine ; un navigateur, seulement celle de
		// l'emetteur.
		Origins: []string{oauthService.Config().Issuer},
		Version: version,
		Auth:    oauthService,
		Signer:  signer,
		Limiter: repository.NewRateLimiter(rdb),
		Log:     log,
	})

	cookies := handler.CookieConfig{
		Domain: cfg.CookieDomain,
		// Secure partout sauf en developpement : en local l'API est servie en
		// clair sur localhost, ou un cookie Secure ne serait jamais renvoye.
		Secure: !cfg.IsDevelopment(),
	}

	health := handler.NewHealth(pool, rdb, handler.BuildInfo{Version: version, Commit: commit})

	handler.Register(app, handler.Deps{
		Health:   health,
		Auth:     handler.NewAuth(authService, cookies, repository.NewRateLimiter(rdb), log),
		Projects: handler.NewProjects(projectService),
		Tasks:    handler.NewTasks(taskService),
		Clients:  handler.NewClients(clientService),
		Contacts: handler.NewContacts(contactService),

		Notifications: handler.NewNotifications(notificationService, notifyBus),
		Tickets:       handler.NewTickets(ticketService),
		Deliverables:  handler.NewDeliverables(deliverableService),
		Documents:     handler.NewDocuments(documentService),
		Acceptance:    handler.NewAcceptance(acceptanceService),
		Amendments:    handler.NewAmendments(amendmentService),
		SignedCopies:  handler.NewSignedCopies(signedCopyService),
		Portal:        handler.NewPortal(portalService),
		Services:      handler.NewServices(usecase.NewServiceService(pool)),
		SidebarApps:   handler.NewSidebarApps(usecase.NewSidebarAppService(pool, files)),
		TimeEntries:   handler.NewTimeEntries(timeEntries),
		Timer:         handler.NewTimer(usecase.NewTimerService(pool, timeEntries)),
		Git:           handler.NewGit(gitService),
		TimeReports:   handler.NewTimeReports(usecase.NewTimeReportService(pool)),
		Accounts:      handler.NewAccounts(usecase.NewAccountService(pool, cfg.URLFor(spaces.Auth), sender.Configured())),
		AuthLinks:     handler.NewAuthLinks(authService, cookies, repository.NewRateLimiter(rdb), log),
		MyWork:        handler.NewMyWork(usecase.NewMyWorkService(pool)),
		Search:        handler.NewSearch(usecase.NewSearchService(pool)),
		Milestones:    handler.NewMilestones(milestoneService),
		Templates:     handler.NewProjectTemplates(usecase.NewProjectTemplateService(pool)),
		Interactions:  handler.NewInteractions(usecase.NewInteractionService(pool)),
		Updates:       handler.NewUpdates(usecase.NewUpdateService(pool, version, cfg.UpdateCheck)),
		Backups:       handler.NewBackups(usecase.NewBackupService(pool, cfg.BackupStaleAfter)),
		Inbound:       handler.NewInbound(inboundService),
		Uptime:        handler.NewUptime(uptimeService),
		Coolify:       handler.NewCoolify(coolifyService),
		GitSync:       handler.NewGitSync(gitSyncService),
		Analytics:     handler.NewAnalytics(analyticsService),
		Maintenance:   handler.NewMaintenance(usecase.NewMaintenanceService(pool)),
		Reports:       handler.NewReports(reportService),
		SiteSources:   handler.NewSiteSources(siteSourcesService),
		SiteUpdates:   handler.NewSiteUpdates(siteUpdateService),
		Modules:       handler.NewModules(uptimeService, coolifyService, analyticsService),
		ClientSites:   handler.NewClientSites(analyticsService, uptimeService),
		Replies:       handler.NewReplyTemplates(usecase.NewReplyTemplateService(pool)),
		Audit:         handler.NewAudit(auditService, log),
		Rgpd:          handler.NewRgpd(rgpdExportService, rgpdErasureService),
		DataImport:    handler.NewDataImport(dataImportService, usecase.NewDataExportService(db.New(pool))),
		Discord:       handler.NewDiscord(discordService, repository.NewRateLimiter(rdb)),
		BotEvents:     handler.NewBotEvents(botEventService),
		OAuth:         handler.NewOAuth(oauthService, repository.NewRateLimiter(rdb), cookies.Secure, log),
		Claude:        claudeServer,
		Guard:         guard,
	})

	// Le front, en dernier : il ne recoit que ce qu'aucune route d'API n'a pris.
	if cfg.StaticDir != "" {
		if err := handler.RegisterSPA(app, cfg.StaticDir, cfg.Spaces); err != nil {
			return err
		}
	}

	// Les outils de Claude rappellent les routes de l'application : ils ne
	// recoivent le routeur qu'une fois tout monte, avant d'ecouter.
	claudeServer.SetRouter(app.Handler())

	// Purge des jetons expires en tache de fond. S'arrete avec le contexte,
	// donc au premier signal d'arret.
	repository.StartRefreshTokenPurge(ctx, pool, log)

	// Recuperation des logos d'apps depuis leur adresse. En tache de fond et
	// jamais dans le cycle d'une requete : c'est le seul endroit du projet qui
	// sort vers un serveur tiers, et un ecran ne doit pas l'attendre.
	repository.StartFaviconFetch(ctx, pool, files, log)

	// Verification des nouvelles versions. Memes raisons que les logos : GitHub
	// est un serveur tiers, un ecran ne l'attend pas. Les mises a jour, elles,
	// sont executees par l'updater, un conteneur a part (cmd/updater).
	// Envoi des e-mails de la file. Sans serveur SMTP, rien n'y entre : les
	// liens se copient depuis l'ecran des comptes.
	if sender.Configured() {
		repository.StartMailOutbox(ctx, pool, sender, log)
		// Relance des livrables sans reponse : meme file d'envoi.
		repository.StartDeliverableReminders(ctx, pool, cfg.URLFor(spaces.Client), cfg.DeliverableReminderAfter, log)
	} else {
		log.Info("envoi d'e-mails desactive : SMTP_HOST non renseigne")
	}

	if cfg.UpdateCheck {
		repository.StartReleaseCheck(ctx, pool, cfg.UpdateRepository, version, cfg.UpdateCheckInterval, log)
	}

	// Surveillance des sauvegardes : la commande backup (cmd/backup) les fait
	// et les journalise, l'API previent les admins quand elles manquent.
	repository.StartBackupWatch(ctx, pool, cfg.BackupStaleAfter, log)

	// E-mail entrant : releve IMAP et rangement des e-mails recus, quel que
	// soit leur chemin. Purge quotidienne du journal d'audit.
	repository.StartInboundMail(ctx, inboundService, log)
	repository.StartAuditPurge(ctx, auditService, log)
	// Conservation des preuves : au-dela, les accuses perdent l'identite de
	// qui les a donnes, et gardent ce qu'ils prouvent.
	repository.StartEvidencePurge(ctx, documentService, log)
	// Recette des PV : relances, recette tacite, annonce des clotures.
	repository.StartAcceptanceJob(ctx, acceptanceService, log)
	// Imports CSV en file : traites ici, jamais dans la requete.
	repository.StartImports(ctx, dataImportService, log)
	// Exports RGPD en file, et archives expirees : meme principe.
	repository.StartRGPD(ctx, rgpdExportService, rgpdErasureService, log)
	// Disponibilite des sites : releve du service de surveillance.
	repository.StartUptime(ctx, uptimeService, log)
	// Deploiements : releve des applications de Coolify.
	repository.StartCoolify(ctx, coolifyService, log)
	// Rattrapage Git : les pull requests fusionnees que le webhook a manquees.
	repository.StartGitSync(ctx, gitSyncService, log)
	// Statistiques des sites : cache, visiteurs du moment, photos du mois.
	repository.StartAnalytics(ctx, analyticsService, log)
	// Rapports mensuels : brouillons le 1er, envoi automatique s'il est regle.
	repository.StartReports(ctx, reportService, log)
	// Sauvegardes et domaines des sites : le silence d'une source alerte.
	repository.StartSiteSources(ctx, siteSourcesService, log)
	// Mises a jour des sites : la CI fait le travail, Piilot la commande et
	// surveille son compte rendu.
	repository.StartSiteUpdates(ctx, siteUpdateService, log)
	// Bot Discord : codes de liaison expires et vieux evenements du flux.
	repository.StartBotPurge(ctx, log, discordService, botEventService)
	// Demandes, codes et jetons expires du connecteur Claude.
	repository.StartHourlyPurge(ctx, log, "connexions de Claude", oauthService)

	// Le serveur tourne dans sa goroutine pour que main puisse attendre le
	// signal d'arret et fermer proprement les connexions en cours.
	errCh := make(chan error, 1)
	go func() {
		log.Info("api demarree", "addr", cfg.Addr(), "env", cfg.Env, "version", version)
		if err := app.Listen(cfg.Addr(), fiber.ListenConfig{DisableStartupMessage: true}); err != nil {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		log.Info("arret demande, fermeture en cours", "drain", cfg.DrainDelay, "timeout", cfg.ShutdownTimeout)
	}

	// Avant de fermer, l'instance se declare en arret et continue de servir :
	// la passerelle, qui la sonde chaque seconde, a le temps de l'ecarter et
	// d'envoyer les nouvelles requetes a l'autre instance. Fermer d'emblee
	// ferait echouer celles qui arrivent entre la fermeture et ce constat.
	health.Drain()
	time.Sleep(cfg.DrainDelay)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := app.ShutdownWithContext(shutdownCtx); err != nil {
		return err
	}

	log.Info("arret propre")

	return nil
}

func newApp(cfg config.Config, log *slog.Logger) *fiber.App {
	app := fiber.New(fiber.Config{
		AppName:      "piilot-api",
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		ErrorHandler: middleware.ErrorHandler(log),
		// Le plafond du serveur suit celui des pieces jointes, avec un Mo de
		// marge pour l'enveloppe multipart. Sans ce reglage, Fiber refuserait
		// a 4 Mo par defaut, bien avant la limite annoncee a l'utilisateur.
		// Deux fois : un document deja signe arrive avec son original et son
		// exemplaire dans une seule requete (1.7.2). Chaque fichier reste
		// plafonne a MAX_UPLOAD_MIB a l'ecriture.
		BodyLimit: int(2*cfg.MaxUploadMiB+1) * (1 << 20),
		// L'application est toujours derriere un proxy : la passerelle de
		// Piilot, celui de Coolify, ou celui que l'on met devant. L'adresse
		// de l'appelant se lit donc dans X-Forwarded-For, mais seulement
		// quand la requete vient d'un reseau prive — un appelant direct ne
		// peut pas s'inventer une adresse pour echapper a la limite de
		// tentatives de connexion.
		TrustProxy: true,
		TrustProxyConfig: fiber.TrustProxyConfig{
			Loopback: true,
			Private:  true,
		},
		ProxyHeader: fiber.HeaderXForwardedFor,
		// X-Forwarded-For porte une liste : la premiere adresse valide est
		// celle de l'appelant.
		EnableIPValidation: true,
	})

	app.Use(requestid.New())
	app.Use(recover.New())

	if cfg.IsDevelopment() {
		app.Use(logger.New())
	}

	// En production le front est servi par ce meme binaire, donc same-origin :
	// CORS ne s'applique pas. Il ne sert que si le front vit sur une autre
	// origine, et s'authentifie alors par cookie httpOnly : CORS avec
	// credentials, et une liste d'origines explicite — un wildcard est refuse
	// par les navigateurs des que AllowCredentials est actif.
	app.Use(cors.New(cors.Config{
		AllowOrigins:     allowedOrigins(cfg),
		AllowMethods:     middleware.AllowedMethods,
		AllowHeaders:     []string{fiber.HeaderContentType, fiber.HeaderAccept, "X-Requested-With"},
		AllowCredentials: true,
		MaxAge:           int((12 * time.Hour).Seconds()),
	}))

	return app
}

// newLogger emet du JSON structure, lisible par Loki ou par les logs Coolify.
func newLogger() *slog.Logger {
	level := slog.LevelInfo
	if os.Getenv("LOG_LEVEL") == "debug" {
		level = slog.LevelDebug
	}

	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}

// allowedOrigins : les origines de l'admin, plus les quatre domaines en mode
// multi-domaines. Chaque domaine sert son front et l'API, donc ses appels
// sont de meme origine ; les ajouter couvre un appel d'un espace vers un
// autre sans rien ouvrir hors de l'application.
func allowedOrigins(cfg config.Config) []string {
	origins := append([]string{}, cfg.AdminOrigins...)
	if cfg.Spaces.Enabled() {
		origins = append(origins, cfg.Spaces.AuthURL, cfg.Spaces.TeamURL, cfg.Spaces.AdminURL, cfg.Spaces.ClientURL)
	}
	return origins
}

// smtpFromAddress rend l'adresse seule de SMTP_FROM (« Piilot <x@y> »).
func smtpFromAddress(from string) string {
	if a, err := netmail.ParseAddress(from); err == nil {
		return a.Address
	}
	return from
}
