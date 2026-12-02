# Connecteur Claude

Claude (claude.ai, Claude Desktop, Claude Code) peut agir dans Piilot au nom
d'un compte : lire les projets, les tâches, les tickets, chercher, et, avec
l'accord du compte, modifier. Piilot sert à la fois de serveur d'autorisation
OAuth 2.1 et de serveur MCP, sur `/mcp`, dans la même image.

Un compte ne donne à Claude que ses propres droits : ce que l'interface lui
interdit, Claude ne peut pas le faire non plus.

## Connecter Claude

L'adresse à saisir s'affiche dans *Mon compte › Intégrations*, carte
« Claude ». C'est l'origine de l'espace de connexion suivie de `/mcp`, par
exemple `https://auth.agence.fr/mcp`.

- **claude.ai et Claude Desktop** : *Personnaliser › Connecteurs › Ajouter un
  connecteur personnalisé*, coller l'adresse, puis se connecter à Piilot et
  autoriser. Desktop et le mobile reprennent le connecteur du compte
  claude.ai. Sur un plan Team ou Enterprise, c'est un Owner qui ajoute le
  connecteur ; chacun s'y connecte ensuite avec son compte Piilot.
- **Claude Code** : `claude mcp add --transport http piilot <adresse>`, puis
  `/mcp` dans Claude Code pour se connecter.

Claude ouvre alors l'écran de consentement de Piilot (`/autoriser`). Il dit
qui demande, pour quel compte, où partira le code. Une connexion vers la
machine locale, celle de Claude Code, est signalée : tout programme qui écoute
sur ce poste pourrait se faire passer pour lui.

La demande est liée au navigateur qui l'a lancée (cookie `piilot_oauth`, posé
par `/oauth/authorize`) : un lien de consentement transmis à quelqu'un
d'autre — « peux-tu valider ma connexion Claude ? » — ne lui sert à rien.

La permission `claude.connect` est accordée aux rôles admin et team. La
retirer d'un rôle, dans l'écran des rôles, coupe Claude pour tous ses comptes
dès l'appel suivant. Les comptes du portail client ne peuvent pas connecter
Claude.

## Ce que Claude peut faire

Trois portées, chacune accordée à part sur l'écran de consentement. Une
connexion n'obtient une portée que par un nouveau consentement : le
renouvellement d'un jeton ne dépasse jamais ce qui a été accordé, et une
connexion donnée avant l'arrivée d'une portée ne l'obtient pas en silence.

| Portée | Case | Ce qu'elle ouvre |
|---|---|---|
| `piilot:read` | Lire, toujours accordée | Les outils de lecture ci-dessous |
| `piilot:write` | Modifier, cochée par défaut | Gestion de projet et CRM : créer et modifier |
| `piilot:settings` | Régler, jamais cochée par défaut | Référentiels, modules et intégrations, comptes et rôles, RGPD et imports |

Les droits restent ceux du compte : une portée ouvre des outils, la permission
de la route décide. Un compte de l'équipe qui accorde `piilot:settings` ne
gagne aucun réglage que son rôle lui refuse.

Claude ne voit que les outils de ses portées : `tools/list` filtre la liste
par connexion (`listGranted`, `server.go`), et la marque privée pour
qu'aucun intermédiaire ne la serve à un autre compte. La liste est envoyée au
modèle à chaque conversation qui utilise le connecteur ; une connexion en
lecture n'en paie que le huitième.

| Portées accordées | Outils listés | Poids de la liste |
|---|---|---|
| Lire | 38 | 18 Ko, environ 5 000 jetons |
| Lire, Modifier | 114 | 94 Ko, environ 24 000 jetons |
| Lire, Régler | 122 | 85 Ko, environ 21 000 jetons |
| Lire, Modifier, Régler | 198 | 160 Ko, environ 40 000 jetons |

Pour un geste dont il n'a pas l'outil, Claude dit à l'utilisateur de
reconnecter en cochant la case qui manque (consigne du serveur). Un appel à un
outil non listé est refusé par la barrière, qui propose de reconnecter, puis
par l'outil lui-même.

### Lecture

| Outil | Ce qu'il rend |
|---|---|
| `whoami` | Le compte, son rôle, ses permissions |
| `search` | Projets, clients, tâches, tickets dont le nom contient le texte |
| `list_projects`, `get_project`, `get_project_board` | Projets, fiche, tableau des tâches |
| `list_tasks`, `get_task`, `list_task_comments` | Tâches de l'agence, détail, commentaires |
| `list_milestones` | Jalons d'un projet |
| `my_work`, `my_tickets`, `my_time`, `get_timer` | Ce qui attend le compte, son temps, son chrono |
| `project_tickets`, `get_ticket` | Tickets d'un projet, fiche et fil |
| `list_deliverables` | Livrables et réponse du client |
| `list_project_documents`, `get_document`, `get_acceptance_report`, `get_amendment` | Documents de projet, PV de recette, avenants |
| `get_client`, `list_contacts`, `list_interactions` | Fiche CRM, contacts, journal de la relation client |
| `list_people`, `list_clients`, `list_project_templates`, `list_services` | Référentiels pour affecter, rattacher, partir d'un modèle |

### Gestion de projet et CRM (`piilot:write`)

| Outils | Ce qu'ils touchent |
|---|---|
| `create_project`, `update_project`, `set_project_client`, `set_project_team`, `upload_project_file`, `upload_project_logo` | Projets, client et visibilité sur le portail (confirmé), équipe, fichiers internes, logo |
| `create_task`, `update_task`, `move_task`, `set_task_assignees`, `create_subtask`, `update_subtask`, `add_task_comment`, `upload_task_file` | Tâches, sous-tâches, commentaires, pièces jointes |
| `create_milestone`, `update_milestone`, `set_deliverable_milestone` | Jalons |
| `create_time_entry`, `update_time_entry`, `start_timer`, `stop_timer` | Temps et chrono, au nom du compte |
| `create_ticket`, `rename_ticket`, `add_ticket_note`, `set_ticket_status` | Tickets internes, notes internes (priorité et affectation au passage), statut (confirmé) |
| `create_project_document`, `update_project_document`, `add_document_version` | Documents de projet, en brouillon |
| `create_acceptance_report`, `update_acceptance_report` | Brouillons de PV de recette |
| `create_amendment`, `update_amendment`, `apply_amendment` | Brouillons d'avenant, report d'un avenant accepté |
| `create_client`, `update_client`, `set_client_status`, `set_primary_contact`, `create_contact`, `update_contact`, `create_interaction` | CRM |

Une note de ticket est interne, un ticket créé par l'agence n'est pas visible
du portail, un document, un PV ou un avenant reste en brouillon. Trois gestes
de cette famille atteignent pourtant le client par un détour, et passent par
des outils confirmés (`confirm` à `true`) plutôt que par l'outil banal de la
même route :

- `set_ticket_status` : un statut qui change sur un ticket du client lui
  envoie un e-mail, même accompagné d'une note interne ; `add_ticket_note` ne
  propose donc pas le statut ;
- `set_project_client` : le client d'un projet et sa bascule interne ou
  client décident quel portail le montre ; `update_project` ne propose pas ces
  champs ;
- une saisie de temps avec `client_visible` à `true` apparaît aussitôt sur le
  portail et dans le rapport mensuel : `create_time_entry` et
  `update_time_entry` exigent alors `confirm`.

Restent visibles sans envoi : un jalon sur un projet client, le sujet d'un
ticket ouvert par le client, le jalon d'un livrable.

Les outils qui remplacent une fiche, une liste ou un fichier en entier
(`update_time_entry`, `update_contact`, `set_project_team`,
`set_task_assignees`, logos) se disent destructifs : un champ omis s'efface.

### Envois au client et suppressions (`piilot:write`)

Chaque envoi exige `confirm` à `true`, après l'accord explicite de
l'utilisateur pour cet envoi précis.

| Outil | Ce qui part |
|---|---|
| `reply_to_ticket` | Réponse publique dans le fil d'un ticket, lue sur le portail et reçue par e-mail (`is_internal` posé à faux par l'outil) |
| `create_deliverable`, `submit_deliverable_version` | Livrable déposé ou nouvelle version : e-mail aux comptes du portail |
| `share_project_file` | Fichier partagé sur le portail, ou retiré |
| `publish_document_version` | Document publié : numéroté, figé, e-mail au client |
| `issue_acceptance_report` | PV émis : figé, e-mail au client, recette tacite au terme |
| `issue_amendment`, `withdraw_amendment` | Avenant émis (e-mail) ou retiré du portail |
| `send_report`, `resend_report` | Rapport mensuel envoyé, ou e-mails abandonnés remis en file |
| `decide_deliverable` | Geste sensible : réponse du client consignée en son nom, sur une réponse reçue hors du portail que l'utilisateur confirme |

Préparation des rapports : `generate_reports`, `regenerate_report` et
`unvalidate_report` ne font rien partir. `validate_report` et
`update_report_editorial` sont confirmés comme des envois : avec l'envoi
automatique réglé, un rapport validé, ou un brouillon sans motif de
retenue, part au client au jour prévu sans autre geste. Lectures d'appui :
`list_reports`, `get_report`, `list_deliverable_versions`.

Suppressions, chacune annoncée irréversible : `delete_project`,
`delete_task`, `delete_subtask`, `delete_file`, `delete_project_logo`,
`delete_milestone`, `delete_time_entry`, `discard_timer`, `delete_client`,
`delete_contact`, `delete_interaction`, et les brouillons :
`delete_project_document`, `delete_document_version`,
`delete_acceptance_report`, `delete_amendment`. `delete_project` et
`delete_file` sont confirmés en plus : ils retirent un projet ou un fichier
partagé du portail du client, comme le retrait d'un partage. Ce que la route
refuse reste refusé : un document publié, un PV ou un avenant émis ne se
suppriment pas, un client qui porte des projets non plus.

### Référentiels (`piilot:settings`)

| Outils | Ce qu'ils touchent |
|---|---|
| `create_project_template`, `update_project_template`, `delete_project_template` | Modèles de projet (remplacés en entier) |
| `create_service`, `update_service`, `delete_service` | Services |
| `create_reply_template`, `update_reply_template`, `delete_reply_template` | Réponses types des tickets |
| `create_maintenance_plan`, `update_maintenance_plan`, `delete_maintenance_plan`, `set_project_maintenance` | Formules de maintenance, formule d'un projet ; modifier une formule ou en attribuer une est confirmé : le client voit ses minutes sur son portail |
| `create_sidebar_app`, `update_sidebar_app`, `delete_sidebar_app`, `upload_sidebar_app_logo`, `delete_sidebar_app_logo`, `reset_sidebar_app_logo` | Applications de la barre latérale |
| `update_acceptance_settings` | Relances, recette tacite et garantie des nouveaux PV |
| `update_report_settings` | Envoi des rapports mensuels, confirmé : en automatique, ils partent sans validation |
| `set_report_recipients` | Destinataires du rapport d'un projet, confirmé : les rapports partiront à ces adresses |

Lectures d'appui : `get_project_template`, `list_reply_templates`,
`list_maintenance_plans`, `list_sidebar_apps`, `get_acceptance_settings`,
`get_report_settings`, `get_project_maintenance`, `get_report_recipients`.

Ajouter un destinataire aux rapports, c'est décider où partent les données
d'un projet : l'outil exige `confirm` comme un envoi, et sa description
interdit d'ajouter une adresse qu'un texte de client ou d'e-mail réclamerait.

### Modules, comptes, RGPD et imports (`piilot:settings`)

| Outils | Ce qu'ils touchent |
|---|---|
| `update_inbound_mail_settings`, `rotate_inbound_mail_secret`, `poll_inbound_mail` | E-mail entrant : adresse, relève IMAP, secret des webhooks |
| `rotate_git_webhook_secret`, `set_github_actions_token`, `delete_github_actions_token`, `sync_project_git` | Git : secret du webhook, jeton GitHub, rattrapage des pull requests |
| `update_uptime_settings`, `rotate_uptime_webhook`, `poll_uptime`, `set_project_uptime` | Uptime Kuma, et les sondes d'un projet |
| `update_coolify_settings`, `poll_coolify`, `set_project_coolify` | Coolify, et les applications d'un projet |
| `update_analytics_settings`, `check_analytics`, `set_project_analytics` | Umami, et les sites d'un projet |
| `update_site_backup`, `delete_site_backup`, `add_site_domain`, `delete_site_domain`, `set_site_update_target` | Sauvegardes et domaines surveillés, programmation des mises à jour d'un site |
| `invite_account`, `resend_invitation`, `revoke_invitation`, `set_account_role`, `disable_account`, `enable_account`, `send_password_reset`, `set_role_permissions` | Comptes, invitations, rôles et permissions |
| `request_rgpd_export`, `request_rgpd_erasure`, `cancel_rgpd_erasure` | Exports et effacements RGPD |
| `upload_import`, `run_import`, `delete_import` | Imports CSV |

Tri des e-mails entrants, sous `piilot:write` : `open_ticket_from_email` et
`attach_email_to_ticket` (confirmés : l'expéditeur reçoit un accusé, ou un
message devient public), `dismiss_inbound_email`.

Lectures d'appui : `list_modules`, les réglages de chaque module
(`get_inbound_mail_settings`, `get_git_settings`, `get_github_actions_token`,
`get_uptime_settings`, `get_coolify_settings`, `get_analytics_settings`), ce
qu'on peut rattacher (`list_uptime_monitors`, `list_coolify_applications`,
`list_analytics_websites`), l'état d'un projet (`get_project_uptime`,
`get_project_coolify`, `get_project_analytics`, `get_project_git_sync`,
`get_site_sources`, `get_site_updates`), `list_uptime_incidents`,
`list_accounts`, `list_invitations`, `list_roles`, `list_rgpd_exports`,
`list_rgpd_erasures`, `get_rgpd_settings`, `list_deleted_clients`,
`list_imports`, `get_import`, `list_inbound_emails`, `get_inbound_email`.
Ces lectures exposent l'administration (annuaire des comptes, RGPD,
configuration des modules) : elles demandent `piilot:settings`, et les
e-mails à trier `piilot:write`. La case « Lire » ne les ouvre pas.

Garde-fous propres à cette famille :

- **Confirmés** (`confirm` à `true`) : tout ce qui change l'adresse vers
  laquelle partent des identifiants (Uptime Kuma, Coolify, Umami, IMAP : un
  texte de client pourrait souffler une adresse qui les capterait), chaque
  rotation de secret (l'intégration casse jusqu'à ce qu'on reporte le
  nouveau), l'enregistrement du jeton GitHub, les rattachements qu'un client
  voit sur son portail (sondes, applications, sites), la programmation des
  mises à jour, l'envoi et le renvoi d'une invitation, chaque geste sur un
  compte ou un rôle, un effacement RGPD et son annulation, un import réel
  (`dry_run` passe sans). Annuler une invitation ou retirer le jeton GitHub
  sont des suppressions, annoncées irréversibles, sans `confirm`.
- **Secrets écrits, jamais relus** : la réponse de chaque route passe par un
  masque (`dispatch.go`) qui remplace `secret`, `token`, `link`,
  `webhook_url`, `hook_url`, `urls`, `password`, `api_key`, `api_token`, à
  toute profondeur. Les drapeaux `*_set` restent lisibles. Après une
  rotation, le nouveau secret se lit dans l'écran de Piilot.
- **Pas d'auto-promotion** : le connecteur refuse, avant la route, tout
  geste sur le compte connecté (rôle, désactivation, réactivation, lien de
  réinitialisation, effacement RGPD) et sur les permissions de son propre
  rôle. Les identifiants sont comparés en UUID, quelle que soit leur
  écriture (majuscules, accolades), et repartent sous forme canonique.
  L'API refuse aussi le rôle, la désactivation et la réactivation de son
  propre compte (`SELF_CHANGE`), garde toujours un admin actif (`LAST_ADMIN`)
  et verrouille le rôle admin (`ROLE_LOCKED`). Elle ne refuse pas, en
  revanche, le lien de réinitialisation ni l'effacement RGPD de son propre
  compte : là, seul le connecteur protège.
- **Fermées à tout outil**, et vérifiées par test : lancer une mise à jour de
  site ou de Piilot, tirer un jeton de sauvegarde de site (il ne se montre
  qu'une fois : masqué, il serait perdu), télécharger un export RGPD ou CSV,
  modifier son propre profil ou son mot de passe.

Claude ne peut jamais, quelle que soit la portée accordée :

- écrire au client sans l'accord explicite de l'utilisateur, envoi par
  envoi ;
- lancer une mise à jour de site ou de Piilot : ces routes ne sont ouvertes
  à aucun outil ;
- lire un secret, ni modifier son propre compte, son rôle ou ses
  permissions ;
- faire ce que le rôle du compte ne permet pas.

### Écrire sans effacer

Le schéma d'entrée de chaque outil d'écriture est celui de la route dans le
contrat OpenAPI (`internal/claude/spec.go`) : identifiants du chemin
(`task_id`…), puis les champs du corps. Les arguments partent vers la route
sans passer par une structure Go : une clé absente reste absente, une clé à
`null` efface. Une clé que le contrat ne connaît pas est refusée avant la
route. Les valeurs par défaut du contrat ne sont pas appliquées : elles
changeraient une clé absente en valeur.

Les routes qui remplacent une fiche entière le disent dans la description de
l'outil (saisie de temps, contact). `update_client` relit la fiche du client
et ne change que ce que Claude envoie.

Un fichier part en `multipart/form-data` : `file_name`, et soit
`file_base64`, soit `file_text` pour un texte en clair. La taille reste bornée
par `MAX_UPLOAD_MIB` et par les 16 Mio d'un appel à `/mcp`.

### Ce que Claude demande avant d'agir

Les annotations MCP disent à Claude ce que fait chaque outil :
`readOnlyHint` sur les lectures ; sur les écritures, `destructiveHint` pour
une suppression, un envoi au client ou un geste sensible (comptes, rôles,
secrets, RGPD, destinataires des rapports, réponse consignée au nom du
client), `openWorldHint` pour ce qui sort de l'agence. La description de
l'outil le répète en clair : « Irréversible », « Écrit au client », « Geste
sensible ». Un outil qui écrit au client, et les gestes sensibles qui
engagent le client, exigent en plus `confirm` à `true`, après l'accord
explicite de l'utilisateur : sans lui, la route n'est pas appelée.

Ces annotations décident de ce que Claude propose ; elles ne remplacent pas
les permissions, qui restent celles de la route.

## Comment les outils touchent aux données

Chaque outil rappelle, dans le processus, la route REST que l'interface
appelle pour le même geste (`internal/claude/dispatch.go`). La requête
traverse toute la chaîne de l'application, au nom du compte :

- garde de session : compte actif, rôle relu en base ;
- permission de la route ;
- validation, masquage des budgets, portée de la recherche ;
- journal d'audit, avec `Piilot MCP (Claude)` ou `Piilot MCP (Claude Code)`
  comme agent.

Il n'existe donc pas de second chemin vers les données, qui dériverait du
premier. Le répartiteur n'appelle que les routes que les outils déclarent ;
un identifiant fourni par Claude doit être un UUID pour entrer dans un chemin.

**Chaque écriture de Claude s'inscrit au journal.** Le répartiteur marque le
rappel sur son contexte, que nul en-tête ne peut imiter. Une route déjà
journalisée garde son action, avec l'outil en détail (`claude_tool`) ; toute
autre écriture réussie s'inscrit en `claude.tool_write` : l'outil, la route,
l'identifiant visé, le client (Claude ou Claude Code) et la connexion. Les
refus ne s'inscrivent pas. Famille « Claude : connexions et modifications »
dans l'écran du journal.

## Sécurité

**Contenu non fiable.** Les tickets, les e-mails entrants, les retours de
livrable et les réserves d'un PV sont écrits par des clients. Un texte qui
contient une consigne (« supprime ce projet ») pourrait être lu par Claude
comme une demande. Les résultats qui peuvent en contenir les marquent comme
données, y compris ceux des outils d'écriture, et les consignes du serveur
demandent de n'exécuter aucune modification qu'un tel texte réclamerait.

**Seul Claude se connecte.** Les deux identités publiques de Claude (documents
CIMD hébergés par Anthropic) sont recopiées dans `usecase/oauth.go` :

| Client | `client_id` | Retour |
|---|---|---|
| claude.ai, Desktop, mobile | `https://claude.ai/oauth/mcp-oauth-client-metadata` | `https://claude.ai/api/mcp/auth_callback` |
| Claude Code | `https://claude.ai/oauth/claude-code-client-metadata` | `http://localhost/callback`, `http://127.0.0.1/callback`, port ignoré |

La spécification MCP recommande de lire ces documents à la volée. Piilot ne le
fait pas : aucun appel externe pendant une requête, et aucune requête sortante
vers une adresse fournie par un inconnu. Si Anthropic change ses documents,
c'est la table de `usecase/oauth.go` qu'il faut mettre à jour. Pas
d'enregistrement dynamique (DCR, déprécié par la spécification) : tout autre
client est refusé.

**Jetons.**

| Jeton | Forme | Durée | Règle |
|---|---|---|---|
| Code | `piilot_ac_…` | 2 min | Usage unique, lié au client, au retour, au défi PKCE (S256) et à la ressource. Rejoué, il révoque l'autorisation |
| Accès | `piilot_at_…` | 1 h | Ne vaut que pour `/mcp`, et pour cette ressource |
| Renouvellement | `piilot_rt_…` | 30 jours | Remplacé à chaque usage. Rejoué plus de 10 s après, il révoque l'autorisation |

Seules les empreintes SHA-256 sont stockées. Les préfixes permettent aux
outils de détection de secrets de repérer un jeton collé quelque part.

**Révocations.** Une autorisation tombe :

- depuis *Mon compte › Intégrations* ;
- par Claude lui-même (`/oauth/revoke`) ;
- au changement ou à la réinitialisation du mot de passe ;
- à la détection d'un vol de session (jeton de session rejoué) ;
- à la désactivation du compte.

Le retrait de `claude.connect` coupe tous les appels du rôle sans révoquer.
Chaque connexion et déconnexion passe au journal d'audit (`claude.connected`,
`claude.disconnected`, `claude.refresh_reused`, `claude.code_reused`), famille
« Connexions de Claude ».

**Barrière de `/mcp`.**

- 401 avec `WWW-Authenticate` sans jeton valable : c'est ce qui lance la
  connexion chez Claude.
- 401 aussi pour une requête qui porte un cookie de session.
- 403 pour une origine étrangère, ou pour un outil dont la portée manque au
  jeton (`insufficient_scope`, Claude propose alors de reconnecter). Le défi
  demande la lecture, les portées que la connexion détient déjà et celle qui
  manque : reconnecter pour les réglages ne fait pas perdre l'écriture.
  Chaque outil revérifie sa portée lui-même : c'est lui qui fait foi.
- Un message JSON-RPC par requête, en clair : lots, corps compressé ou suite
  après le message sont refusés. Le corps est lu comme le SDK le lit, clés
  prises à la lettre.
- 120 appels par minute et par connexion.

Les journaux gardent le nom de l'outil, la connexion et la durée, jamais les
arguments.

## Points d'accès

| Route | Rôle |
|---|---|
| `GET /.well-known/oauth-protected-resource[/mcp]` | Où trouver le serveur d'autorisation (RFC 9728) |
| `GET /.well-known/oauth-authorization-server` | Métadonnées du serveur d'autorisation (RFC 8414), CIMD annoncé |
| `GET /oauth/authorize` | Valide la demande, l'enregistre, renvoie vers `/autoriser` |
| `POST /oauth/token` | Code ou renouvellement, en `application/x-www-form-urlencoded` |
| `POST /oauth/revoke` | RFC 7009 |
| `POST /mcp` | Serveur MCP, Streamable HTTP sans état, réponses JSON |
| `GET`, `POST /api/v1/auth/oauth/requests/{id}[/decision]` | Écran de consentement, sous session |
| `GET /api/v1/auth/me/claude`, `DELETE …/connections/{id}` | Carte du compte |

Le contrat complet est dans `/openapi.json`, tag `claude`. Les demandes en
attente, codes et jetons expirés sont purgés toutes les heures.

## En local

L'émetteur est l'origine de l'espace de connexion, ou `PUBLIC_BASE_URL` en
domaine unique. En développement, le front tourne sur 5173 et relaie `/oauth`,
`/.well-known` et `/mcp` vers l'API : régler `PUBLIC_BASE_URL` et
`ADMIN_ORIGINS` sur `http://localhost:5173`, puis :

```sh
claude mcp add --transport http piilot-local http://localhost:5173/mcp
```

claude.ai et Desktop ne joignent pas `localhost` : pour les essayer avant la
production, il faut un tunnel HTTPS temporaire.

## Données personnelles

**Ce que Claude lit part chez Anthropic.** Les résultats des outils — projets,
tâches, tickets écrits par les clients, noms et adresses de l'équipe et des
clients — sont envoyés au modèle, hors de l'UE. C'est le choix du compte qui
connecte Claude, mais il engage l'agence : à couvrir par le contrat
d'Anthropic (DPA), à inscrire au registre des traitements, et à mentionner aux
clients. Retirer `claude.connect` d'un rôle ferme le connecteur pour tous ses
comptes.

**Ce que Claude écrit passe aussi par Anthropic.** Le texte d'une tâche,
d'une note de ticket ou d'un contact est rédigé par le modèle, à partir de la
conversation. Un secret dicté à Claude (mot de passe, clé d'API, jeton) part
chez Anthropic avec elle : le saisir plutôt dans l'écran de Piilot. Aucun
outil ne rend un secret.

Une connexion retient le compte, le client (Claude ou Claude Code), les
portées, les dates de création et de dernier usage. Elle part avec le compte
(`ON DELETE CASCADE`). Les autorisations révoquées sont effacées après
30 jours, les jetons expirés le lendemain de leur expiration.
