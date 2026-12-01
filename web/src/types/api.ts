/**
 * Alias de confort au-dessus du contrat genere.
 *
 * Ce fichier s'ecrit a la main ; `./api-generated.ts` est ecrase par
 *
 *   npm run api:types
 *
 * qui le regenere depuis /openapi.json servi par l'API. La separation
 * est deliberee : sans elle, chaque regeneration effacerait les alias et le
 * code applicatif devrait manipuler
 * `components['schemas']['User']` partout.
 *
 * Un type qui n'est PAS ici vient forcement de la spec. S'il manque, c'est
 * l'API qu'il faut completer, pas ce fichier — cote Go, un test verifie que la
 * spec decrit exactement les routes montees.
 */
import type { components, paths } from './api-generated'

export type { paths }

/** Format d'erreur unique de l'API. Brancher sur `code`, jamais sur `message`. */
export type ApiError = components['schemas']['Error']

/**
 * Identite de l'appelant.
 *
 * `role` est un `string` et non une union fermee : les roles vivent en base et
 * la liste peut s'etendre sans redeploiement. Fermer le type ici recreerait en
 * TypeScript la contrainte que le RBAC a justement supprimee.
 */
export type User = components['schemas']['User']
export type UpdateProfileRequest = components['schemas']['UpdateProfileRequest']

/** Enveloppe rendue par login, refresh et me. Les jetons sont dans les cookies. */
export type SessionResponse = components['schemas']['SessionResponse']

/** Fiche d'un ticket : en-tete, coordonnees et registre. */
export type TicketDetail = components['schemas']['TicketDetail']

/** Une entree du registre : un message ou un changement d'etat. */
export type TicketEntry = components['schemas']['TicketEntry']

/** Qui a parle ou agi sur un ticket. */
export type TicketPerson = components['schemas']['TicketPerson']

/** Ligne du tableau « Tickets ». */
export type Ticket = components['schemas']['Ticket']

/** Nature d'un ticket : anomalie, evolution ou assistance. */
export type TicketTracker = Ticket['tracker']

/** Etat d'avancement d'un ticket. */
export type TicketStatus = Ticket['status']

/** Gravite d'un ticket. */
export type TicketPriority = Ticket['priority']

/** Agregats du tableau de bord. */
export type DashboardSummary = components['schemas']['DashboardSummary']

/** Rapports de temps : en-tete (totaux, evolution, regroupement) et detail. */
export type TimeReport = components['schemas']['TimeReport']
export type ReportEntryPage = components['schemas']['ReportEntryPage']

/** Une nature de tache et ce qu'elle porte par etat, pour le graphique
 *  « Avancement des taches ». */
export type TaskProgress = components['schemas']['TaskProgress']

/** Projet tel que la vue liste l'affiche. Contrat cible lui aussi. */
export type Project = components['schemas']['Project']

/** Etat du budget d'un projet : sans budget, sain, a surveiller, depasse. */
export type BudgetState = Project['budget_state']

/** Barres du graphique « Charge par projet », membres de « Equipe
 *  aujourd'hui » et cases de « Activite par jour ». */
export type ProjectLoad = components['schemas']['ProjectLoad']
export type TeamDay = components['schemas']['TeamDay']
export type DayActivity = components['schemas']['DayActivity']

/** Enveloppe de pagination des listes de projets. */
export type ProjectPage = components['schemas']['ProjectPage']

/* -------------------------------------------------------------------------
 * Module PM. Ces types viennent des endpoints reellement ecrits, pas d'un
 * contrat cible : le module projets et taches repond en base.
 * ------------------------------------------------------------------------- */

/** En-tete d'un projet : ce que le chassis affiche, quel que soit l'onglet. */
export type ProjectDetail = components['schemas']['ProjectDetail']

/** Projet etoile, tel que les raccourcis de la barre laterale l'affichent. */
export type ProjectShortcut = components['schemas']['ProjectShortcut']

/** Identite reduite : pastille d'avatar, nom dans une liste. */
export type Person = components['schemas']['Person']

/** Client de l'agence, tel que le champ du formulaire de projet le propose. */
export type Client = components['schemas']['Client']

/** Ligne du tableau « Clients » : le meme client, avec ses agregats. */
export type CrmClient = components['schemas']['CrmClient']

/** Enveloppe paginee du tableau « Clients ». */
export type CrmClientPage = components['schemas']['CrmClientPage']

/** Contact reduit : ce qu'une ligne de client montre de son interlocuteur. */
export type ContactRef = components['schemas']['ContactRef']

/** Kanban commercial : toutes les cartes, bornees. */
export type CrmClientBoard = components['schemas']['CrmClientBoard']

/** Etape du pipeline commercial, tiree de la spec plutot que reecrite. */
export type ClientStatus = NonNullable<CrmClient['status']>
export type ClientKind = CrmClient['kind']
export type CreateClientRequest = components['schemas']['CreateClientRequest']

/** Tout ce que la fiche d'un client affiche, en un appel. */
export type CrmClientDetail = components['schemas']['CrmClientDetail']

/** Projet du client, reduit a ce que sa fiche montre. */
export type ClientProject = components['schemas']['ClientProject']

/** Compte de portail rattache a un client. */
export type PortalAccount = components['schemas']['PortalAccount']

/** Entree d'un menu de contacts : un ContactRef qui dit s'il est encore libre. */
export type ContactOption = components['schemas']['ContactOption']

/** Ligne du tableau « Contacts ». */
export type CrmContact = components['schemas']['CrmContact']

/** Enveloppe paginee du tableau « Contacts ». */
export type CrmContactPage = components['schemas']['CrmContactPage']

/** Carte du tableau des taches. */
export type TaskSummary = components['schemas']['TaskSummary']

/** Carte de l'ecran « Taches » : une TaskSummary qui porte le nom de son projet. */
export type TaskListItem = components['schemas']['TaskListItem']

/** Une page de la vue liste de l'ecran « Taches ». */
export type TaskPage = components['schemas']['TaskPage']

/** Vue kanban de l'ecran « Taches » : plafonnee par colonne. */
export type GlobalTaskBoard = components['schemas']['GlobalTaskBoard']

/** Contenu de l'onglet « Tâches » d'un projet, plafonne par colonne. */
export type TaskBoard = components['schemas']['TaskBoard']

/** Total de chaque colonne d'un kanban, filtres compris. */
export type TaskColumns = components['schemas']['TaskColumns']

/** Tout ce que le panneau lateral affiche a son ouverture. */
export type TaskDetail = components['schemas']['TaskDetail']

/** Ligne a cocher du panneau. */
export type Subtask = components['schemas']['Subtask']

/** Message de l'onglet « Commentaires ». */
export type TaskComment = components['schemas']['TaskComment']

/** Ligne du journal d'activite d'une tache. */
export type TaskActivity = components['schemas']['TaskActivity']

/**
 * Statuts, tires de la spec plutot que reecrits.
 *
 * L'union vient de l'enum OpenAPI : ajouter une colonne au tableau cote API
 * fait echouer la compilation du front la ou le nouveau cas n'est pas traite,
 * au lieu de le laisser passer silencieusement.
 */
export type TaskStatus = NonNullable<TaskSummary['status']>
export type ProjectStatus = NonNullable<ProjectDetail['status']>
export type TaskPriority = NonNullable<TaskSummary['priority']>
export type ProjectPriority = NonNullable<ProjectDetail['priority']>

/** Piece jointe, d'un projet ou d'une tache. Le contenu se lit par /files/{id}. */
export type Attachment = components['schemas']['Attachment']

/** Chiffres d'en-tete du module PM, avec leur evolution sur trente jours. */
export type DashboardMetric = components['schemas']['Metric']
export type DashboardMonth = components['schemas']['DashboardMonth']
export type StatusCount = components['schemas']['StatusCount']

/**
 * Une ligne du panneau de notifications.
 *
 * Nommee `AppNotification` : `Notification` est deja pris par l'API du
 * navigateur, et l'ombrer ferait passer un type pour l'autre sans que rien ne
 * le signale.
 */
export type AppNotification = components['schemas']['Notification']

export type NotificationFeed = components['schemas']['NotificationFeed']

/** Ligne de l'ecran « Livrables ». */
export type Deliverable = components['schemas']['Deliverable']

/** brouillon, en_attente, valide ou retours. */
export type DeliverableStatus = Deliverable['status']

/** Une version dans le fil d'un livrable. */
export type DeliverableEntry = components['schemas']['DeliverableEntry']

/** Prestation du referentiel de l'agence. */
export type Service = components['schemas']['Service']

/** Service porte par un projet ou une tache, reduit a sa pastille. */
export type ServiceTag = components['schemas']['ServiceTag']

/** Application jointe depuis le rail de la barre latérale. */
export type SidebarApp = components['schemas']['SidebarApp']

/** Ligne de pointage. */
export type TimeEntry = components['schemas']['TimeEntry']
export type Timer = components['schemas']['Timer']
export type PullRequest = components['schemas']['PullRequest']
export type GitSettings = components['schemas']['GitSettings']

/** Feuille de temps : les lignes d'une plage, leur total, et le total par jour. */
export type TimeSheet = components['schemas']['TimeSheet']

/** Etat de la mise a jour de l'instance, pour les admins. */
export type UpdateStatus = components['schemas']['UpdateStatus']

/** Comptes et roles : lignes, invitations, liens rendus une seule fois, matrice. */
export type Account = components['schemas']['Account']
export type AccountPage = components['schemas']['AccountPage']
export type Invitation = components['schemas']['Invitation']
export type InvitationList = components['schemas']['InvitationList']
export type SentLink = components['schemas']['SentLink']
export type InviteResult = components['schemas']['InviteResult']
export type RoleMatrix = components['schemas']['RoleMatrix']
export type RoleInfo = components['schemas']['RoleInfo']
export type PermissionInfo = components['schemas']['PermissionInfo']
export type InvitationView = components['schemas']['InvitationView']


/** Page « Mon travail » : ce qui attend la personne connectee. */
export type MyWork = components['schemas']['MyWork']
export type WorkTask = components['schemas']['WorkTask']
export type WorkTicket = components['schemas']['WorkTicket']
export type WorkDeliverable = components['schemas']['WorkDeliverable']
export type WorkProject = components['schemas']['WorkProject']

/** Jalons d'un projet, et le planning qui les reprend. */
export type Milestone = components['schemas']['Milestone']
export type MilestoneDeliverable = components['schemas']['MilestoneDeliverable']
export type Planning = components['schemas']['Planning']
export type PlanningItem = components['schemas']['PlanningItem']

/** Modeles de projet. */
export type ProjectTemplate = components['schemas']['ProjectTemplate']
export type ProjectTemplateSummary = components['schemas']['ProjectTemplateSummary']
export type TemplateMilestone = components['schemas']['TemplateMilestone']
export type TemplateTask = components['schemas']['TemplateTask']

/** Journal de la relation client. */
export type Interaction = components['schemas']['Interaction']
export type InteractionKind = Interaction['kind']

/** Portail client. */
export type PortalProject = components['schemas']['PortalProject']
export type PortalProjectDetail = components['schemas']['PortalProjectDetail']
export type PortalDeliverable = components['schemas']['PortalDeliverable']
export type PortalReview = components['schemas']['PortalReview']
export type PortalContact = components['schemas']['PortalContact']
export type BackupStatus = components['schemas']['BackupStatus']
export type BackupInfo = components['schemas']['BackupInfo']
export type PortalDeliverableDetail = components['schemas']['PortalDeliverableDetail']
export type PortalVersion = components['schemas']['PortalVersion']
export type PortalFile = components['schemas']['PortalFile']
export type PortalTicket = components['schemas']['PortalTicket']
export type PortalTicketDetail = components['schemas']['PortalTicketDetail']
export type PortalTicketEntry = components['schemas']['PortalTicketEntry']

export type ReplyTemplate = components['schemas']['ReplyTemplate']
export type InboundSettings = components['schemas']['InboundSettings']
export type InboundItem = components['schemas']['InboundItem']
export type InboundDetail = components['schemas']['InboundDetail']
export type AuditItem = components['schemas']['AuditItem']
export type PortalDashboard = components['schemas']['PortalDashboard']
export type PortalActivityItem = components['schemas']['PortalActivityItem']
export type PortalAction = components['schemas']['PortalAction']
export type PortalJourney = components['schemas']['PortalJourney']
export type PortalJourneyStep = components['schemas']['PortalJourneyStep']

// Modules et disponibilite des sites
export type Module = components['schemas']['Module']
export type UptimeSettings = components['schemas']['UptimeSettings']
export type CoolifySettings = components['schemas']['CoolifySettings']
export type CoolifyApplication = components['schemas']['CoolifyApplication']
export type GitSync = components['schemas']['GitSync']
export type ProjectCoolify = components['schemas']['ProjectCoolify']
export type ProjectCoolifyApplication = components['schemas']['ProjectCoolifyApplication']
export type UptimeMonitor = components['schemas']['UptimeMonitor']
export type UptimeIncident = components['schemas']['UptimeIncident']
export type ProjectUptime = components['schemas']['ProjectUptime']
export type ProjectUptimeSite = components['schemas']['ProjectUptimeSite']
export type UptimeDay = components['schemas']['UptimeDay']
export type AnalyticsSettings = components['schemas']['AnalyticsSettings']
export type AnalyticsWebsite = components['schemas']['AnalyticsWebsite']
export type ProjectAnalytics = components['schemas']['ProjectAnalytics']
export type Statistics = components['schemas']['Statistics']
export type StatisticsData = components['schemas']['StatisticsData']
export type StatisticsTotals = components['schemas']['StatisticsTotals']
export type StatisticsPoint = components['schemas']['StatisticsPoint']
export type StatisticsRow = components['schemas']['StatisticsRow']
export type ClientSites = components['schemas']['ClientSites']
export type PortalUptimeSite = components['schemas']['PortalUptimeSite']
export type AudienceSite = components['schemas']['AudienceSite']
export type PortalSiteHealth = components['schemas']['PortalSiteHealth']
export type PortalHealthSite = components['schemas']['PortalHealthSite']
export type PortalIncident = components['schemas']['PortalIncident']
export type SiteCertificate = components['schemas']['SiteCertificate']
export type SiteHealth = PortalSiteHealth['health']
export type MaintenancePlan = components['schemas']['MaintenancePlan']
export type ProjectMaintenance = components['schemas']['ProjectMaintenance']
export type MaintenanceSummary = components['schemas']['MaintenanceSummary']
export type InterventionItem = components['schemas']['InterventionItem']
export type PortalIntervention = components['schemas']['PortalIntervention']
export type InterventionKind = components['schemas']['Intervention']['kind']
export type Report = components['schemas']['Report']
export type ReportData = components['schemas']['ReportData']
export type ReportListItem = components['schemas']['ReportListItem']
export type ReportSettings = components['schemas']['ReportSettings']
export type ReportRecipients = components['schemas']['ReportRecipients']
export type SiteSources = components['schemas']['SiteSources']
export type SiteUpdates = components['schemas']['SiteUpdates']
export type PortalReport = components['schemas']['PortalReport']

/** Carte « Discord » du compte connecte, et le code qu'il tire pour se lier. */
export type DiscordStatus = components['schemas']['DiscordStatus']
export type DiscordCode = components['schemas']['DiscordCode']

/** Connecteur Claude : la carte du compte, ses connexions, et une demande a consentir. */
export type ClaudeAccount = components['schemas']['ClaudeAccount']
export type ClaudeConnection = components['schemas']['ClaudeConnection']
export type OAuthConsent = components['schemas']['OAuthConsent']

/** Import CSV : un import, son detail (colonnes, apercu), une page de l'historique et une ligne du rapport. */
export type ImportItem = components['schemas']['ImportItem']
export type ImportDetail = components['schemas']['ImportDetail']
export type ImportPage = components['schemas']['ImportPage']
export type ImportRow = components['schemas']['ImportRow']
export type ImportRowPage = components['schemas']['ImportRowPage']
export type DataField = components['schemas']['DataField']

/** RGPD : exports de donnees, effacements planifies et delais en vigueur. */
export type RgpdExportItem = components['schemas']['RgpdExportItem']
export type RgpdExportPage = components['schemas']['RgpdExportPage']
export type RgpdErasureItem = components['schemas']['RgpdErasureItem']
export type RgpdErasurePage = components['schemas']['RgpdErasurePage']
export type RgpdSettings = components['schemas']['RgpdSettings']

/** Documents de projet : devis, cahier des charges, DPA… et les accusés du client. */
export type DocumentKind = components['schemas']['DocumentKind']
export type DocumentExpects = components['schemas']['DocumentExpects']
export type DocumentStatus = components['schemas']['DocumentStatus']
export type ProjectDocumentItem = components['schemas']['ProjectDocumentItem']
export type ProjectDocumentsPage = components['schemas']['ProjectDocumentsPage']
export type ProjectDocumentDetail = components['schemas']['ProjectDocumentDetail']
export type DocumentVersionEntry = components['schemas']['DocumentVersionEntry']
export type DocumentAcknowledgement = components['schemas']['DocumentAcknowledgement']
export type PortalDocumentItem = components['schemas']['PortalDocumentItem']
export type PortalDocumentDetail = components['schemas']['PortalDocumentDetail']
export type PortalDocumentVersion = components['schemas']['PortalDocumentVersion']

/** PV de recette : brouillon, emission, reponse du client, reserves et garantie. */
export type AcceptanceStatus = components['schemas']['AcceptanceStatus']
export type AcceptanceOutcome = components['schemas']['AcceptanceOutcome']
export type AcceptanceTerms = components['schemas']['AcceptanceTerms']
export type DocumentSettings = components['schemas']['DocumentSettings']
export type AcceptanceReportSummary = components['schemas']['AcceptanceReportSummary']
export type AcceptanceReportDetail = components['schemas']['AcceptanceReportDetail']
export type AcceptanceItem = components['schemas']['AcceptanceItem']
export type AcceptanceCandidate = components['schemas']['AcceptanceCandidate']
export type AcceptanceReservation = components['schemas']['AcceptanceReservation']
export type UpdateAcceptanceReport = components['schemas']['UpdateAcceptanceReport']
export type PortalAcceptanceReport = components['schemas']['PortalAcceptanceReport']
export type PortalAcceptanceSummary = components['schemas']['PortalAcceptanceSummary']
export type AcceptanceDecisionRequest = components['schemas']['AcceptanceDecisionRequest']

/** Etapes bloquees : ce qui manque a un projet pour une etape, et les derogations. */
export type StageMissing = components['schemas']['StageMissing']
export type StageOverride = components['schemas']['StageOverride']
export type ProjectStage = components['schemas']['ProjectStage']

/** Avenants : evolution chiffree partie d'un ticket, reponse du client, report. */
export type AmendmentStatus = components['schemas']['AmendmentStatus']
export type AmendmentSummary = components['schemas']['AmendmentSummary']
export type AmendmentDetail = components['schemas']['AmendmentDetail']
export type UpdateAmendment = components['schemas']['UpdateAmendment']
export type PortalAmendment = components['schemas']['PortalAmendment']
export type PortalAmendmentSummary = components['schemas']['PortalAmendmentSummary']
export type AmendmentDecisionRequest = components['schemas']['AmendmentDecisionRequest']

/** Exemplaires signes hors plateforme (1.7.2) : deposes par l'admin a cote de l'original. */
export type SignedCopy = components['schemas']['SignedCopy']
export type PortalSignedCopy = components['schemas']['PortalSignedCopy']
export type SignedCopyChannel = components['schemas']['SignedCopyChannel']
export type SignedCopyTarget = components['schemas']['SignedCopyTarget']
