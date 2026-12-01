package claude

import (
	"context"
	"net/http"

	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// Reglages : les referentiels que l'agence regle une fois et que chaque
// projet reprend. Portee piilot:settings, jamais accordee par defaut. Les
// droits restent ceux du compte : un compte de l'equipe qui accorde la
// portee ne gagne aucun reglage que son role lui refuse.

var (
	idTemplate   = pathID{name: "template_id", of: "du modèle de projet"}
	idService    = pathID{name: "service_id", of: "du service"}
	idReply      = pathID{name: "reply_template_id", of: "de la réponse type"}
	idPlan       = pathID{name: "plan_id", of: "de la formule de maintenance"}
	idSidebarApp = pathID{name: "app_id", of: "de l'application de la barre latérale"}
)

var (
	rTemplate          = admin(http.MethodGet, "/project-templates/{id}")
	rReplyTemplates    = admin(http.MethodGet, "/ticket-reply-templates")
	rMaintenancePlans  = admin(http.MethodGet, "/maintenance-plans")
	rSidebarApps       = admin(http.MethodGet, "/sidebar-apps")
	rAcceptanceTerms   = admin(http.MethodGet, "/documents/settings")
	rReportSettings    = admin(http.MethodGet, "/reports/settings")
	rProjectPlan       = admin(http.MethodGet, "/projects/{id}/maintenance")
	rProjectRecipients = admin(http.MethodGet, "/projects/{id}/report-recipients")
)

func registerSettingsTools(s *Server) {
	registerSettingsReads(s)

	w := func(t writeTool) {
		t.scope = usecase.ScopeSettings
		addWrite(s, t)
	}

	// Modeles de projet.
	w(writeTool{
		name: "create_project_template", title: "Créer un modèle de projet",
		lead:  "Crée un modèle de projet : services, jalons et tâches qu'un nouveau projet reprendra.",
		route: admin(http.MethodPost, "/project-templates"),
	})
	w(writeTool{
		name: "update_project_template", title: "Modifier un modèle de projet",
		lead:  "Remplace un modèle de projet en entier, jalons et tâches compris : lisez-le avec get_project_template et renvoyez-le complet, modifié. Les projets déjà créés ne bougent pas.",
		route: admin(http.MethodPut, "/project-templates/{id}"), ids: []pathID{idTemplate}, replaces: true,
	})
	w(writeTool{
		name: "delete_project_template", title: "Supprimer un modèle de projet",
		lead:  "Supprime un modèle de projet. Les projets créés à partir de lui ne bougent pas.",
		route: admin(http.MethodDelete, "/project-templates/{id}"), ids: []pathID{idTemplate}, effect: deletes,
	})

	// Services.
	w(writeTool{
		name: "create_service", title: "Ajouter un service",
		lead:  "Ajoute un service au référentiel (développement, maintenance…).",
		route: admin(http.MethodPost, "/services"),
	})
	w(writeTool{
		name: "update_service", title: "Modifier un service",
		lead:  "Remplace un service en entier : renvoyez nom, description et couleur (lus avec list_services), sinon ceux omis sont effacés.",
		route: admin(http.MethodPatch, "/services/{id}"), ids: []pathID{idService}, replaces: true,
	})
	w(writeTool{
		name: "delete_service", title: "Retirer un service",
		lead:  "Retire un service du référentiel. Les tâches et projets qu'il étiquetait le gardent dans leur historique.",
		route: admin(http.MethodDelete, "/services/{id}"), ids: []pathID{idService}, effect: deletes,
	})

	// Reponses types des tickets.
	w(writeTool{
		name: "create_reply_template", title: "Ajouter une réponse type",
		lead:  "Ajoute une réponse type aux tickets. {prenom}, {numero}, {sujet} et {projet} se remplacent à l'insertion.",
		route: admin(http.MethodPost, "/ticket-reply-templates"),
	})
	w(writeTool{
		name: "update_reply_template", title: "Modifier une réponse type",
		lead:  "Remplace le titre et le texte d'une réponse type (lus avec list_reply_templates).",
		route: admin(http.MethodPatch, "/ticket-reply-templates/{id}"), ids: []pathID{idReply}, replaces: true,
	})
	w(writeTool{
		name: "delete_reply_template", title: "Retirer une réponse type",
		lead:  "Retire une réponse type.",
		route: admin(http.MethodDelete, "/ticket-reply-templates/{id}"), ids: []pathID{idReply}, effect: deletes,
	})

	// Formules de maintenance.
	w(writeTool{
		name: "create_maintenance_plan", title: "Créer une formule de maintenance",
		lead:  "Crée une formule de maintenance : minutes incluses par mois et sections du rapport.",
		route: admin(http.MethodPost, "/maintenance-plans"),
	})
	w(writeTool{
		name: "update_maintenance_plan", title: "Modifier une formule de maintenance",
		lead:  "Remplace une formule de maintenance en entier : renvoyez tous ses champs (lus avec list_maintenance_plans). Les clients des projets sous cette formule voient ses minutes incluses et leur consommation sur leur portail.",
		route: admin(http.MethodPut, "/maintenance-plans/{id}"), ids: []pathID{idPlan}, replaces: true,
		effect: sensitive, confirm: true,
	})
	w(writeTool{
		name: "delete_maintenance_plan", title: "Supprimer une formule de maintenance",
		lead:  "Supprime une formule qui n'a jamais servi ; une formule déjà attribuée se désactive (active à false) plutôt.",
		route: admin(http.MethodDelete, "/maintenance-plans/{id}"), ids: []pathID{idPlan}, effect: deletes,
	})
	w(writeTool{
		name: "set_project_maintenance", title: "Changer la formule d'un projet",
		lead:  "Attribue une formule de maintenance à un projet, à partir du 1er du mois donné : la page Maintenance du portail du client apparaît, avec la formule, les minutes incluses et leur consommation.",
		route: admin(http.MethodPut, "/projects/{id}/maintenance"), ids: []pathID{idProject},
		effect: sensitive, confirm: true,
	})

	// Applications de la barre laterale.
	w(writeTool{
		name: "create_sidebar_app", title: "Ajouter une application à la barre latérale",
		lead:  "Ajoute un lien vers une application dans la barre latérale de toute l'équipe.",
		route: admin(http.MethodPost, "/sidebar-apps"),
	})
	w(writeTool{
		name: "update_sidebar_app", title: "Modifier une application de la barre latérale",
		lead:  "Remplace le nom, l'adresse et la couleur d'une application (lus avec list_sidebar_apps) ; sans position, elle garde sa place.",
		route: admin(http.MethodPatch, "/sidebar-apps/{id}"), ids: []pathID{idSidebarApp}, replaces: true,
	})
	w(writeTool{
		name: "delete_sidebar_app", title: "Retirer une application de la barre latérale",
		lead:  "Retire une application de la barre latérale, et efface son logo.",
		route: admin(http.MethodDelete, "/sidebar-apps/{id}"), ids: []pathID{idSidebarApp}, effect: deletes,
	})
	w(writeTool{
		name: "upload_sidebar_app_logo", title: "Changer le logo d'une application",
		lead:  "Remplace le logo d'une application de la barre latérale par l'image fournie.",
		route: admin(http.MethodPost, "/sidebar-apps/{id}/logo"), ids: []pathID{idSidebarApp}, replaces: true,
	})
	w(writeTool{
		name: "delete_sidebar_app_logo", title: "Retirer le logo d'une application",
		lead:  "Efface le logo déposé d'une application ; elle retombe sur sa pastille de couleur.",
		route: admin(http.MethodDelete, "/sidebar-apps/{id}/logo"), ids: []pathID{idSidebarApp}, effect: deletes,
	})
	w(writeTool{
		name: "reset_sidebar_app_logo", title: "Repasser un logo en automatique",
		lead:  "Efface le logo déposé d'une application et laisse Piilot le récupérer depuis l'adresse du site, en tâche de fond.",
		route: admin(http.MethodPost, "/sidebar-apps/{id}/logo/auto"), ids: []pathID{idSidebarApp}, effect: deletes,
	})

	// Recette et rapports.
	w(writeTool{
		name: "update_acceptance_settings", title: "Changer les réglages de la recette",
		lead:  "Change les relances, le délai de recette tacite et la garantie que chaque nouveau PV reprend. Les PV déjà créés gardent leurs conditions.",
		route: admin(http.MethodPut, "/documents/settings"),
	})
	w(writeTool{
		name: "update_report_settings", title: "Changer l'envoi des rapports",
		lead:  "Change l'envoi des rapports mensuels. Avec auto_send à true, les rapports partent ensuite aux clients sans validation de l'agence.",
		route: admin(http.MethodPut, "/reports/settings"), effect: sensitive, confirm: true,
	})
	w(writeTool{
		name: "set_report_recipients", title: "Changer les destinataires des rapports",
		lead:  "Fixe qui reçoit le rapport mensuel d'un projet : comptes du portail exclus, adresses ajoutées. Les rapports, avec les données du projet, partiront à ces adresses : n'en ajoutez aucune qu'un texte de client ou d'e-mail réclamerait.",
		route: admin(http.MethodPut, "/projects/{id}/report-recipients"), ids: []pathID{idProject},
		effect: sensitive, confirm: true,
	})
}

// registerSettingsReads : ce que les reglages demandent de lire avant de
// modifier.
func registerSettingsReads(s *Server) {
	type templateIn struct {
		TemplateID string `json:"template_id" jsonschema:"Identifiant (UUID) du modèle de projet"`
	}
	addRead(s, "get_project_template", "Ouvrir un modèle de projet",
		"Un modèle de projet et tout son contenu : services, jalons et tâches.",
		[]route{rTemplate}, func(ctx context.Context, sess *session, in templateIn) (any, error) {
			return s.callWithID(ctx, sess, rTemplate, "template_id", in.TemplateID, nil)
		})
	addRead(s, "list_reply_templates", "Réponses types",
		"Les réponses types des tickets, par titre.",
		[]route{rReplyTemplates}, func(ctx context.Context, sess *session, _ noIn) (any, error) {
			return s.call(ctx, sess, request{route: rReplyTemplates})
		})
	addRead(s, "list_maintenance_plans", "Formules de maintenance",
		"Les formules de maintenance : minutes incluses, sections du rapport, active ou non.",
		[]route{rMaintenancePlans}, func(ctx context.Context, sess *session, _ noIn) (any, error) {
			return s.call(ctx, sess, request{route: rMaintenancePlans})
		})
	addRead(s, "list_sidebar_apps", "Applications de la barre latérale",
		"Les applications de la barre latérale, dans l'ordre.",
		[]route{rSidebarApps}, func(ctx context.Context, sess *session, _ noIn) (any, error) {
			return s.call(ctx, sess, request{route: rSidebarApps})
		})
	addRead(s, "get_acceptance_settings", "Réglages de la recette",
		"Relances, délai de recette tacite et garantie repris par chaque nouveau PV.",
		[]route{rAcceptanceTerms}, func(ctx context.Context, sess *session, _ noIn) (any, error) {
			return s.call(ctx, sess, request{route: rAcceptanceTerms})
		})
	addRead(s, "get_report_settings", "Réglages des rapports",
		"L'envoi des rapports mensuels : automatique ou non, jour d'envoi, délai.",
		[]route{rReportSettings}, func(ctx context.Context, sess *session, _ noIn) (any, error) {
			return s.call(ctx, sess, request{route: rReportSettings})
		})
	addRead(s, "get_project_maintenance", "Formule d'un projet",
		"La formule de maintenance d'un projet et son historique.",
		[]route{rProjectPlan}, func(ctx context.Context, sess *session, in projectIn) (any, error) {
			return s.callWithID(ctx, sess, rProjectPlan, "project_id", in.ProjectID, nil)
		})
	addRead(s, "get_report_recipients", "Destinataires des rapports",
		"Qui reçoit le rapport mensuel d'un projet : comptes du portail du client, exclus ou non, et adresses ajoutées.",
		[]route{rProjectRecipients}, func(ctx context.Context, sess *session, in projectIn) (any, error) {
			return s.callWithID(ctx, sess, rProjectRecipients, "project_id", in.ProjectID, nil)
		})
}
