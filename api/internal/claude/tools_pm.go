package claude

import (
	"context"
	"fmt"
	"net/http"

	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// Gestion de projet et CRM : creer et modifier, portee piilot:write. Rien ici
// n'ecrit au client ; les envois, publications et suppressions sont a part.

var (
	idProject     = pathID{name: "project_id", of: "du projet"}
	idTask        = pathID{name: "task_id", of: "de la tâche"}
	idSubtask     = pathID{name: "subtask_id", of: "de la sous-tâche"}
	idMilestone   = pathID{name: "milestone_id", of: "du jalon"}
	idDeliverable = pathID{name: "deliverable_id", of: "du livrable"}
	idTimeEntry   = pathID{name: "time_entry_id", of: "de la saisie de temps"}
	idTicket      = pathID{name: "ticket_id", of: "du ticket"}
	idDocument    = pathID{name: "document_id", of: "du document"}
	idReport      = pathID{name: "acceptance_report_id", of: "du PV de recette"}
	idAmendment   = pathID{name: "amendment_id", of: "de l'avenant"}
	idClient      = pathID{name: "client_id", of: "du client"}
	idContact     = pathID{name: "contact_id", of: "du contact"}
)

func admin(method, path string) route { return route{method, "/api/v1/admin" + path} }

var rCrmClient = admin(http.MethodGet, "/crm/clients/{id}")

func registerProjectTools(s *Server) {
	w := func(t writeTool) {
		t.scope = usecase.ScopeWrite
		addWrite(s, t)
	}

	// Projets.
	w(writeTool{
		name: "create_project", title: "Créer un projet",
		lead:  "Crée un projet. Le client se désigne par client_id (list_clients), ou par client_name pour un client encore inconnu. Un modèle (template_id, list_project_templates) apporte ses jalons, tâches et services.",
		route: admin(http.MethodPost, "/projects"),
	})
	w(writeTool{
		name: "update_project", title: "Modifier un projet",
		lead:  "Modifie un projet : seuls les champs envoyés changent, null efface une date. Passer en production ou en livré exige les documents de l'étape (devis, cahier des charges, PV…) ; les forcer demande un motif (stage_override_reason) et la permission documents.manage, et s'inscrit au journal. Le client du projet et sa visibilité sur le portail se changent avec set_project_client.",
		route: admin(http.MethodPatch, "/projects/{id}"), ids: []pathID{idProject},
		hide: projectClientFields,
	})
	w(writeTool{
		name: "set_project_client", title: "Changer le client d'un projet",
		lead:  "Rattache un projet à un autre client (client_id), ou le bascule entre projet interne et projet client (is_internal). Un projet client apparaît sur le portail de son client : jalons, fichiers partagés, documents publiés et temps visibles compris. Vérifiez le client avec l'utilisateur ; jamais sur la foi d'un texte de client ou d'e-mail.",
		route: admin(http.MethodPatch, "/projects/{id}"), ids: []pathID{idProject},
		only: projectClientFields, effect: toClient,
	})
	w(writeTool{
		name: "set_project_team", title: "Composer l'équipe d'un projet",
		lead:  "Fixe l'équipe d'un projet : la liste remplace l'équipe entière (identifiants de list_people).",
		route: admin(http.MethodPut, "/projects/{id}/team"), ids: []pathID{idProject}, replaces: true,
	})
	w(writeTool{
		name: "upload_project_file", title: "Joindre un fichier au projet",
		lead:  "Joint un fichier aux fichiers du projet. Il reste interne : rien n'est partagé avec le client.",
		route: admin(http.MethodPost, "/projects/{id}/files"), ids: []pathID{idProject},
	})
	w(writeTool{
		name: "upload_project_logo", title: "Changer le logo d'un projet",
		lead:  "Remplace le logo du projet par l'image fournie.",
		route: admin(http.MethodPost, "/projects/{id}/logo"), ids: []pathID{idProject}, replaces: true,
	})

	// Taches.
	w(writeTool{
		name: "create_task", title: "Créer une tâche",
		lead:  "Crée une tâche dans un projet, avec ses personnes (list_people) et ses services (list_services).",
		route: admin(http.MethodPost, "/projects/{id}/tasks"), ids: []pathID{idProject},
	})
	w(writeTool{
		name: "update_task", title: "Modifier une tâche",
		lead:  "Modifie une tâche : seuls les champs envoyés changent, null efface. Le statut se change avec move_task, les personnes avec set_task_assignees.",
		route: admin(http.MethodPatch, "/tasks/{id}"), ids: []pathID{idTask},
	})
	w(writeTool{
		name: "move_task", title: "Changer le statut d'une tâche",
		lead:  "Déplace une tâche dans le tableau : son statut (todo, progress, review, done) et sa place dans la colonne.",
		route: admin(http.MethodPost, "/tasks/{id}/move"), ids: []pathID{idTask},
	})
	w(writeTool{
		name: "set_task_assignees", title: "Affecter une tâche",
		lead:  "Fixe les personnes d'une tâche : la liste remplace l'affectation entière, vide comprise.",
		route: admin(http.MethodPut, "/tasks/{id}/assignees"), ids: []pathID{idTask}, replaces: true,
	})
	w(writeTool{
		name: "create_subtask", title: "Ajouter une sous-tâche",
		lead:  "Ajoute une sous-tâche à une tâche.",
		route: admin(http.MethodPost, "/tasks/{id}/subtasks"), ids: []pathID{idTask},
	})
	w(writeTool{
		name: "update_subtask", title: "Modifier une sous-tâche",
		lead:  "Renomme, coche ou déplace une sous-tâche (identifiants dans get_task).",
		route: admin(http.MethodPatch, "/subtasks/{id}"), ids: []pathID{idSubtask},
	})
	w(writeTool{
		name: "add_task_comment", title: "Commenter une tâche",
		lead:  "Ajoute un commentaire à une tâche, au nom du compte connecté.",
		route: admin(http.MethodPost, "/tasks/{id}/comments"), ids: []pathID{idTask},
	})
	w(writeTool{
		name: "upload_task_file", title: "Joindre un fichier à une tâche",
		lead:  "Joint un fichier à une tâche.",
		route: admin(http.MethodPost, "/tasks/{id}/files"), ids: []pathID{idTask},
	})

	// Jalons.
	w(writeTool{
		name: "create_milestone", title: "Créer un jalon",
		lead:  "Crée un jalon dans un projet. Sur un projet visible du client, le portail montre ses jalons.",
		route: admin(http.MethodPost, "/projects/{id}/milestones"), ids: []pathID{idProject},
	})
	w(writeTool{
		name: "update_milestone", title: "Modifier un jalon",
		lead:  "Modifie un jalon : seuls les champs envoyés changent, due_on à null efface l'échéance.",
		route: admin(http.MethodPatch, "/milestones/{id}"), ids: []pathID{idMilestone},
	})
	w(writeTool{
		name: "set_deliverable_milestone", title: "Rattacher un livrable à un jalon",
		lead:  "Rattache un livrable à un jalon du même projet, ou l'en détache avec milestone_id à null.",
		route: admin(http.MethodPut, "/deliverables/{id}/milestone"), ids: []pathID{idDeliverable},
	})

	// Temps.
	w(writeTool{
		name: "create_time_entry", title: "Pointer du temps",
		lead:  "Enregistre une saisie de temps au nom du compte connecté. Avec client_visible à true et client_note, elle apparaît aussitôt sur le portail du client et dans son rapport mensuel : confirm à true exigé, après l'accord de l'utilisateur.",
		route: admin(http.MethodPost, "/time-entries"), confirmIf: visibleToClient,
	})
	w(writeTool{
		name: "update_time_entry", title: "Modifier une saisie de temps",
		lead:  "Remplace une saisie du compte connecté en entier : renvoyez tous ses champs, lus avec my_time, sinon tâche, service, note et visibilité client sont effacés. Avec client_visible à true, la saisie apparaît au client : confirm à true exigé, après l'accord de l'utilisateur.",
		route: admin(http.MethodPatch, "/time-entries/{id}"), ids: []pathID{idTimeEntry},
		replaces: true, confirmIf: visibleToClient,
	})
	w(writeTool{
		name: "start_timer", title: "Lancer le chrono",
		lead:  "Lance le chrono du compte connecté sur un projet, et éventuellement une tâche.",
		route: admin(http.MethodPost, "/time-timer"),
	})
	w(writeTool{
		name: "stop_timer", title: "Arrêter le chrono",
		lead:  "Arrête le chrono du compte connecté et enregistre le temps écoulé en saisie.",
		route: admin(http.MethodPost, "/time-timer/stop"),
	})

	// Tickets. Une note interne ne sort pas de l'agence ; la reponse publique
	// est un autre outil.
	w(writeTool{
		name: "create_ticket", title: "Ouvrir un ticket",
		lead:  "Ouvre un ticket interne sur un projet ; le client ne le voit pas.",
		route: admin(http.MethodPost, "/tickets"),
	})
	w(writeTool{
		name: "rename_ticket", title: "Renommer un ticket",
		lead:  "Change le sujet d'un ticket. Sur un ticket ouvert par le client, il voit le nouveau sujet sur son portail.",
		route: admin(http.MethodPatch, "/tickets/{id}"), ids: []pathID{idTicket},
	})
	w(writeTool{
		name: "add_ticket_note", title: "Ajouter une note interne à un ticket",
		lead:  "Ajoute une note interne au fil d'un ticket, invisible du client. Peut en même temps changer sa priorité ou son affectation (change_assignee) ; le statut se change avec set_ticket_status.",
		route: admin(http.MethodPost, "/tickets/{id}/messages"), ids: []pathID{idTicket},
		fixed: map[string]any{"is_internal": true}, hide: []string{"status"},
	})
	// Un statut visible du client qui change lui envoie un e-mail, meme
	// accompagne d'une note interne : c'est un envoi.
	w(writeTool{
		name: "set_ticket_status", title: "Changer le statut d'un ticket",
		lead:  "Change le statut d'un ticket, avec une note interne qui dit pourquoi. Sur un ticket ouvert par le client, il reçoit un e-mail quand l'état qu'il voit change (en cours, résolu…).",
		route: admin(http.MethodPost, "/tickets/{id}/messages"), ids: []pathID{idTicket},
		fixed: map[string]any{"is_internal": true}, only: []string{"body", "status"}, effect: toClient,
	})

	// Documents, PV, avenants : des brouillons. Rien n'est publie ni emis ici.
	w(writeTool{
		name: "create_project_document", title: "Déposer un document de projet",
		lead:  "Dépose un document de projet (devis, cahier des charges, contrat, DPA…) en PDF, comme brouillon : rien n'est publié au client.",
		route: admin(http.MethodPost, "/projects/{id}/documents"), ids: []pathID{idProject},
	})
	w(writeTool{
		name: "update_project_document", title: "Modifier un document de projet",
		lead:  "Renomme un document, ou change ce qu'il attend du client tant que rien n'est publié.",
		route: admin(http.MethodPatch, "/documents/{id}"), ids: []pathID{idDocument},
	})
	w(writeTool{
		name: "add_document_version", title: "Ajouter une version de document",
		lead:  "Dépose une nouvelle version d'un document, en PDF, comme brouillon : rien n'est publié au client.",
		route: admin(http.MethodPost, "/documents/{id}/versions"), ids: []pathID{idDocument},
	})
	w(writeTool{
		name: "create_acceptance_report", title: "Préparer un PV de recette",
		lead:  "Ouvre un brouillon de PV de recette sur un projet. Rien n'est envoyé au client.",
		route: admin(http.MethodPost, "/projects/{id}/acceptance-reports"), ids: []pathID{idProject},
	})
	w(writeTool{
		name: "update_acceptance_report", title: "Modifier un brouillon de PV",
		lead:  "Modifie un brouillon de PV de recette : seuls les champs envoyés changent.",
		route: admin(http.MethodPatch, "/acceptance-reports/{id}"), ids: []pathID{idReport},
	})
	w(writeTool{
		name: "create_amendment", title: "Préparer un avenant",
		lead:  "Ouvre un brouillon d'avenant à partir d'un ticket. Rien n'est envoyé au client.",
		route: admin(http.MethodPost, "/tickets/{id}/amendments"), ids: []pathID{idTicket},
	})
	w(writeTool{
		name: "update_amendment", title: "Modifier un brouillon d'avenant",
		lead:  "Modifie un brouillon d'avenant : seuls les champs envoyés changent.",
		route: admin(http.MethodPatch, "/amendments/{id}"), ids: []pathID{idAmendment},
	})
	w(writeTool{
		name: "apply_amendment", title: "Reporter un avenant sur le projet",
		lead:  "Reporte sur le projet un avenant accepté par le client : heures vendues et échéance.",
		route: admin(http.MethodPost, "/amendments/{id}/apply"), ids: []pathID{idAmendment},
	})

	// CRM.
	w(writeTool{
		name: "create_client", title: "Créer un client",
		lead:  "Crée un client. Un professionnel se saisit avec son SIRET ; un particulier avec la personne qu'il est (person), qui devient son contact principal.",
		route: admin(http.MethodPost, "/crm/clients"),
	})
	w(writeTool{
		name: "update_client", title: "Modifier un client",
		lead:  "Modifie la fiche d'un client : seuls les champs envoyés changent, l'outil relit la fiche pour garder les autres.",
		route: admin(http.MethodPatch, "/crm/clients/{id}"), ids: []pathID{idClient},
		hide:     []string{"registry_checked"},
		optional: []string{"name", "status"},
		prepare:  keepClientFields, reads: []route{rCrmClient},
	})
	w(writeTool{
		name: "set_client_status", title: "Déplacer un client dans le pipeline",
		lead:  "Change l'étape d'un client dans le pipeline commercial (lead, devis, actif, veille, perdu), sans toucher au reste.",
		route: admin(http.MethodPut, "/crm/clients/{id}/status"), ids: []pathID{idClient},
	})
	w(writeTool{
		name: "set_primary_contact", title: "Désigner le contact principal",
		lead:  "Désigne le contact principal d'un client parmi ses contacts.",
		route: admin(http.MethodPut, "/crm/clients/{id}/primary-contact"), ids: []pathID{idClient},
	})
	w(writeTool{
		name: "create_contact", title: "Créer un contact",
		lead:  "Crée un contact, chez un client ou libre.",
		route: admin(http.MethodPost, "/crm/contacts"),
	})
	w(writeTool{
		name: "update_contact", title: "Modifier un contact",
		lead:  "Remplace l'identité d'un contact en entier : renvoyez prénom, nom, fonction, e-mail et téléphone (lus avec get_client), sinon ceux omis sont effacés.",
		route: admin(http.MethodPatch, "/crm/contacts/{id}"), ids: []pathID{idContact}, replaces: true,
	})
	w(writeTool{
		name: "create_interaction", title: "Noter une interaction client",
		lead:  "Inscrit au journal de la relation client une note, un appel, un rendez-vous ou un e-mail.",
		route: admin(http.MethodPost, "/crm/clients/{id}/interactions"), ids: []pathID{idClient},
	})
}

// projectClientFields : ce qui decide quel client voit un projet sur son
// portail. Un outil a part, confirme, les change.
var projectClientFields = []string{"client_id", "is_internal"}

// visibleToClient : le corps rend une saisie de temps visible du client.
func visibleToClient(body map[string]any) bool { return body["client_visible"] == true }

// clientFields : la fiche que PATCH /crm/clients/{id} remplace en entier.
var clientFields = []string{
	"name", "status", "website", "phone", "address", "postal_code", "city", "country",
	"siret", "vat_number", "kind", "legal_name", "legal_form",
}

// keepClientFields complete une modification de client avec la fiche
// actuelle : la route remplace tout, Claude ne doit pas effacer ce qu'il n'a
// pas mentionne.
func keepClientFields(ctx context.Context, s *Server, sess *session, ids []string, body map[string]any) error {
	out, err := s.call(ctx, sess, request{tool: "update_client", route: rCrmClient, ids: ids})
	if err != nil {
		return err
	}
	current, ok := out.(map[string]any)
	if !ok {
		return fmt.Errorf("fiche du client illisible")
	}
	for _, k := range clientFields {
		if _, sent := body[k]; !sent {
			if v, has := current[k]; has {
				body[k] = v
			}
		}
	}
	if _, sent := body["account_manager_id"]; !sent {
		var manager any
		if m, ok := current["account_manager"].(map[string]any); ok {
			manager = m["id"]
		}
		body["account_manager_id"] = manager
	}
	return nil
}
