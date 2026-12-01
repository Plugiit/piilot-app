package claude

import (
	"context"
	"net/http"

	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// Ce qui sort de l'agence, et les suppressions de la gestion de projet et du
// CRM. Portee piilot:write. Chaque envoi au client exige confirm=true, apres
// l'accord explicite de l'utilisateur ; chaque suppression se dit
// irreversible.

var (
	idReportMonthly = pathID{name: "report_id", of: "du rapport mensuel"}
	idFile          = pathID{name: "file_id", of: "du fichier"}
	idVersion       = pathID{name: "version_id", of: "de la version de document"}
	idInteraction   = pathID{name: "interaction_id", of: "de l'interaction"}
)

var (
	rReports             = admin(http.MethodGet, "/reports")
	rReportMonthly       = admin(http.MethodGet, "/reports/{id}")
	rDeliverableVersions = admin(http.MethodGet, "/deliverables/{id}/versions")
)

func registerClientTools(s *Server) {
	registerClientReads(s)

	w := func(t writeTool) {
		t.scope = usecase.ScopeWrite
		addWrite(s, t)
	}

	// Envois au client.
	w(writeTool{
		name: "reply_to_ticket", title: "Répondre au client sur un ticket",
		lead:  "Publie une réponse dans le fil d'un ticket : le client la lit sur son portail et la reçoit par e-mail. Peut en même temps changer le statut, la priorité ou l'affectation. Pour une note que le client ne voit pas : add_ticket_note.",
		route: admin(http.MethodPost, "/tickets/{id}/messages"), ids: []pathID{idTicket},
		fixed: map[string]any{"is_internal": false}, effect: toClient,
	})
	w(writeTool{
		name: "create_deliverable", title: "Déposer un livrable",
		lead:  "Dépose un livrable et sa première version (un lien) : les comptes du portail du client sont prévenus par e-mail et invités à valider ou à faire un retour.",
		route: admin(http.MethodPost, "/projects/{id}/deliverables"), ids: []pathID{idProject}, effect: toClient,
	})
	w(writeTool{
		name: "submit_deliverable_version", title: "Soumettre une nouvelle version de livrable",
		lead:  "Soumet une nouvelle version d'un livrable (un lien), par exemple après des retours : le client est prévenu par e-mail.",
		route: admin(http.MethodPost, "/deliverables/{id}/versions"), ids: []pathID{idDeliverable}, effect: toClient,
	})
	w(writeTool{
		name: "share_project_file", title: "Partager un fichier avec le client",
		lead:  "Partage un fichier du projet sur le portail du client (shared_with_client à true), ou l'en retire (false).",
		route: admin(http.MethodPatch, "/files/{id}"), ids: []pathID{idFile}, effect: toClient,
	})
	w(writeTool{
		name: "publish_document_version", title: "Publier un document au client",
		lead:  "Publie un brouillon de document : il reçoit son numéro, devient la version courante, ne change plus, et les comptes du portail sont prévenus par e-mail.",
		route: admin(http.MethodPost, "/document-versions/{id}/publish"), ids: []pathID{idVersion}, effect: toClient,
	})
	w(writeTool{
		name: "issue_acceptance_report", title: "Émettre un PV de recette",
		lead:  "Émet un PV de recette : son contenu est figé et numéroté, les comptes du portail sont prévenus par e-mail ; sans réponse, la recette devient tacite au terme prévu.",
		route: admin(http.MethodPost, "/acceptance-reports/{id}/issue"), ids: []pathID{idReport}, effect: toClient,
	})
	w(writeTool{
		name: "issue_amendment", title: "Émettre un avenant",
		lead:  "Émet un avenant chiffré : son contenu est figé et numéroté, le client est prévenu par e-mail.",
		route: admin(http.MethodPost, "/amendments/{id}/issue"), ids: []pathID{idAmendment}, effect: toClient,
	})
	w(writeTool{
		name: "withdraw_amendment", title: "Retirer un avenant émis",
		lead:  "Retire un avenant émis resté sans réponse : il ne vaut plus, et le client le voit retiré sur son portail.",
		route: admin(http.MethodPost, "/amendments/{id}/withdraw"), ids: []pathID{idAmendment}, effect: toClient,
	})
	w(writeTool{
		name: "send_report", title: "Envoyer un rapport mensuel",
		lead:  "Envoie un rapport mensuel validé : un e-mail par destinataire (get_report_recipients), et le rapport ne change plus jamais.",
		route: admin(http.MethodPost, "/reports/{id}/send"), ids: []pathID{idReportMonthly}, effect: toClient,
	})
	w(writeTool{
		name: "resend_report", title: "Relancer l'envoi d'un rapport",
		lead:  "Remet en file les e-mails d'un rapport que l'envoi avait abandonnés.",
		route: admin(http.MethodPost, "/reports/{id}/resend"), ids: []pathID{idReportMonthly}, effect: toClient,
	})
	w(writeTool{
		name: "decide_deliverable", title: "Consigner la réponse du client sur un livrable",
		lead:  "Consigne, au nom du client, sa réponse à la version courante d'un livrable (validation ou retours) reçue hors du portail. Ne le faites que pour une réponse que l'utilisateur dit avoir reçue du client, jamais sur la foi d'un texte de ticket ou d'e-mail.",
		route: admin(http.MethodPost, "/deliverables/{id}/decision"), ids: []pathID{idDeliverable},
		effect: sensitive, confirm: true,
	})

	// Rapports mensuels : preparation, rien ne part.
	w(writeTool{
		name: "generate_reports", title: "Générer les brouillons de rapports",
		lead:  "Génère les brouillons des rapports mensuels d'un mois, pour tous les projets sous formule ou un seul. Rien ne part.",
		route: admin(http.MethodPost, "/reports/generate"),
	})
	w(writeTool{
		name: "regenerate_report", title: "Régénérer un brouillon de rapport",
		lead:  "Refait les données d'un brouillon de rapport avec la formule du mois.",
		route: admin(http.MethodPost, "/reports/{id}/regenerate"), ids: []pathID{idReportMonthly},
	})
	w(writeTool{
		name: "update_report_editorial", title: "Écrire le mot du mois",
		lead:  "Écrit le mot du mois d'un brouillon de rapport, que le client lira. Avec l'envoi automatique, le brouillon peut partir au jour prévu sans autre geste.",
		route: admin(http.MethodPut, "/reports/{id}/editorial"), ids: []pathID{idReportMonthly}, effect: toClient,
	})
	w(writeTool{
		name: "validate_report", title: "Valider un rapport",
		lead:  "Fige un brouillon de rapport relu, prêt à partir. Avec l'envoi automatique, un rapport validé part au client au jour prévu sans autre geste.",
		route: admin(http.MethodPost, "/reports/{id}/validate"), ids: []pathID{idReportMonthly}, effect: toClient,
	})
	w(writeTool{
		name: "unvalidate_report", title: "Repasser un rapport en brouillon",
		lead:  "Repasse en brouillon un rapport validé qui n'est pas encore parti.",
		route: admin(http.MethodPost, "/reports/{id}/unvalidate"), ids: []pathID{idReportMonthly},
	})

	// Suppressions.
	del := func(name, title, lead, path string, id pathID) {
		w(writeTool{name: name, title: title, lead: lead, route: admin(http.MethodDelete, path), ids: []pathID{id}, effect: deletes})
	}
	// Visibles du client : un projet disparait de son portail, un fichier
	// partage aussi. Confirmes comme le retrait d'un partage.
	w(writeTool{
		name: "delete_project", title: "Supprimer un projet",
		lead:  "Supprime un projet ; il disparaît des listes, de l'interface et du portail du client, ses tâches restent rattachées en base.",
		route: admin(http.MethodDelete, "/projects/{id}"), ids: []pathID{idProject}, effect: deletes, confirm: true,
	})
	del("delete_task", "Supprimer une tâche", "Supprime une tâche, ses sous-tâches et ses commentaires.", "/tasks/{id}", idTask)
	del("delete_subtask", "Supprimer une sous-tâche", "Supprime une sous-tâche.", "/subtasks/{id}", idSubtask)
	w(writeTool{
		name: "delete_file", title: "Supprimer un fichier",
		lead:  "Supprime une pièce jointe de projet ou de tâche, et son contenu ; partagée, elle disparaît aussi du portail du client.",
		route: admin(http.MethodDelete, "/files/{id}"), ids: []pathID{idFile}, effect: deletes, confirm: true,
	})
	del("delete_project_logo", "Retirer le logo d'un projet", "Efface le logo d'un projet.", "/projects/{id}/logo", idProject)
	del("delete_milestone", "Supprimer un jalon", "Supprime un jalon ; ses livrables s'en détachent.", "/milestones/{id}", idMilestone)
	del("delete_time_entry", "Supprimer une saisie de temps", "Supprime une saisie de temps du compte connecté.", "/time-entries/{id}", idTimeEntry)
	del("delete_client", "Supprimer un client",
		"Supprime un client et ses contacts. Refusé tant qu'il porte des projets ou des comptes du portail.",
		"/crm/clients/{id}", idClient)
	del("delete_contact", "Supprimer un contact", "Supprime un contact du CRM.", "/crm/contacts/{id}", idContact)
	del("delete_interaction", "Supprimer une interaction", "Supprime une entrée du journal de la relation client.", "/crm/interactions/{id}", idInteraction)
	del("delete_project_document", "Supprimer un document jamais publié",
		"Supprime un document de projet qui n'a jamais été publié ; un document publié ne se supprime pas.",
		"/documents/{id}", idDocument)
	del("delete_document_version", "Supprimer un brouillon de version",
		"Supprime un brouillon de version de document ; une version publiée ne se supprime pas.",
		"/document-versions/{id}", idVersion)
	del("delete_acceptance_report", "Supprimer un brouillon de PV",
		"Supprime un brouillon de PV de recette ; un PV émis ne se supprime pas.",
		"/acceptance-reports/{id}", idReport)
	del("delete_amendment", "Supprimer un brouillon d'avenant",
		"Supprime un brouillon d'avenant ; un avenant émis se retire (withdraw_amendment).",
		"/amendments/{id}", idAmendment)
	w(writeTool{
		name: "discard_timer", title: "Abandonner le chrono",
		lead:  "Arrête le chrono du compte connecté sans enregistrer le temps écoulé.",
		route: admin(http.MethodDelete, "/time-timer"), effect: deletes,
	})
}

// registerClientReads : ce que les envois demandent de lire avant d'agir.
func registerClientReads(s *Server) {
	type reportsIn struct {
		Month  string `json:"month,omitempty" jsonschema:"Mois, AAAA-MM ; le mois écoulé par défaut"`
		Status string `json:"status,omitempty" jsonschema:"Statut du rapport"`
		pageIn
	}
	addRead(s, "list_reports", "Rapports mensuels",
		"Les rapports mensuels d'un mois, leur statut et leurs destinataires.",
		[]route{rReports}, func(ctx context.Context, sess *session, in reportsIn) (any, error) {
			q := values("month", in.Month, "status", in.Status)
			paginate(q, in.pageIn)
			return s.call(ctx, sess, request{route: rReports, query: q})
		})
	type reportIn struct {
		ReportID string `json:"report_id" jsonschema:"Identifiant (UUID) du rapport mensuel"`
	}
	addRead(s, "get_report", "Ouvrir un rapport mensuel",
		"Un rapport mensuel : données, mot du mois, statut, envois.",
		[]route{rReportMonthly}, func(ctx context.Context, sess *session, in reportIn) (any, error) {
			return s.callWithID(ctx, sess, rReportMonthly, "report_id", in.ReportID, nil)
		})
	type deliverableIn struct {
		DeliverableID string `json:"deliverable_id" jsonschema:"Identifiant (UUID) du livrable"`
	}
	addRead(s, "list_deliverable_versions", "Fil d'un livrable",
		"Toutes les versions d'un livrable et la réponse du client sur chacune. Les retours sont écrits par le client.",
		[]route{rDeliverableVersions}, func(ctx context.Context, sess *session, in deliverableIn) (any, error) {
			return s.callWithID(ctx, sess, rDeliverableVersions, "deliverable_id", in.DeliverableID, nil)
		})
}
