package handler

import (
	"net/http"

	"github.com/gofiber/fiber/v3"

	"github.com/plugiit/piilot-app/api/internal/claude"
	"github.com/plugiit/piilot-app/api/internal/middleware"
)

// Deps regroupe les handlers a monter sur le routeur.
type Deps struct {
	Health   *Health
	Auth     *Auth
	Projects *Projects
	Tasks    *Tasks
	Clients  *Clients
	Contacts *Contacts

	Notifications *Notifications
	Tickets       *Tickets
	Deliverables  *Deliverables
	Documents     *Documents
	Acceptance    *Acceptance
	Amendments    *Amendments
	SignedCopies  *SignedCopies
	Services      *Services
	SidebarApps   *SidebarApps
	TimeEntries   *TimeEntries
	TimeReports   *TimeReports
	Updates       *Updates
	Backups       *Backups
	Inbound       *Inbound
	Uptime        *Uptime
	Coolify       *Coolify
	GitSync       *GitSync
	Analytics     *Analytics
	Maintenance   *Maintenance
	Reports       *Reports
	SiteSources   *SiteSources
	SiteUpdates   *SiteUpdates
	Modules       *Modules
	ClientSites   *ClientSites
	Replies       *ReplyTemplates
	Audit         *Audit
	DataImport    *DataImport
	Rgpd          *Rgpd
	Accounts      *Accounts
	AuthLinks     *AuthLinks
	MyWork        *MyWork
	Search        *Search
	Timer         *Timer
	Git           *Git
	Milestones    *Milestones
	Templates     *ProjectTemplates
	Interactions  *Interactions
	Portal        *Portal
	Discord       *Discord
	BotEvents     *BotEvents
	OAuth         *OAuth
	Claude        *claude.Server

	Guard *middleware.Guard
}

// Register monte toutes les routes de l'API.
//
// Les endpoints sont organises par vue, pas par entite : chaque route renvoie
// exactement ce qu'un ecran affiche. C'est le choix qui evite le sur-fetch et
// garde 1 a 3 requetes SQL par appel.
func Register(app *fiber.App, deps Deps) {
	// Sondes, hors versionnement : leur contrat ne bouge pas.
	app.Get("/health/live", deps.Health.Live)
	app.Get("/health/ready", deps.Health.Ready)

	// Contrat HTTP, hors versionnement lui aussi : c'est lui qui porte les
	// versions des routes. Le front le consomme pour generer ses types.
	app.Get("/openapi.json", openapiSpec)

	v1 := app.Group("/api/v1")
	// Le journal d'audit voit passer toutes les routes de l'API et n'ecrit que
	// celles que sa table nomme.
	if deps.Audit != nil {
		v1.Use(deps.Audit.Middleware)
	}

	registerAuthRoutes(v1.Group("/auth"), deps)
	registerAdminRoutes(v1.Group("/admin"), deps)
	registerClientRoutes(v1.Group("/client"), deps)
	registerBotRoutes(v1.Group("/bot"), deps)

	// Webhooks entrants, sans session : la signature fait office de preuve.
	v1.Post("/hooks/git", deps.Git.Webhook)

	// Reponse a un livrable depuis l'e-mail, sans session : le jeton signe du
	// lien fait office de preuve, et designe le compte qui repond.
	v1.Get("/public/deliverables/:id/review", deps.Portal.Review)
	v1.Post("/public/deliverables/:id/review", deps.Portal.ReviewDecide)

	// E-mails entrants pousses par un fournisseur : le jeton de l'adresse fait
	// office de preuve.
	v1.Post("/hooks/mail/:provider", deps.Inbound.Webhook)

	// Changements d'etat pousses par le service de disponibilite : le jeton
	// de l'adresse fait office de preuve.
	v1.Post("/hooks/uptime/:provider", deps.Uptime.Webhook)

	// Fin d'une sauvegarde de site : le jeton du projet fait office de preuve.
	v1.Post("/hooks/site-backups", deps.SiteSources.BackupHook)

	// Compte rendu d'une mise a jour : le jeton du lancement fait office de preuve.
	v1.Post("/hooks/site-updates", deps.SiteUpdates.Hook)

	registerClaudeRoutes(app, deps)
}

// registerClaudeRoutes monte le connecteur Claude hors de /api/v1 : les
// chemins de decouverte sont fixes par les RFC, et /mcp est l'adresse que l'on
// saisit dans Claude. Montes avant l'application web, qui sinon les servirait.
//
// Pas de session ici : /oauth/* porte ses propres preuves (PKCE, codes,
// jetons), /mcp un jeton d'acces verifie par sa barriere.
func registerClaudeRoutes(app *fiber.App, deps Deps) {
	app.Get("/.well-known/oauth-protected-resource", deps.OAuth.ResourceMetadata)
	app.Get("/.well-known/oauth-protected-resource/mcp", deps.OAuth.ResourceMetadata)
	app.Get("/.well-known/oauth-authorization-server", deps.OAuth.ServerMetadata)
	app.Get("/oauth/authorize", deps.OAuth.Authorize)
	app.Post("/oauth/token", deps.OAuth.Token)
	app.Post("/oauth/revoke", deps.OAuth.Revoke)

	if deps.Claude != nil {
		app.Post("/mcp", deps.Claude.Gate, deps.Claude.Handle())
	} else {
		app.Post("/mcp", func(c fiber.Ctx) error { return c.SendStatus(http.StatusServiceUnavailable) })
	}
	app.Get("/mcp", claude.MethodNotAllowed)
	app.Delete("/mcp", claude.MethodNotAllowed)
}

// registerClientRoutes monte le portail client.
//
// Le groupe n'admet que le role client : un compte de l'agence lit les memes
// donnees depuis le back-office, avec ses propres droits. Chaque endpoint
// filtre ensuite sur le client de l'appelant, dans le SQL — une permission dit
// ce qu'un client peut faire, jamais sur quoi.
func registerClientRoutes(r fiber.Router, deps Deps) {
	r.Use(deps.Guard.Authenticated, deps.Guard.RequireRole("client"))

	r.Get("/dashboard", deps.Guard.RequirePermission("projects.read"), deps.Portal.Dashboard)
	r.Get("/projects", deps.Guard.RequirePermission("projects.read"), deps.Portal.Projects)
	r.Get("/projects/:id", deps.Guard.RequirePermission("projects.read"), deps.Portal.Project)
	// Statistiques du site du projet : lues dans le cache local, jamais chez
	// le service pendant la requete.
	r.Get("/projects/:id/statistics", deps.Guard.RequirePermission("projects.read"), deps.Analytics.Statistics)
	r.Get("/projects/:id/statistics/active", deps.Guard.RequirePermission("projects.read"), deps.Analytics.Active)
	// Sante du site du projet : etat, certificat et incidents du mois, lus
	// dans les tables du module de disponibilite.
	r.Get("/projects/:id/site-health", deps.Guard.RequirePermission("projects.read"), deps.Uptime.PortalHealth)
	// Bandeau des sites de la page Projets : audience et disponibilite, lues
	// dans les tables locales des deux modules.
	r.Get("/sites", deps.Guard.RequirePermission("projects.read"), deps.ClientSites.Get)
	r.Get("/projects/:id/interventions", deps.Guard.RequirePermission("projects.read"), deps.Maintenance.PortalInterventions)
	r.Get("/projects/:id/reports", deps.Guard.RequirePermission("projects.read"), deps.Reports.PortalReports)
	r.Get("/reports/:id", deps.Guard.RequirePermission("projects.read"), deps.Reports.PortalReport)
	r.Get("/deliverables/:id", deps.Guard.RequirePermission("deliverables.read"), deps.Portal.Deliverable)
	r.Post("/deliverables/:id/decision", deps.Guard.RequirePermission("deliverables.validate"), deps.Portal.Decide)
	r.Get("/files/:id", deps.Guard.RequirePermission("projects.read"), deps.Portal.DownloadFile)

	// Documents de projet : la page d'un document publie, son fichier, et le
	// geste du client. L'accuse n'existe qu'ici, derriere le role client :
	// l'agence ne peut pas accepter a sa place.
	r.Get("/documents/:id", deps.Guard.RequirePermission("documents.read"), deps.Documents.PortalGet)
	r.Get("/document-versions/:id/file", deps.Guard.RequirePermission("documents.read"), deps.Documents.PortalDownload)
	r.Post("/document-versions/:id/acknowledgements", deps.Guard.RequirePermission("documents.acknowledge"), deps.Documents.Acknowledge)
	// PV de recette : la page d'un PV emis, et la reponse du client.
	r.Get("/acceptance-reports/:id", deps.Guard.RequirePermission("documents.read"), deps.Acceptance.PortalGet)
	r.Post("/acceptance-reports/:id/decision", deps.Guard.RequirePermission("documents.acknowledge"), deps.Acceptance.Decide)
	// Avenants : la page d'un avenant emis, et la reponse du client.
	r.Get("/amendments/:id", deps.Guard.RequirePermission("documents.read"), deps.Amendments.PortalGet)
	r.Post("/amendments/:id/decision", deps.Guard.RequirePermission("documents.acknowledge"), deps.Amendments.Decide)
	// L'exemplaire signe hors plateforme en vigueur d'une piece du client.
	r.Get("/signed-copies/:id/file", deps.Guard.RequirePermission("documents.read"), deps.SignedCopies.PortalDownload)

	// Support : les demandes du client. Les notes internes de l'equipe n'en
	// sortent jamais, la requete les ecarte elle-meme.
	r.Get("/tickets", deps.Guard.RequirePermission("tickets.read"), deps.Portal.Tickets)
	r.Post("/tickets", deps.Guard.RequirePermission("tickets.write"), deps.Portal.CreateTicket)
	r.Get("/tickets/:id", deps.Guard.RequirePermission("tickets.read"), deps.Portal.Ticket)
	r.Post("/tickets/:id/messages", deps.Guard.RequirePermission("tickets.write"), deps.Portal.Reply)
	r.Post("/tickets/:id/files", deps.Guard.RequirePermission("tickets.write"), deps.Portal.AttachToTicket)
}

// registerBotRoutes monte l'API du bot Discord, appelee de serveur a serveur.
//
// Une cle du bot, et rien d'autre : pas de session, pas de CORS. La garde Bot
// refuse un cookie de session, et Authenticated ignore une cle — chacune reste
// dans son espace. Le droit precis se verifie ensuite par permission, comme
// partout, sur le role que porte la cle.
func registerBotRoutes(r fiber.Router, deps Deps) {
	r.Use(deps.Guard.Bot)

	r.Post("/discord-links", deps.Guard.RequirePermission("discord.redeem"), deps.Discord.Redeem)
	r.Get("/discord-links", deps.Guard.RequirePermission("discord.read"), deps.Discord.Links)
	r.Get("/discord-links/:discord_user_id", deps.Guard.RequirePermission("discord.read"), deps.Discord.Link)
	r.Get("/events", deps.Guard.RequirePermission("events.read"), deps.BotEvents.List)
}

// registerAuthRoutes monte les endpoints publics d'authentification.
//
// login, logout et refresh sont ouverts : ils portent leur propre preuve
// (identifiants ou jeton de rafraichissement) et ne peuvent donc pas exiger
// une session deja etablie.
func registerAuthRoutes(r fiber.Router, deps Deps) {
	r.Post("/login", deps.Auth.Login)
	r.Post("/logout", deps.Auth.Logout)
	r.Post("/refresh", deps.Auth.Refresh)

	// La garde vient AVANT le handler : Fiber execute les handlers dans l'ordre
	// ou ils sont passes. Une garde placee apres ne s'executerait que si le
	// handler appelait Next(), donc jamais — elle ne protegerait rien.
	r.Get("/me", deps.Guard.Authenticated, deps.Auth.Me)

	// Reglages du compte appelant. Pas de permission a verifier au-dela de
	// l'authentification : chacun dispose du sien, et rien ici ne touche aux
	// droits — ni le role, ni l'etat du compte.
	r.Patch("/me", deps.Guard.Authenticated, deps.Auth.UpdateMe)
	r.Post("/me/password", deps.Guard.Authenticated, deps.Auth.ChangePassword)
	r.Post("/me/avatar", deps.Guard.Authenticated, deps.Auth.UploadAvatar)
	r.Delete("/me/avatar", deps.Guard.Authenticated, deps.Auth.DeleteAvatar)

	// Liaison du compte a Discord : la carte des deux espaces, back-office et
	// portail. Chacun ne touche que sa propre liaison.
	r.Get("/me/discord", deps.Guard.Authenticated, deps.Guard.RequirePermission("discord.link"), deps.Discord.Status)
	r.Post("/me/discord/code", deps.Guard.Authenticated, deps.Guard.RequirePermission("discord.link"), deps.Discord.CreateCode)
	r.Delete("/me/discord", deps.Guard.Authenticated, deps.Guard.RequirePermission("discord.link"), deps.Discord.Unlink)

	// Connecteur Claude : l'ecran de consentement et les connexions du compte.
	// Chacun ne consent et ne revoque que pour lui-meme.
	r.Get("/oauth/requests/:id", deps.Guard.Authenticated, deps.Guard.RequirePermission("claude.connect"), deps.OAuth.Consent)
	r.Post("/oauth/requests/:id/decision", deps.Guard.Authenticated, deps.Guard.RequirePermission("claude.connect"), deps.OAuth.Decide)
	r.Get("/me/claude", deps.Guard.Authenticated, deps.Guard.RequirePermission("claude.connect"), deps.OAuth.Me)
	r.Delete("/me/claude/connections/:id", deps.Guard.Authenticated, deps.Guard.RequirePermission("claude.connect"), deps.OAuth.Disconnect)

	// Les photos se lisent entre comptes connectes : elles s'affichent dans les
	// equipes et les affectations, pas seulement sur ses propres reglages.
	r.Get("/avatars/:key", deps.Guard.Authenticated, deps.Auth.Avatar)
	// Les logos de projet aussi : l'equipe les voit dans ses listes, un client
	// sur son portail. Les cles sont tirees au sort et ne designent que des
	// logos.
	r.Get("/project-logos/:key", deps.Guard.Authenticated, deps.Projects.Logo)

	// Parcours par lien, sans session : le jeton du lien fait office de preuve.
	// Chacun est borne par adresse IP dans le handler.
	r.Get("/invitations/:token", deps.AuthLinks.Invitation)
	r.Post("/invitations/:token/accept", deps.AuthLinks.AcceptInvitation)
	r.Get("/password/forgot", deps.AuthLinks.ForgotConfig)
	r.Post("/password/forgot", deps.AuthLinks.Forgot)
	r.Get("/password/reset/:token", deps.AuthLinks.ResetInfo)
	r.Post("/password/reset/:token", deps.AuthLinks.Reset)
}

// registerAdminRoutes monte les endpoints de l'admin. Tout est authentifie et
// reserve aux roles internes.
//
// Un endpoint par vue : chaque GET rend exactement ce qu'un ecran affiche, et
// aucun ecran ne complete sa reponse par un second appel. La liste des projets
// porte donc ses equipes et ses compteurs, le tableau porte ses affectations,
// le panneau de tache porte ses sous-taches et son journal.
//
// Les commentaires d'une tache font exception et ont leur propre route : ils
// vivent dans un onglet, et les charger a l'ouverture du panneau ferait payer a
// chaque consultation une liste que la plupart ne regardent pas.
//
// RequireRole ne filtre que l'espace — « ce compte est interne ». Le droit
// precis se verifie par permission, route par route, pour qu'un changement de
// politique se fasse en base et non dans le code.
func registerAdminRoutes(r fiber.Router, deps Deps) {
	r.Use(deps.Guard.Authenticated, deps.Guard.RequireRole("admin", "team"))

	r.Get("/dashboard", deps.Guard.RequirePermission("dashboard.read"), deps.Projects.Dashboard)

	// « Mon travail » : l'accueil de l'equipe. Ce qui attend la personne
	// connectee, dans tous ses projets — sous `projects.read`, comme les
	// listes dont elle reprend les premieres lignes.
	r.Get("/me/work", deps.Guard.RequirePermission("projects.read"), deps.MyWork.Get)

	// Comptes et roles. La lecture est ouverte a qui porte users.read (l'equipe
	// voit qui est dans Piilot) ; toute ecriture exige users.write ou
	// roles.write, que seul le role admin peut recevoir.
	r.Get("/accounts", deps.Guard.RequirePermission("users.read"), deps.Accounts.List)
	r.Get("/accounts/invitations", deps.Guard.RequirePermission("users.read"), deps.Accounts.Invitations)
	r.Post("/accounts/invitations", deps.Guard.RequirePermission("users.write"), deps.Accounts.Invite)
	r.Post("/accounts/invitations/:id/resend", deps.Guard.RequirePermission("users.write"), deps.Accounts.ResendInvitation)
	r.Delete("/accounts/invitations/:id", deps.Guard.RequirePermission("users.write"), deps.Accounts.RevokeInvitation)
	r.Patch("/accounts/:id", deps.Guard.RequirePermission("users.write"), deps.Accounts.SetRole)
	r.Post("/accounts/:id/disable", deps.Guard.RequirePermission("users.write"), deps.Accounts.Disable)
	r.Post("/accounts/:id/enable", deps.Guard.RequirePermission("users.write"), deps.Accounts.Enable)
	r.Post("/accounts/:id/password-reset", deps.Guard.RequirePermission("users.write"), deps.Accounts.PasswordReset)
	r.Get("/roles", deps.Guard.RequirePermission("roles.read"), deps.Accounts.Roles)
	r.Put("/roles/:code/permissions", deps.Guard.RequirePermission("roles.write"), deps.Accounts.SetRolePermissions)

	// Mise a jour de l'application : admins seuls, par la permission
	// system.update que la migration 000029 ne donne qu'a eux.
	r.Get("/system/update", deps.Guard.RequirePermission("system.update"), deps.Updates.Status)
	r.Post("/system/update", deps.Guard.RequirePermission("system.update"), deps.Updates.Request)
	r.Post("/system/update/check", deps.Guard.RequirePermission("system.update"), deps.Updates.Check)
	r.Get("/system/backups", deps.Guard.RequirePermission("system.update"), deps.Backups.Status)

	// Journal d'audit, aux seuls admins.
	r.Get("/audit", deps.Guard.RequirePermission("audit.read"), deps.Audit.List)
	r.Get("/audit/export", deps.Guard.RequirePermission("audit.read"), deps.Audit.Export)

	// Import et export CSV. Le fichier est depose, mis en correspondance puis
	// traite en tache de fond : /run repond 202.
	r.Get("/imports", deps.Guard.RequirePermission("data.import"), deps.DataImport.List)
	r.Post("/imports", deps.Guard.RequirePermission("data.import"), deps.DataImport.Upload)
	r.Get("/imports/:id", deps.Guard.RequirePermission("data.import"), deps.DataImport.Get)
	r.Post("/imports/:id/run", deps.Guard.RequirePermission("data.import"), deps.DataImport.Run)
	r.Get("/imports/:id/rows", deps.Guard.RequirePermission("data.import"), deps.DataImport.Rows)
	r.Delete("/imports/:id", deps.Guard.RequirePermission("data.import"), deps.DataImport.Delete)
	r.Get("/exports/:entity", deps.Guard.RequirePermission("data.export"), deps.DataImport.Export)

	// RGPD : archives des donnees d'un compte ou d'un client, construites en
	// tache de fond puis telechargees avant leur expiration.
	r.Post("/rgpd/exports", deps.Guard.RequirePermission("rgpd.manage"), deps.Rgpd.CreateExport)
	r.Get("/rgpd/exports", deps.Guard.RequirePermission("rgpd.manage"), deps.Rgpd.ListExports)
	r.Get("/rgpd/exports/:id/download", deps.Guard.RequirePermission("rgpd.manage"), deps.Rgpd.DownloadExport)
	// Effacements : planifies avec un delai de retractation, annulables
	// jusqu'a l'echeance, executes par la tache de fond.
	r.Post("/rgpd/erasures", deps.Guard.RequirePermission("rgpd.manage"), deps.Rgpd.CreateErasure)
	r.Get("/rgpd/erasures", deps.Guard.RequirePermission("rgpd.manage"), deps.Rgpd.ListErasures)
	r.Post("/rgpd/erasures/:id/cancel", deps.Guard.RequirePermission("rgpd.manage"), deps.Rgpd.CancelErasure)
	r.Get("/rgpd/deleted-clients", deps.Guard.RequirePermission("rgpd.manage"), deps.Rgpd.ListDeletedClients)
	r.Get("/rgpd/settings", deps.Guard.RequirePermission("rgpd.manage"), deps.Rgpd.Settings)

	// E-mail entrant : le reglage aux admins, le tri a qui traite les tickets.
	mail := r.Group("/integrations/mail")
	mail.Get("", deps.Guard.RequirePermission("users.write"), deps.Inbound.Settings)
	mail.Put("", deps.Guard.RequirePermission("users.write"), deps.Inbound.UpdateSettings)
	mail.Post("/rotate", deps.Guard.RequirePermission("users.write"), deps.Inbound.Rotate)
	mail.Post("/poll", deps.Guard.RequirePermission("users.write"), deps.Inbound.Poll)

	// Modules : leur reglage aux admins.
	r.Get("/modules", deps.Guard.RequirePermission("users.write"), deps.Modules.List)
	upt := r.Group("/modules/uptime")
	upt.Get("", deps.Guard.RequirePermission("users.write"), deps.Uptime.Settings)
	upt.Put("", deps.Guard.RequirePermission("users.write"), deps.Uptime.UpdateSettings)
	upt.Post("/rotate", deps.Guard.RequirePermission("users.write"), deps.Uptime.Rotate)
	upt.Post("/poll", deps.Guard.RequirePermission("users.write"), deps.Uptime.Poll)
	// Les sites : la liste du module, et le choix d'un site pour un projet.
	upt.Get("/monitors", deps.Guard.RequirePermission("projects.write"), deps.Uptime.Monitors)
	upt.Get("/incidents", deps.Guard.RequirePermission("users.write"), deps.Uptime.Incidents)
	// Deploiements (Coolify) : le reglage aux admins, la liste des
	// applications a qui relie un projet.
	cool := r.Group("/modules/coolify")
	cool.Get("", deps.Guard.RequirePermission("users.write"), deps.Coolify.Settings)
	cool.Put("", deps.Guard.RequirePermission("users.write"), deps.Coolify.UpdateSettings)
	cool.Post("/poll", deps.Guard.RequirePermission("users.write"), deps.Coolify.Poll)
	cool.Get("/applications", deps.Guard.RequirePermission("projects.write"), deps.Coolify.Applications)

	// Maintenance : les formules aux admins, le journal a qui lit le temps.
	plans := r.Group("/maintenance-plans")
	plans.Get("", deps.Guard.RequirePermission("projects.read"), deps.Maintenance.Plans)
	plans.Post("", deps.Guard.RequirePermission("reports.write"), deps.Maintenance.CreatePlan)
	plans.Put("/:id", deps.Guard.RequirePermission("reports.write"), deps.Maintenance.UpdatePlan)
	plans.Delete("/:id", deps.Guard.RequirePermission("reports.write"), deps.Maintenance.DeletePlan)
	r.Get("/interventions", deps.Guard.RequirePermission("time.read"), deps.Maintenance.Interventions)

	// Rapports mensuels : aux admins. Les routes fixes avant « /:id ».
	reports := r.Group("/reports")
	reports.Get("", deps.Guard.RequirePermission("reports.write"), deps.Reports.List)
	reports.Post("/generate", deps.Guard.RequirePermission("reports.write"), deps.Reports.Generate)
	reports.Get("/settings", deps.Guard.RequirePermission("reports.write"), deps.Reports.Settings)
	reports.Put("/settings", deps.Guard.RequirePermission("reports.write"), deps.Reports.UpdateSettings)
	reports.Get("/:id", deps.Guard.RequirePermission("reports.write"), deps.Reports.Get)
	reports.Put("/:id/editorial", deps.Guard.RequirePermission("reports.write"), deps.Reports.Editorial)
	reports.Post("/:id/regenerate", deps.Guard.RequirePermission("reports.write"), deps.Reports.Regenerate)
	reports.Post("/:id/validate", deps.Guard.RequirePermission("reports.write"), deps.Reports.Validate)
	reports.Post("/:id/unvalidate", deps.Guard.RequirePermission("reports.write"), deps.Reports.Unvalidate)
	reports.Post("/:id/send", deps.Guard.RequirePermission("reports.write"), deps.Reports.Send)
	reports.Post("/:id/resend", deps.Guard.RequirePermission("reports.write"), deps.Reports.Resend)

	ana := r.Group("/modules/analytics")
	ana.Get("", deps.Guard.RequirePermission("users.write"), deps.Analytics.Settings)
	ana.Put("", deps.Guard.RequirePermission("users.write"), deps.Analytics.UpdateSettings)
	ana.Post("/check", deps.Guard.RequirePermission("users.write"), deps.Analytics.Check)
	ana.Get("/websites", deps.Guard.RequirePermission("projects.write"), deps.Analytics.Websites)

	inbound := r.Group("/inbound-emails")
	inbound.Get("", deps.Guard.RequirePermission("tickets.write"), deps.Inbound.Held)
	inbound.Get("/:id", deps.Guard.RequirePermission("tickets.write"), deps.Inbound.Detail)
	inbound.Post("/:id/ticket", deps.Guard.RequirePermission("tickets.write"), deps.Inbound.OpenTicket)
	inbound.Post("/:id/attach", deps.Guard.RequirePermission("tickets.write"), deps.Inbound.Attach)
	inbound.Post("/:id/ignore", deps.Guard.RequirePermission("tickets.write"), deps.Inbound.Dismiss)

	replies := r.Group("/ticket-reply-templates")
	replies.Get("", deps.Guard.RequirePermission("tickets.read"), deps.Replies.List)
	replies.Post("", deps.Guard.RequirePermission("tickets.write"), deps.Replies.Create)
	replies.Patch("/:id", deps.Guard.RequirePermission("tickets.write"), deps.Replies.Update)
	replies.Delete("/:id", deps.Guard.RequirePermission("tickets.write"), deps.Replies.Delete)

	// Clients : le strict necessaire au champ « Client » du formulaire de
	// projet — un menu deroulant, pas un ecran.
	r.Get("/clients", deps.Guard.RequirePermission("clients.read"), deps.Projects.ListClients)

	// CRM. Le tableau des clients a sa propre route parce qu'il a son propre
	// contenu : les agregats qu'une ligne affiche n'ont rien a faire dans le
	// menu deroulant ci-dessus, et l'y ajouter l'alourdirait pour tout le monde.
	// Les contacts partagent les permissions des clients : un contact n'existe
	// pas sans son entreprise, et qui peut voir l'une voit l'autre. Un couple
	// `contacts.read` / `contacts.write` n'aurait jamais ete donne separement.
	crm := r.Group("/crm")
	crm.Get("/clients", deps.Guard.RequirePermission("clients.read"), deps.Clients.List)
	crm.Post("/clients", deps.Guard.RequirePermission("clients.write"), deps.Clients.Create)
	// Avant « /:id » : sans quoi le routeur prendrait « board » pour un
	// identifiant de client.
	crm.Get("/clients/board", deps.Guard.RequirePermission("pipeline.read"), deps.Clients.Board)
	crm.Get("/clients/:id", deps.Guard.RequirePermission("clients.read"), deps.Clients.Get)
	crm.Patch("/clients/:id", deps.Guard.RequirePermission("clients.write"), deps.Clients.Update)
	crm.Delete("/clients/:id", deps.Guard.RequirePermission("clients.write"), deps.Clients.Delete)
	// Faire avancer un client dans le pipeline est un geste commercial : il
	// demande de pouvoir modifier la fiche, et de suivre le pipeline.
	crm.Put("/clients/:id/status",
		deps.Guard.RequirePermission("clients.write"), deps.Guard.RequirePermission("pipeline.read"),
		deps.Clients.MoveStatus)
	crm.Get("/clients/:id/contacts", deps.Guard.RequirePermission("clients.read"), deps.Contacts.ListOfClient)
	crm.Put("/clients/:id/primary-contact", deps.Guard.RequirePermission("clients.write"), deps.Clients.SetPrimaryContact)
	// Avant « /contacts » sans parametre ? Non : chemin distinct, aucun conflit.
	// Les contacts libres ont leur route parce qu'ils servent un autre ecran —
	// le formulaire de creation d'un client, qui ne peut adopter qu'eux.
	// Journal de la relation : le lire suit les fiches clients, y ecrire aussi.
	crm.Get("/interactions", deps.Guard.RequirePermission("clients.read"), deps.Interactions.List)
	crm.Post("/clients/:id/interactions", deps.Guard.RequirePermission("clients.write"), deps.Interactions.Create)
	crm.Delete("/interactions/:id", deps.Guard.RequirePermission("clients.write"), deps.Interactions.Delete)
	crm.Get("/contacts/free", deps.Guard.RequirePermission("clients.read"), deps.Contacts.ListFree)
	crm.Get("/contacts", deps.Guard.RequirePermission("clients.read"), deps.Contacts.List)
	crm.Post("/contacts", deps.Guard.RequirePermission("clients.write"), deps.Contacts.Create)
	crm.Patch("/contacts/:id", deps.Guard.RequirePermission("clients.write"), deps.Contacts.Update)
	crm.Delete("/contacts/:id", deps.Guard.RequirePermission("clients.write"), deps.Contacts.Delete)

	// Comptes internes, pour les champs d'affectation. Lecture seule : gerer
	// les comptes est un autre ecran, et une autre permission.
	r.Get("/users", deps.Guard.RequirePermission("users.read"), deps.Projects.ListPeople)

	// Palette de recherche : chaque famille suit sa propre permission, dans
	// le handler. Aucune garde ici, au-dela de celles du groupe.
	r.Get("/search", deps.Search.Get)

	projects := r.Group("/projects")
	projects.Get("", deps.Guard.RequirePermission("projects.read"), deps.Projects.List)
	projects.Post("", deps.Guard.RequirePermission("projects.write"), deps.Projects.Create)
	// Avant « /:id », sans quoi le routeur prendrait « favorites » pour un
	// identifiant de projet : Fiber essaie les routes dans l'ordre ou elles
	// sont montees, la plus specifique doit donc passer la premiere.
	projects.Get("/favorites", deps.Guard.RequirePermission("projects.read"), deps.Projects.Favorites)
	projects.Get("/:id", deps.Guard.RequirePermission("projects.read"), deps.Projects.Get)
	projects.Get("/:id/uptime", deps.Guard.RequirePermission("projects.read"), deps.Uptime.Project)
	projects.Put("/:id/uptime", deps.Guard.RequirePermission("projects.write"), deps.Uptime.SetProject)
	projects.Get("/:id/coolify", deps.Guard.RequirePermission("projects.read"), deps.Coolify.Project)
	projects.Put("/:id/coolify", deps.Guard.RequirePermission("projects.write"), deps.Coolify.SetProject)
	projects.Get("/:id/git/sync", deps.Guard.RequirePermission("projects.read"), deps.GitSync.Status)
	projects.Post("/:id/git/sync", deps.Guard.RequirePermission("reports.write"), deps.GitSync.Sync)
	projects.Get("/:id/analytics", deps.Guard.RequirePermission("projects.read"), deps.Analytics.Project)
	projects.Get("/:id/maintenance", deps.Guard.RequirePermission("projects.read"), deps.Maintenance.Project)
	projects.Put("/:id/maintenance", deps.Guard.RequirePermission("projects.write"), deps.Maintenance.SetProject)
	projects.Get("/:id/report-recipients", deps.Guard.RequirePermission("projects.read"), deps.Reports.Recipients)
	projects.Put("/:id/report-recipients", deps.Guard.RequirePermission("projects.write"), deps.Reports.SetRecipients)
	// Sauvegardes et domaines du site. Le jeton est reserve a qui gere les
	// rapports : il permet d'ecrire dans l'etat de sante que voit le client.
	projects.Get("/:id/site-sources", deps.Guard.RequirePermission("projects.read"), deps.SiteSources.View)
	projects.Post("/:id/site-sources/backup-token", deps.Guard.RequirePermission("reports.write"), deps.SiteSources.RotateToken)
	projects.Put("/:id/site-sources/backup", deps.Guard.RequirePermission("reports.write"), deps.SiteSources.UpdateBackup)
	projects.Delete("/:id/site-sources/backup", deps.Guard.RequirePermission("reports.write"), deps.SiteSources.RemoveBackup)
	projects.Post("/:id/site-sources/domains", deps.Guard.RequirePermission("projects.write"), deps.SiteSources.AddDomain)
	projects.Delete("/:id/site-sources/domains/:domainId", deps.Guard.RequirePermission("projects.write"), deps.SiteSources.RemoveDomain)
	// Mises a jour : choisir l'environnement et lancer sont reserves a qui gere
	// la maintenance. C'est un geste sur le site du client.
	projects.Get("/:id/site-updates", deps.Guard.RequirePermission("projects.read"), deps.SiteUpdates.View)
	projects.Put("/:id/site-updates", deps.Guard.RequirePermission("reports.write"), deps.SiteUpdates.SetTarget)
	projects.Post("/:id/site-updates/runs", deps.Guard.RequirePermission("reports.write"), deps.SiteUpdates.RequestRun)
	projects.Put("/:id/analytics", deps.Guard.RequirePermission("projects.write"), deps.Analytics.SetProject)
	projects.Patch("/:id", deps.Guard.RequirePermission("projects.write"), deps.Projects.Update)
	projects.Delete("/:id", deps.Guard.RequirePermission("projects.write"), deps.Projects.Delete)
	projects.Put("/:id/team", deps.Guard.RequirePermission("projects.write"), deps.Projects.SetTeam)

	// Pieces jointes. L'envoi est sous le projet — c'est lui qui les porte a
	// l'ecran — mais le telechargement et la suppression passent par
	// l'identifiant du fichier : une fois deposee, une piece jointe se
	// designe seule.
	projects.Post("/:id/files", deps.Guard.RequirePermission("projects.write"), deps.Projects.UploadFile)

	// Logo du projet : depose et retire depuis ses parametres. Il se lit sous
	// /auth (voir plus haut), comme les photos de profil : le portail client
	// l'affiche aussi.
	projects.Post("/:id/logo", deps.Guard.RequirePermission("projects.write"), deps.Projects.UploadLogo)
	projects.Delete("/:id/logo", deps.Guard.RequirePermission("projects.write"), deps.Projects.DeleteLogo)

	// L'etoile est un marquage personnel : elle ne demande pas le droit
	// d'ecrire sur le projet, seulement celui de le voir.
	projects.Put("/:id/favorite", deps.Guard.RequirePermission("projects.read"), deps.Projects.Favorite)
	projects.Delete("/:id/favorite", deps.Guard.RequirePermission("projects.read"), deps.Projects.Unfavorite)

	files := r.Group("/files")
	files.Get("/:id", deps.Guard.RequirePermission("projects.read"), deps.Projects.DownloadFile)
	files.Delete("/:id", deps.Guard.RequirePermission("projects.write"), deps.Projects.DeleteFile)
	// Partager un fichier avec le client : il apparait dans son portail.
	files.Patch("/:id", deps.Guard.RequirePermission("projects.write"), deps.Projects.ShareFile)

	// Le tableau des taches est une vue du projet, sa creation aussi : les deux
	// vivent sous le projet parce que c'est lui qui les porte a l'ecran.
	// Jalons : l'onglet d'un projet. Les lire suit le projet, les ecrire aussi.
	projects.Get("/:id/milestones", deps.Guard.RequirePermission("projects.read"), deps.Milestones.List)
	projects.Post("/:id/milestones", deps.Guard.RequirePermission("projects.write"), deps.Milestones.Create)
	milestones := r.Group("/milestones")
	milestones.Patch("/:id", deps.Guard.RequirePermission("projects.write"), deps.Milestones.Update)
	milestones.Delete("/:id", deps.Guard.RequirePermission("projects.write"), deps.Milestones.Delete)

	// Planning : jalons, echeances des projets et taches de la personne, sur
	// une periode bornee.
	r.Get("/planning", deps.Guard.RequirePermission("projects.read"), deps.Milestones.Planning)

	// Modeles de projet : les lire sert le formulaire de creation, les ecrire
	// est un geste du module projets.
	templates := r.Group("/project-templates")
	templates.Get("", deps.Guard.RequirePermission("projects.read"), deps.Templates.List)
	templates.Post("", deps.Guard.RequirePermission("projects.write"), deps.Templates.Create)
	templates.Get("/:id", deps.Guard.RequirePermission("projects.read"), deps.Templates.Get)
	templates.Put("/:id", deps.Guard.RequirePermission("projects.write"), deps.Templates.Update)
	templates.Delete("/:id", deps.Guard.RequirePermission("projects.write"), deps.Templates.Delete)

	projects.Get("/:id/tasks", deps.Guard.RequirePermission("tasks.read"), deps.Tasks.Board)
	projects.Post("/:id/tasks", deps.Guard.RequirePermission("tasks.write"), deps.Tasks.Create)

	// Les tickets d'un projet vivent sous le projet pour la meme raison que
	// ses taches : c'est sa fiche qui les porte a l'ecran. La permission est
	// celle des tickets et non celle des projets — c'est la donnee lue qui la
	// commande.
	projects.Get("/:id/tickets", deps.Guard.RequirePermission("tickets.read"), deps.Tickets.ProjectList)
	projects.Get("/:id/tickets/board", deps.Guard.RequirePermission("tickets.read"), deps.Tickets.ProjectBoard)

	// Une fois ouverte, une tache se manipule par son seul identifiant : le
	// panneau lateral se partage par lien, sans le projet dans l'adresse.
	tasks := r.Group("/tasks")
	// L'ecran « Taches » du module, qui traverse les projets. Monte avant
	// « /:id » par principe, meme si les deux chemins ne se confondent pas.
	tasks.Get("", deps.Guard.RequirePermission("tasks.read"), deps.Tasks.List)
	// Avant /:id : Fiber prend les routes dans l'ordre, et « board » serait lu
	// comme un identifiant de tache.
	tasks.Get("/board", deps.Guard.RequirePermission("tasks.read"), deps.Tasks.GlobalBoard)
	tasks.Get("/:id", deps.Guard.RequirePermission("tasks.read"), deps.Tasks.Get)
	tasks.Patch("/:id", deps.Guard.RequirePermission("tasks.write"), deps.Tasks.Update)
	tasks.Delete("/:id", deps.Guard.RequirePermission("tasks.write"), deps.Tasks.Delete)
	tasks.Post("/:id/move", deps.Guard.RequirePermission("tasks.write"), deps.Tasks.Move)
	tasks.Put("/:id/assignees", deps.Guard.RequirePermission("tasks.write"), deps.Tasks.SetAssignees)
	tasks.Post("/:id/subtasks", deps.Guard.RequirePermission("tasks.write"), deps.Tasks.AddSubtask)
	tasks.Post("/:id/files", deps.Guard.RequirePermission("tasks.write"), deps.Tasks.UploadFile)

	// Tickets confies au compte appelant.
	//
	// Pas de parametre `assignee_id` : l'identifiant vient de la session, sinon
	// changer l'adresse suffirait a lire les tickets de quelqu'un d'autre.
	tickets := r.Group("/tickets")
	tickets.Get("/mine", deps.Guard.RequirePermission("tickets.read"), deps.Tickets.Mine)
	tickets.Get("/mine/board", deps.Guard.RequirePermission("tickets.read"), deps.Tickets.MineBoard)
	tickets.Post("", deps.Guard.RequirePermission("tickets.write"), deps.Tickets.Create)

	// La fiche et son registre. « /mine » et « /mine/board » sont montes plus
	// haut : places apres, « mine » serait lu comme un identifiant et rejete
	// par l'analyse de l'UUID.
	tickets.Get("/:id", deps.Guard.RequirePermission("tickets.read"), deps.Tickets.Get)
	// Un avenant nait d'un ticket d'evolution : la demande du client et son fil.
	tickets.Post("/:id/amendments", deps.Guard.RequirePermission("documents.write"), deps.Amendments.Create)
	tickets.Post("/:id/messages", deps.Guard.RequirePermission("tickets.write"), deps.Tickets.PostMessage)
	tickets.Patch("/:id", deps.Guard.RequirePermission("tickets.write"), deps.Tickets.Rename)

	// Documents de projet : l'onglet vit sous le projet, comme ses livrables ;
	// un document et une version se manipulent ensuite par leur identifiant.
	// Le dossier de preuve sort les identites et les adresses IP des clients :
	// il demande documents.manage.
	projects.Get("/:id/documents", deps.Guard.RequirePermission("documents.read"), deps.Documents.ProjectList)
	projects.Post("/:id/documents", deps.Guard.RequirePermission("documents.write"), deps.Documents.Create)
	projects.Get("/:id/documents/evidence", deps.Guard.RequirePermission("documents.manage"), deps.Documents.Evidence)

	// Les reglages de la recette sont montes avant « /:id » : places apres,
	// « settings » serait lu comme un identifiant.
	documents := r.Group("/documents")
	documents.Get("/settings", deps.Guard.RequirePermission("documents.manage"), deps.Acceptance.Settings)
	documents.Put("/settings", deps.Guard.RequirePermission("documents.manage"), deps.Acceptance.UpdateSettings)
	documents.Get("/:id", deps.Guard.RequirePermission("documents.read"), deps.Documents.Get)
	documents.Patch("/:id", deps.Guard.RequirePermission("documents.write"), deps.Documents.Update)
	documents.Delete("/:id", deps.Guard.RequirePermission("documents.write"), deps.Documents.Delete)
	documents.Post("/:id/versions", deps.Guard.RequirePermission("documents.write"), deps.Documents.AddVersion)

	versions := r.Group("/document-versions")
	versions.Get("/:id/file", deps.Guard.RequirePermission("documents.read"), deps.Documents.Download)
	versions.Post("/:id/publish", deps.Guard.RequirePermission("documents.write"), deps.Documents.Publish)
	versions.Delete("/:id", deps.Guard.RequirePermission("documents.write"), deps.Documents.DeleteVersion)

	// PV de recette : le brouillon nait sous le projet, puis se manipule par
	// son identifiant.
	projects.Post("/:id/acceptance-reports", deps.Guard.RequirePermission("documents.write"), deps.Acceptance.Create)
	acceptance := r.Group("/acceptance-reports")
	acceptance.Get("/:id", deps.Guard.RequirePermission("documents.read"), deps.Acceptance.Get)
	acceptance.Patch("/:id", deps.Guard.RequirePermission("documents.write"), deps.Acceptance.Update)
	acceptance.Delete("/:id", deps.Guard.RequirePermission("documents.write"), deps.Acceptance.Delete)
	acceptance.Post("/:id/issue", deps.Guard.RequirePermission("documents.write"), deps.Acceptance.Issue)

	// Avenants. Le montant et les heures demandent aussi budgets.read, verifie
	// par l'usecase ; le report touche le projet, il demande projects.write.
	amendments := r.Group("/amendments")
	amendments.Get("/:id", deps.Guard.RequirePermission("documents.read"), deps.Amendments.Get)
	amendments.Patch("/:id", deps.Guard.RequirePermission("documents.write"), deps.Amendments.Update)
	amendments.Delete("/:id", deps.Guard.RequirePermission("documents.write"), deps.Amendments.Delete)
	amendments.Post("/:id/issue", deps.Guard.RequirePermission("documents.write"), deps.Amendments.Issue)
	amendments.Post("/:id/withdraw", deps.Guard.RequirePermission("documents.write"), deps.Amendments.Withdraw)
	amendments.Post("/:id/apply", deps.Guard.RequirePermission("projects.write"), deps.Amendments.Apply)

	// Exemplaires signes hors plateforme (1.7.2) : deposer vaut decision du
	// client, c'est un geste d'admin (documents.manage). Lire suit les droits
	// de l'original (budgets.read pour ce qui porte des montants, dans le
	// service).
	projects.Post("/:id/documents/signed", deps.Guard.RequirePermission("documents.manage"), deps.SignedCopies.CreateDocument)
	versions.Post("/:id/signed-copy", deps.Guard.RequirePermission("documents.manage"), deps.SignedCopies.SignVersion)
	acceptance.Post("/:id/signed-copy", deps.Guard.RequirePermission("documents.manage"), deps.SignedCopies.SignAcceptance)
	amendments.Post("/:id/signed-copy", deps.Guard.RequirePermission("documents.manage"), deps.SignedCopies.SignAmendment)
	signed := r.Group("/signed-copies")
	signed.Get("/:id/file", deps.Guard.RequirePermission("documents.read"), deps.SignedCopies.Download)
	signed.Post("/:id/replacement", deps.Guard.RequirePermission("documents.manage"), deps.SignedCopies.Replace)

	// Livrables.
	//
	// Le depot vit sous le projet — c'est lui qui porte le livrable a l'ecran —
	// tandis que la file d'attente traverse les projets : elle a son groupe.
	projects.Post("/:id/deliverables", deps.Guard.RequirePermission("deliverables.write"), deps.Deliverables.Create)

	deliverables := r.Group("/deliverables")
	deliverables.Get("", deps.Guard.RequirePermission("deliverables.read"), deps.Deliverables.List)
	deliverables.Get("/:id/versions", deps.Guard.RequirePermission("deliverables.read"), deps.Deliverables.Versions)
	deliverables.Post("/:id/versions", deps.Guard.RequirePermission("deliverables.write"), deps.Deliverables.Submit)

	// Trancher demande un droit a part, que le role client porte aussi : c'est
	// le seul geste d'ecriture que le portail lui accorde.
	deliverables.Put("/:id/milestone", deps.Guard.RequirePermission("deliverables.write"), deps.Milestones.AttachDeliverable)

	deliverables.Post("/:id/decision", deps.Guard.RequirePermission("deliverables.validate"), deps.Deliverables.Decide)

	// Referentiel des prestations de l'agence.
	//
	// Il n'a pas de vue a lui seul : c'est une nomenclature qu'on tient a jour,
	// et les quatre verbes suffisent. Sous les droits des projets — c'est le
	// module qui la porte, et elle n'a pas de permission propre.
	services := r.Group("/services")
	services.Get("", deps.Guard.RequirePermission("projects.read"), deps.Services.List)
	services.Post("", deps.Guard.RequirePermission("projects.write"), deps.Services.Create)
	services.Patch("/:id", deps.Guard.RequirePermission("projects.write"), deps.Services.Update)
	services.Delete("/:id", deps.Guard.RequirePermission("projects.write"), deps.Services.Delete)

	// Temps passe.
	//
	// Pas de parametre de compte : chacun saisit et relit le sien, et
	// l'identifiant vient de la session. Sous `time.write`, la permission que
	// l'ecran des roles propose pour ce geste.
	temps := r.Group("/time-entries")
	temps.Get("", deps.Guard.RequirePermission("time.write"), deps.TimeEntries.Sheet)
	temps.Post("", deps.Guard.RequirePermission("time.write"), deps.TimeEntries.Create)
	temps.Patch("/:id", deps.Guard.RequirePermission("time.write"), deps.TimeEntries.Update)
	temps.Delete("/:id", deps.Guard.RequirePermission("time.write"), deps.TimeEntries.Delete)

	// Integration Git : l'adresse du webhook et son secret, pour les admins.
	git := r.Group("/integrations/git")
	git.Get("", deps.Guard.RequirePermission("users.write"), deps.Git.Settings)
	git.Post("/rotate", deps.Guard.RequirePermission("users.write"), deps.Git.Rotate)
	git.Get("/actions-token", deps.Guard.RequirePermission("users.write"), deps.SiteUpdates.TokenStatus)
	git.Put("/actions-token", deps.Guard.RequirePermission("users.write"), deps.SiteUpdates.SetToken)
	git.Delete("/actions-token", deps.Guard.RequirePermission("users.write"), deps.SiteUpdates.ClearToken)

	// Le chrono : un par personne, qui devient une saisie a l'arret.
	timer := r.Group("/time-timer")
	timer.Get("", deps.Guard.RequirePermission("time.write"), deps.Timer.Get)
	timer.Post("", deps.Guard.RequirePermission("time.write"), deps.Timer.Start)
	timer.Post("/stop", deps.Guard.RequirePermission("time.write"), deps.Timer.Stop)
	timer.Delete("", deps.Guard.RequirePermission("time.write"), deps.Timer.Discard)

	// Rapports de temps : le temps de toute l'equipe, d'ou une permission a
	// part. Lire les heures des autres n'est pas le geste de pointer les siennes.
	rapports := r.Group("/time-reports")
	rapports.Get("", deps.Guard.RequirePermission("time.read"), deps.TimeReports.Report)
	rapports.Get("/entries", deps.Guard.RequirePermission("time.read"), deps.TimeReports.Entries)
	rapports.Get("/export", deps.Guard.RequirePermission("time.read"), deps.TimeReports.Export)

	// Applications jointes depuis le rail.
	//
	// La lecture est ouverte a tout compte connecte : le rail s'affiche sur
	// chaque page, et exiger un droit d'administration le viderait pour la
	// moitie de l'equipe. Les modifier reste reserve.
	apps := r.Group("/sidebar-apps")
	apps.Get("", deps.Guard.Authenticated, deps.SidebarApps.List)

	// Les logos precedent « /:id » : montes apres, « logos » serait lu comme un
	// identifiant et rejete par l'analyse de l'UUID.
	apps.Get("/logos/:key", deps.Guard.Authenticated, deps.SidebarApps.Logo)

	apps.Post("", deps.Guard.RequirePermission("users.write"), deps.SidebarApps.Create)
	apps.Patch("/:id", deps.Guard.RequirePermission("users.write"), deps.SidebarApps.Update)
	apps.Delete("/:id", deps.Guard.RequirePermission("users.write"), deps.SidebarApps.Delete)
	apps.Post("/:id/logo", deps.Guard.RequirePermission("users.write"), deps.SidebarApps.UploadLogo)
	apps.Delete("/:id/logo", deps.Guard.RequirePermission("users.write"), deps.SidebarApps.DeleteLogo)

	// Repasse le logo en automatique : la demande est enregistree, le job la
	// sert. Monte avant « /:id/logo » ne changerait rien, les chemins ne se
	// confondant pas.
	apps.Post("/:id/logo/auto", deps.Guard.RequirePermission("users.write"), deps.SidebarApps.RefetchLogo)

	// Notifications du compte appelant. Aucune permission a verifier au-dela de
	// l'authentification : chacun ne voit que les siennes, la clause est dans
	// la requete.
	notifications := r.Group("/notifications")
	notifications.Get("", deps.Notifications.List)
	// Le flux precede « /:id » : monte apres, « stream » serait lu comme un
	// identifiant et rejete par l'analyse de l'UUID.
	notifications.Get("/stream", deps.Notifications.Stream)
	notifications.Post("/read", deps.Notifications.MarkAllRead)
	notifications.Post("/:id/read", deps.Notifications.MarkRead)
	tasks.Get("/:id/comments", deps.Guard.RequirePermission("tasks.read"), deps.Tasks.Comments)
	tasks.Post("/:id/comments", deps.Guard.RequirePermission("tasks.write"), deps.Tasks.AddComment)

	// Les sous-taches se modifient par leur propre identifiant : passer par la
	// tache imposerait de la retrouver pour cocher une case.
	subtasks := r.Group("/subtasks")
	subtasks.Patch("/:id", deps.Guard.RequirePermission("tasks.write"), deps.Tasks.UpdateSubtask)
	subtasks.Delete("/:id", deps.Guard.RequirePermission("tasks.write"), deps.Tasks.DeleteSubtask)
}
