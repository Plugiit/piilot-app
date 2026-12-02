# Roadmap

Piilot est l'outil de gestion de projet de l'agence. Il a **trois espaces**,
un par population :

| Espace | Rôle | Ce qu'on y fait |
|---|---|---|
| **Admin** | `admin` | Piloter l'agence : clients et pipeline, budgets et rentabilité, rapports de temps, comptes et droits, paramètres |
| **Team** | `team` | Produire : ses tâches, ses tickets, ses livrables, son temps, les projets sur lesquels on intervient |
| **Client** | `client` | Suivre ses projets, valider les livrables, déposer et suivre ses tickets |

La V1 est publiée, et Piilot est un projet **open source**. La qualité passe
d'abord, avec le cadre écrit des projets clients — devis, cahier des charges,
PV de recette — et la santé du site sur le portail (voir D15 et D16).
Viennent ensuite l'interface en anglais, les rapports internes, l'historique
des mises en ligne et la connexion SSO, puis la fin de l'ancienne plateforme.
Le tout par petites versions, publiées au fil de l'eau.

## État actuel

**Version : 1.6.0.**

Les trois espaces couvrent leur usage quotidien. Depuis la 1.0, le portail
client s'est enrichi (livrables, e-mail ↔ tickets, modules de disponibilité
et de statistiques, rapport mensuel), et la production est plus sûre :
sauvegardes testées, journal d'audit, import CSV, export et suppression RGPD.
Restent ouverts, parmi les critères de sortie de la V1 : les tests de bout en
bout (1.7) et la recette avec des clients pilotes (1.12).

---

## Roadmap

Chaque version apporte des fonctionnalités visibles, ou prépare l'adoption du
projet en open source. Les versions sont un ordre, pas des dates : une
version sort quand ce qu'elle contient est prêt.

<!-- roadmap:table -->
| Statut | Version | Nom | Espace | Objectif |
|---|---|---|---|---|
| ✅ Livrée | 0.1.0 | Socle | Tous | Connexion, sessions, rôles et permissions |
| ✅ Livrée | 0.2.0 | Gestion de projet | Admin | Projets, tâches, notifications, compte |
| ✅ Livrée | 0.3.0 | Back-office PM et CRM | Admin | Tickets, livrables, temps, CRM, image unique |
| ✅ Livrée | 0.4.0 | Temps et budgets | Admin | Rapports, budgets consommés, tableau de bord réel |
| ✅ Livrée | 0.5.0 | Gestion des comptes | Admin | Création, invitations, rôles, mot de passe oublié |
| ✅ Livrée | 0.6.0 | Espace team | Team | « Mon travail », navigation par droits, notifications |
| ✅ Livrée | 0.7.0 | Projets et CRM avancés | Admin | Jalons, planning, modèles de projet, interactions |
| ✅ Livrée | 0.8.0 | Portail : suivi | Client | Projets, jalons, validation des livrables |
| ✅ Livrée | 0.9.0 | Portail : tickets | Client | Dépôt et suivi des tickets |
| ✅ Livrée | 1.0.0 | V1 | Tous | Le temps de l'équipe : palette, chrono, Git, SIRET, adresse |
| ✅ Livrée | 1.1.0 | Portail : livrables et prochaine étape | Client | Livrables sur la fiche projet, validation depuis l'e-mail, prochaine étape, interlocuteurs ; sauvegardes |
| ✅ Livrée | 1.2.0 | E-mail ↔ tickets | Client | Répondre et créer un ticket par e-mail (IMAP et webhook) ; journal d'audit |
| ✅ Livrée | 1.3.0 | Modules : disponibilité et statistiques | Tous | Modules Uptime Kuma et Umami liés aux projets ; page « Statistiques » du portail ; tableau de bord du portail repensé |
| ✅ Livrée | 1.4.0 | Maintenance et rapport mensuel | Tous | Journal des interventions, formules de maintenance, rapport mensuel par projet (disponibilité, audience, interventions, mises en ligne) relu puis envoyé |
| ✅ Livrée | 1.5.0 | Import et RGPD | Admin | Import CSV clients, contacts, projets, temps ; export et suppression RGPD |
| ✅ Livrée | 1.6.0 | Sources du rapport | Admin | Un module à la fois : déploiements Coolify, mises à jour de dépendances (Git), sauvegardes, expiration du domaine |
| 📍 Actuelle (`1.7.2`) | **1.7.0** | Qualité, documents et santé du site | Tous | Tests de bout en bout en CI sur les parcours clés ; documents de projet exigés (devis, cahier des charges, PV de recette, avenant) avec accusé horodaté ; santé du site sur le portail |
| ⏳ À venir | 1.8.0 | Interface en anglais | Tous | Traduction du front et des e-mails (français et anglais), langue par compte et par défaut d'instance, textes de l'API traduisibles |
| ⏳ À venir | 1.9.0 | Rapports internes | Admin | Temps par client et projet en CSV, activité de l'équipe |
| ⏳ À venir | 1.10.0 | Portail : historique des mises en ligne | Client | Les mises en ligne reçues par Git, avec ce qui a changé (tickets clos, pull requests fusionnées) |
| ⏳ À venir | 1.11.0 | Connexion SSO | Tous | Connexion OIDC facultative (Keycloak, Authentik, Google Workspace…), rattachement des comptes par e-mail, rôle par défaut |
| ⏳ À venir | 1.12.0 | Fin de l'ancienne plateforme | Tous | Actions en masse, recette, guide utilisateur, installation en une commande, critères de sortie de la V1 |
<!-- /roadmap:table -->

---

## Détail des versions

### 0.1.0 — Socle ✅

> Se connecter, avec le bon rôle et les bons droits.

- **Connexion** : connexion, déconnexion, session prolongée automatiquement.
  Jetons en cookie httpOnly, rotation avec détection de rejeu.
- **Rôles et permissions en base** : `admin`, `team`, `client`,
  17 permissions relues à chaque requête. Un droit retiré s'applique tout de
  suite.
- **Protection** : limitation des tentatives de connexion (30 par IP, 5 par
  compte sur 15 minutes), mots de passe en bcrypt.
- **Deux espaces** : back-office et portail client, chacun avec sa garde de
  rôle et sa navigation.
- **Contrat d'API** OpenAPI, sondes de santé, migrations appliquées au
  démarrage.

### 0.2.0 — Gestion de projet ✅

> Suivre les projets et les tâches de l'agence.

- **Projets** : liste avec filtres, tri et favoris ; fiche projet (vue
  d'ensemble, équipe, pièces jointes, liens Figma, production et
  préproduction) ; écrans de paramètres.
- **Tâches** : kanban avec glisser-déposer, vue en liste, écran de toutes les
  tâches ; panneau de détail avec sous-tâches, commentaires, pièces jointes
  et affectations.
- **Tableau de bord** : nombre de projets et de clients, heures vendues,
  avancement des tâches par service.
- **Notifications en temps réel** sur les tâches et les projets.
- **Compte** : profil, photo, mot de passe.

### 0.3.0 — Back-office PM et CRM ✅

> Tout le travail de production et le suivi commercial dans le même outil.

**Tickets**

- Anomalies, évolutions et demandes d'assistance rattachées à un projet,
  avec un numéro unique.
- Cycle de vie du backlog au déploiement, priorité, affectation.
- Fil de discussion avec notes internes, journal daté de chaque changement.
- Vues : mes tickets en liste et en tableau, par projet, par statut.

**Livrables**

- Suivi par projet, versions successives sous forme de fichier ou de lien.
- Décision par version (validé ou à reprendre) avec son commentaire. La
  validation par le client lui-même arrive avec le portail (0.8).

**Temps**

- Saisie à la journée par projet, avec tâche, service et note facultatifs.
- Heures consommées du projet mises à jour à chaque saisie.

**CRM**

- Clients : liste et fiche (coordonnées, SIRET, TVA, chargé de compte,
  projets actifs, comptes du portail).
- Pipeline commercial en kanban : lead, devis, actif, veille, perdu, avec
  l'ancienneté dans chaque étape.
- Contacts, rattachés ou non à un client, avec un contact principal par
  client.

**Paramètres**

- Services : référentiel des prestations, rattachées aux projets et aux
  tâches.
- Applications de la barre latérale, avec récupération automatique des
  logos.

**Image unique**

- Un seul conteneur sert l'API et l'interface, sur la même origine.
- Déploiement Coolify (app, Postgres, Redis) configurable depuis
  l'interface ; installation hors Coolify documentée.
- Commande `create-admin` pour créer le premier compte.
- Publication des versions avec changelog rédigé en français.

**Reste incomplet dans cette version**, à solder dans les versions
suivantes :

- Tableau de bord : carte d'activité, charge de travail, activité de
  l'équipe et agenda encore factices → 0.4. Le temps facturable est réel
  (projets internes non facturables).
- Écrans réservés : comptes (0.5), modèles de projet et interactions CRM
  (0.7). Les rapports de temps sont livrés.
- Le rôle `team` voit le même back-office qu'`admin` → 0.6.
- Le portail client n'a aucun écran fonctionnel → 0.8 et 0.9.

### 0.4.0 — Temps et budgets

> Piloter l'agence depuis Piilot. Remplace les calculs manuels et les
> feuilles de calcul par des données toujours à jour.

**Nouveautés**

- **Rapports de temps** ✅ : par projet, personne, service, client et période ;
  facturable et non facturable ; export CSV.
- **Budgets réels** ✅ : heures vendues, consommées (depuis la saisie du temps),
  restantes. Alerte « à surveiller » à 80 % du budget, « hors budget » au-delà.
  Filtre et tri par budget dans la liste des projets.
- **Tableau de bord** ✅ : compteurs réels (projets, clients, heures, services),
  à la place des widgets factices. Activité de l'année, charge par projet,
  temps de chaque personne aujourd'hui et sur la semaine. L'agenda factice est
  retiré, il revient avec le planning en 0.7.

**Technique**

- Les cumuls de temps et budgets sont **précalculés** à chaque saisie, jamais
  recalculés à l'affichage.

**Terminé quand** : un mois se clôture (temps, budgets) sans ouvrir une
feuille de calcul.

### 0.5.0 — Gestion des comptes

> Plus aucun compte ne se crée en shell. L'admin gère les comptes et les
> rôles depuis Piilot.

**Nouveautés**

- **Écran Comptes** ✅ : liste, création, changement de rôle, désactivation,
  réactivation. Désactiver révoque les sessions.
- **Invitations par e-mail** ✅ : lien à usage unique, qui expire. La personne
  invitée choisit son mot de passe.
- **Mot de passe oublié** ✅ : jeton à usage unique, courte durée, limitation de
  débit. Réponse identique que l'adresse existe ou non.
- **Écran Rôles** ✅ : consulter et modifier les permissions de chaque rôle.

**Technique**

- E-mails transactionnels : file d'attente en base, tâche de fond, nouvel
  essai en cas d'échec.
- Modèles en français, texte brut et HTML.

**Terminé quand** : un nouveau membre rejoint Piilot par une invitation,
sans aucune commande shell.

### 0.6.0 — Espace team

> Un chef de projet fait sa journée dans Piilot sans voir ce qui ne le
> concerne pas.

**Nouveautés**

- **Page « Mon travail »** ✅ : tâches en retard, assignations, tickets,
  livrables à déposer. Lien vers chaque projet où on intervient.
- **Feuille de temps hebdomadaire** ✅ : pointage à la semaine, en plus de la
  saisie par jour.
- **Navigation selon les permissions** ✅ : le front lit les droits retournés
  par `/auth/me` et n'affiche que les entrées accessibles. Pas de tableau de
  bord d'agence, pas de pipeline commercial, pas de budgets, pas de rapports.
  L'équipe garde les fiches clients et les contacts, dont elle a besoin pour
  travailler.
- **Notifications** ✅ : étendues aux tickets (assignation, réponse, changement
  de statut) et aux livrables (validation, retours).

**Technique**

- Nouvelles permissions pour ce que `team` ne doit plus voir ✅ :
  `dashboard.read`, `budgets.read`, `pipeline.read`. `time.read` devient la
  lecture des rapports de toute l'équipe ; `time.write` protège enfin la
  saisie.

**Terminé quand** : un chef de projet passe une semaine complète dans son
espace sans onglet d'admin.

### 0.7.0 — Projets et CRM avancés

> Gérer les projets complets et le pipeline commercial sans passer par
> l'ancienne plateforme.

**Nouveautés**

- **Jalons** ✅ : étapes datées du projet, reliées aux livrables, avec le
  compte des livrables validés. Leur affichage dans le portail client vient
  avec la 0.8.0, qui ouvre l'API du portail.
- **Planning** ✅ : vue calendrier des jalons, des échéances de projets et des
  tâches de chacun, remplaçant le lien vers l'agenda partagé. En lecture
  seule, sans synchronisation avec un agenda extérieur.
- **Modèles de projet** ✅ : créer un projet avec ses tâches, jalons et
  services pré-remplis.
- **Interactions CRM** ✅ : journal des notes, appels, rendez-vous et e-mails
  saisis à la main, et des événements automatiques (projet créé, livrable
  validé, ticket ouvert).

**Terminé quand** : tous les projets en cours ont leurs jalons et livrables,
et le pipeline commercial se gère en kanban.

### 0.8.0 — Portail client : suivi

> Un client suit l'avancement de son projet et valide un livrable sans
> e-mail ni appel.

**Nouveautés**

- **Mes projets** ✅ : statut, avancement, prochains jalons, dernière activité.
- **Projet** ✅ : jalons, livrables et fichiers explicitement partagés. Un
  fichier est interne par défaut.
- **Validation des livrables** ✅ : consulter, approuver ou demander des
  retours. Notifications à l'équipe, e-mail au client à chaque version.

**Technique**

- API dédiée `/api/v1/client/*` ✅, isolée par le client de l'appelant, côté
  SQL. Tests d'isolation bloquants en CI : un compte client ne lit, ne
  modifie et ne devine jamais une donnée d'un autre client.

**Qualité** : utilisable sur mobile ✅.

**Terminé quand** : un client pilote a validé un livrable réel dans le
portail.

### 0.9.0 — Portail client : tickets

> Le support client passe par Piilot, pas par la boîte mail.

**Nouveautés**

- **Dépôt de ticket** ✅ : projet, type (anomalie, évolution, assistance),
  description, pièces jointes. Priorité restreinte (basse, normale, haute).
- **Suivi** ✅ : fil de discussion avec les réponses. Les messages internes de
  l'équipe ne sont jamais exposés.
- **E-mails bidirectionnels** ✅ : nouveau ticket, réponse, changement de statut.

**Technique**

- Isolation ✅ : les messages internes restent invisibles, test bloquant. Les
  tickets ouverts par l'agence pour elle-même restent internes.

**Terminé quand** : le support client passe entièrement par le portail pendant
deux semaines.

### 1.0.0 — V1 ✅

Publiée le 2026-10-07. Palette Cmd+K, tâches en une ligne, Mon travail qui
agit, chrono, filtres mémorisés, relance des livrables, invitation portail
depuis un contact, adresse autocomplétée, logo par projet, jalon atteint par
ses livrables, intégration GitHub/GitLab, session qui ne s'expire plus.

Critères de sortie encore ouverts, repris ci-dessous : sauvegardes (1.1),
journal d'audit (1.2), export et suppression RGPD (1.5), tests de bout en
bout (1.7) et recette (1.12).

---

### 1.1.0 — Portail : livrables et prochaine étape

Le client voit ce qui vient et répond sans se connecter.

**Agence**

- Onglet **Livrables** sur la fiche projet : la liste, le statut, « Nouveau
  livrable » avec le projet déjà choisi et le jalon proposé. Aujourd'hui il
  faut passer par l'écran global filtré.
- **Lien de rendez-vous** par membre de l'équipe (Cal.com, Calendly, Google),
  dans Mon compte. Pas de créneaux dans Piilot : rien à synchroniser.

**Portail**

- **Validation depuis l'e-mail** : « Valider » et « Faire un retour » dans
  l'e-mail de dépôt, par un lien signé à durée limitée. Un retour ouvre la
  page avec le champ prêt.
- **Prochaine étape** sur la fiche projet : le prochain jalon daté, ce qui
  attend le client (livrables à valider, questions ouvertes), ce que
  l'agence fait en ce moment.
- **Interlocuteurs** : le chargé de compte et l'équipe du projet, avec
  e-mail, téléphone et lien de rendez-vous.

**Fiabilisation : sauvegardes**

- Service `backup` dans le `docker-compose.yml` : dump quotidien de Postgres
  et des fichiers, rétention (7 jours, 4 semaines, 3 mois), destination
  locale ou S3 compatible (UE).
- Restauration documentée et **testée en CI** : un dump restauré, l'API
  démarre dessus.
- Date de la dernière sauvegarde réussie visible dans Paramètres, alerte
  aux admins quand elle manque.

---

### 1.2.0 — E-mail ↔ tickets

Le client écrit un e-mail, Piilot en fait un ticket ; il répond à l'e-mail,
sa réponse arrive sur le ticket.

- **Réponse par e-mail** : chaque notification de ticket part avec un
  identifiant de fil ; la réponse du client, reconnue par `In-Reply-To` et
  par l'adresse `support+<ticket>@`, s'inscrit comme message du ticket, avec
  ses pièces jointes.
- **Création par e-mail** : un e-mail d'un contact connu, hors fil, crée un
  ticket sur le projet déduit (un seul projet actif pour ce client, sinon
  « à classer »). Un expéditeur inconnu est mis en attente, jamais rejeté
  en silence.
- **Deux branchements**, au choix dans Paramètres : une boîte **IMAP**
  relevée par un job chaque minute (marche partout, rien à exposer), et un
  **webhook entrant** du fournisseur d'e-mail (Brevo, Mailgun, Postmark)
  pour l'instantané. Les deux écrivent en base ; les écrans lisent la base.
- Réponses types sur les tickets, pour les demandes qui reviennent.

**Fiabilisation : journal d'audit**

- Table d'audit en ajout seul : connexions et échecs, changements de rôle et
  de permission, invitations, suppressions, exports, accès au portail,
  changements de secret. Qui, quand, d'où.
- Écran *Paramètres > Audit*, filtrable, exportable en CSV. Rétention
  réglable.

---

### 1.3.0 — Modules : disponibilité et statistiques ✅

Ajoutée en cours de route pour un besoin de l'agence : savoir, depuis un
projet, si ses sites tiennent, sans ouvrir un autre outil.

- **Page *Paramètres > Modules*** : des fonctions qui s'appuient sur un
  service extérieur, activables une à une. Le premier module est la
  disponibilité des sites, branchée sur **Uptime Kuma** ; d'autres services
  pourront suivre derrière la même interface de fournisseur.
- **Relève** : un job lit `/metrics` de Kuma (clé d'API chiffrée en base, ou
  `KUMA_URL` / `KUMA_API_KEY` dans l'environnement) toutes les 1 à 5 minutes
  et tient un agrégat par site et par jour, gardé sans limite. Pas
  d'échantillon brut. Une relève ratée compte comme contrôle manquant, jamais
  comme une panne. « Tester la connexion » demande une relève au job ; aucun
  écran n'appelle Kuma.
- **Incidents** : le webhook de notification de Kuma, protégé par un secret,
  ouvre et ferme chaque panne avec son heure exacte et sa raison. Sans
  webhook, la relève les déduit de l'état des sites.
- **Projets** : un onglet *Disponibilité* dans les paramètres de chaque
  projet, pour lier un ou plusieurs sites (production, préproduction),
  facultatif. On y voit la disponibilité sur trente jours, une case par jour,
  le certificat et les derniers incidents.
- **Statistiques des sites** (module Umami, instance ou Umami Cloud) : un
  onglet *Statistiques* dans les paramètres du projet lie ses sites, dont un
  seul de production ; le client a une page *Statistiques* sur son projet —
  chiffres comparés à la période précédente, courbe, pages, sources, pays,
  appareils, navigateurs, visiteurs du moment, périodes prédéfinies ou
  personnalisées. Umami garde l'historique ; Piilot ne recopie que les vues
  affichées, dans un cache tenu par une tâche de fond, et fige les chiffres
  de chaque mois pour le compte rendu mensuel. Les versions 2.x et 3.x
  d'Umami sont lues toutes deux.
- **Fuseau de l'agence** (`APP_TIMEZONE`) : plus d'Europe/Paris en dur.
- **Portail client** : tableau de bord repensé — chiffres de tête, projet
  suivi raconté étape par étape, actions requises et historique.

Hors périmètre, et le restent : Search Console, PageSpeed, suivi de
l'indexation et tout ce qui relève du SEO, sur l'ancienne plateforme.

---

### 1.4.0 — Maintenance et rapport mensuel

Ce que l'agence fait chaque mois sur un site, dit au client sans qu'il le
demande.

- **Journal des interventions** : une intervention est une saisie de temps
  qualifiée — contenu, correctif, mise à jour, support, autre — avec une
  note pour le client et sa visibilité. Le temps n'est saisi qu'une fois.
  Liste admin par projet et par mois ; historique des interventions visibles
  dans l'espace client.
- **Formules de maintenance** : nom, temps inclus par mois (non cumulable),
  sections du rapport. Un projet change de formule sans réécrire ses mois
  passés. Le dépassement s'affiche (« +35 min »), sans montant : la
  facturation reste sur l'ancienne plateforme.
- **Rapport mensuel** : un brouillon par projet sous formule, le 1er du mois,
  après les photos du mois de Kuma et d'Umami. Disponibilité, audience,
  interventions, mises en ligne ; une section sans données n'apparaît pas.
  Mot du mois rédigé par l'agence, relecture, validation, envoi. Un rapport
  envoyé repose sur ses données figées et ne change plus jamais.
- **Envoi** : un e-mail (chiffres clés, tableaux, barres) aux comptes du
  portail du client et aux adresses ajoutées au projet, chacun pouvant être
  exclu ; le lien mène au rapport complet dans l'espace client, après
  connexion. PDF par l'impression du navigateur. Envoi automatique prévu,
  désactivé.

---

### 1.5.0 — Import et RGPD

Ramener les données de l'ancienne plateforme, et savoir les rendre ou les
effacer.

- **Import CSV** depuis l'interface, par entité : clients, contacts, projets,
  temps passé. Aperçu des premières lignes, correspondance des colonnes
  mémorisée, détection des doublons (SIRET, e-mail, nom), rapport de ce qui
  est entré et de ce qui a été ignoré, et un import rejouable sans doublon.
  Sert aux autres agences autant qu'à la reprise.
- **Export CSV** des mêmes entités, avec les mêmes colonnes : ce qui entre
  peut ressortir.
- **RGPD** : export de tout ce qui concerne un client ou un compte (JSON et
  fichiers, dans une archive), suppression définitive avec délai de
  rétractation, purge des comptes inactifs selon une durée réglable. Chaque
  export et suppression au journal d'audit. La liaison Discord y entre par
  `DiscordService.Export` et `DiscordService.Forget`, déjà écrits : l'oubli
  prévient le bot dans la transaction de la suppression.

---

### 1.6.0 — Sources du rapport

Enrichir le rapport mensuel, un module ou un fournisseur à la fois, chacun
activable. Voir [la maintenance des sites](docs/maintenance-des-sites.md).

- **Mises à jour des sites** : l'environnement se choisit par projet dans
  l'interface ; Piilot lance le workflow du dépôt et attend son compte rendu.

- **Coolify** : historique des déploiements du mois par son API, projet lié à
  son application.
- **Git** (GitHub d'abord, GitLab ensuite) : pull requests fusionnées du mois,
  en distinguant les mises à jour de dépendances (Renovate, Dependabot) et
  les correctifs de sécurité. Le webhook en garde déjà l'auteur et la
  branche.
- **Sauvegardes** : un point d'appel que les sauvegardes du site appellent en
  fin d'exécution, protégé par un jeton par projet ; dernière sauvegarde
  réussie et nombre sur le mois ; date du dernier test de restauration
  saisie à la main.
- **Domaine** : expiration par RDAP, relevée chaque semaine ; alerte aux
  admins à 60 et 30 jours.

---

### 1.7.0 — Qualité, documents et santé du site

Chaque projet client a son cadre écrit, du devis au PV de recette, et la CI
garantit que les parcours clés tiennent. Pas de démo : ni données ni compte
de démonstration (voir D15).

**Qualité**

- **Tests de bout en bout** en CI sur les parcours clés : connexion, projet,
  ticket, validation client, e-mail entrant, import, RGPD, et les parcours
  documentaires de cette version : acceptation d'un document, PV de recette,
  passage d'étape bloqué.
  *En place : Playwright contre l'image de production (`e2e/`, job `e2e` de
  la CI), avec les parcours connexion, projet, ticket, validation client,
  e-mail entrant, import et RGPD. Restent les parcours documentaires, qui
  arrivent avec leurs écrans.*

**Documents de projet** (voir D9 et D16, et [la conception](docs/documents-de-projet.md))

Un projet client, hors projet interne, ne change plus d'étape sans ses
documents. Deux natures, qu'on ne mélange pas :

- **Documents déposés** : un PDF rédigé ailleurs, classé par type — devis,
  cahier des charges, contrat, accord de sous-traitance RGPD (DPA), cession
  de droits, compte rendu, maquette, autre — et versionné. Chaque version est
  figée par son empreinte ; le client l'accuse d'un clic depuis le portail
  (« lu », « accepté »), horodaté, visible de l'agence et inscrit au journal
  d'audit.
- **PV de recette**, natif : les livrables recettés et trois issues — sans
  réserves, avec réserves, refus. Chaque réserve devient un ticket, et le PV
  se clôt à la levée de la dernière. Sans réponse après des relances tracées,
  la recette est réputée tacite au bout d'un délai réglable. La date du PV
  ouvre la période de garantie : un ticket s'y distingue, sous garantie ou
  facturable.
- **Avenant**, natif : ce qui sort du cahier des charges — périmètre, montant,
  délai — chiffré et accepté par le client sur le portail, ouvert depuis un
  ticket « évolution ». Le montant reste hors de vue du rôle `team` (D1).
- **Étapes bloquées** : passer de « cadrage » à « production » exige le devis
  et le cahier des charges acceptés, plus le DPA si le projet traite des
  données personnelles ; passer à « livré » exige le PV de recette, signé ou
  tacite. L'admin peut passer outre, avec un motif inscrit au journal
  d'audit.
- **Cession de droits** : jamais exigée. Déposée à la demande, le plus souvent
  quand le client change de prestataire.

*Préalable côté agence, hors code : ses conditions générales portent la
convention de preuve (l'acceptation depuis le portail vaut signature), la
clause de recette tacite et les conditions de la cession de droits. Sans
elles, Piilot garde la trace mais ne protège pas.*

**Santé du site sur le portail**

- **Disponibilité et certificat** des sites de production, lus dans le module
  de la 1.3, avec une pastille « tout va bien » et les incidents du mois.
  Alerte à l'équipe à l'ouverture d'un incident. Pas de SEO : ça reste sur
  l'ancienne plateforme.
  *Déjà en place, en avance sur la version : l'état et la disponibilité sur
  trente jours du site de chaque projet, dans le bandeau de sa page. Restent
  le certificat, les incidents du mois et l'alerte à l'équipe.*

**Terminé quand** : un projet client ne passe ni en production sans devis ni
cahier des charges acceptés, ni en livré sans PV de recette ; le client voit
la santé de ses sites sur le portail ; et la CI échoue si un parcours clé
casse.

---

### 1.8.0 — Interface en anglais

Piilot n'est plus réservé aux équipes francophones.

- **Système de traduction (i18n)** du front et des e-mails, en français et en
  anglais. Une langue de plus s'ajoute sans toucher au code.
- **Langue par compte**, avec une **langue par défaut d'instance** pour les
  nouveaux comptes et les e-mails sans destinataire connu.
- **Textes de l'API destinés à l'utilisateur** (erreurs, messages de
  validation) traduisibles, au lieu d'être écrits en dur.

**Terminé quand** : un compte en anglais parcourt les trois espaces et reçoit
ses e-mails sans voir un mot de français.

---

### 1.9.0 — Rapports internes

Ce que l'agence a fait, pour elle.

- **Temps par client et par projet** sur une période, facturable ou non, par
  personne et par prestation, export **CSV** pour la facturation, qui reste
  sur l'ancienne plateforme.
- **Activité de l'équipe** : charge par personne, temps saisi contre temps
  attendu, tâches livrées, retards, tickets traités.

Le compte rendu pour le client est passé dans le rapport mensuel de la 1.4.

---

### 1.10.0 — Portail : historique des mises en ligne

Le client voit ce qui a été mis en ligne sur son site, et ce que ça change.

- **Historique des mises en ligne** : les mises en ligne reçues par Git,
  avec ce qui a changé (tickets clos, pull requests fusionnées).

Les documents et la santé du site sont passés dans la 1.7.

---

### 1.11.0 — Connexion SSO

Se connecter avec l'identité que l'organisation utilise déjà.

- **Connexion OIDC facultative** : Keycloak, Authentik, Google Workspace et
  tout fournisseur compatible. Sans configuration, rien ne change.
- **Rattachement des comptes existants par e-mail** : une personne déjà
  inscrite retrouve son compte et ses droits, sans doublon.
- **Rôle par défaut** pour un compte créé par la première connexion, réglable
  par l'admin.
- **Connexion par mot de passe toujours possible**, y compris pour les
  comptes rattachés.

**Terminé quand** : une équipe se connecte par son fournisseur d'identité,
et un compte existant garde son historique.

---

### 1.12.0 — Fin de l'ancienne plateforme pour la gestion de projet et le CRM

Ce qui manque encore pour ne plus y retourner, et clore la V1.

- **Actions en masse** sur tâches, tickets et livrables : réassigner,
  décaler, changer le statut, archiver.
- **Recette** avec deux ou trois clients pilotes sur le portail ; seules des
  corrections entrent pendant ce temps.
- **Guide utilisateur** pour l'équipe et pour le client, servi depuis
  l'application.
- **Installation en une commande**, de la machine vide à une instance qui
  répond, et **guide « démarrer en 5 minutes »** : installer, se connecter,
  créer un projet, inviter un client. Venus de la 1.7, sans la démo.
- Critères de sortie de la V1 tous cochés ; l'ancienne plateforme ne garde
  que la facturation, le SEO, le CMS et le RH.

---

## Exploitation et correctifs

Sortent en correctifs (1.0.1, 1.0.2…), au fil de l'eau :

- **Infrastructure** : supervision et alertes de l'instance elle-même
  (les sauvegardes sont en 1.1, la disponibilité des sites clients en 1.3).
- **Sécurité** : revue de la surface portail, CSP, limitation de débit.
- **Nettoyage** : correction des textes périmés, retrait des éléments
  factices qui reviennent plus tard.

---

## Décisions à trancher

| # | Question | Recommandation |
|---|---|---|
| **D1** | Que voit le rôle `team` ? | Tous les projets en lecture. Pas de pipeline commercial, pas de montants. |
| **D2** | Domaine de production | Un sous-domaine unique. `COOKIE_DOMAIN` vide. |
| **D3** | Nom affiché | « Piilot » pour le produit, « Plugiit » pour l'agence. |
| **D4** | Fournisseur d'e-mails | Brevo ou Scaleway TEM (hébergé UE). |
| **D5** | Données de l'ancienne plateforme | Import CSV depuis l'interface (1.5), par entité, rejouable. Pas de lecture directe de l'ancienne base. |
| **D6** | Stockage des fichiers | Disque local tant qu'une seule instance. Visibilité par fichier : interne par défaut. |
| **D7** | E-mail entrant | Les deux : boîte IMAP relevée par un job (par défaut), webhook du fournisseur en option. Jamais dans la requête HTTP. |
| **D8** | Rendez-vous | Un lien externe par membre (Cal.com, Calendly, Google). Pas de créneaux dans Piilot. |
| **D9** | Documents et signature | PDF classés, chaque version figée par son empreinte, avec accusé « lu / accepté » horodaté depuis un compte connecté. C'est une signature électronique simple au sens d'eIDAS, renforcée par la convention de preuve des conditions générales de l'agence. Pas de prestataire de signature : une dépendance payante, dont l'offre d'entrée est aussi une signature simple. |
| **D10** | Santé du site | Déléguée à Uptime Kuma, que l'agence fait déjà tourner : Piilot relève son /metrics et reçoit son webhook (1.3). Pas de sonde maison, pas de SEO. |
| **D12** | Mises à jour des sites | Piilot commande, il n'exécute pas : workflow GitHub Actions du dépôt, sur l'environnement choisi par projet, avec compte rendu obligatoire. Une panne de Piilot ne touche aucun site. GitHub d'abord ; GitLab ne connaît pas `workflow_dispatch`. |
| **D11** | Cadence | Au fil de l'eau : une version dès qu'une fonction est prête, dans l'ordre du tableau. |
| **D13** | Bot Discord | Chantier hors version, prioritaire, indépendant du reste : accès machine par clé sous `/api/v1/bot`, liaison d'un compte par code à usage unique, flux d'événements relu par le bot. Piilot n'appelle jamais Discord. Les notifications (livrable à valider, réponse à un ticket), `/ticket`, `/projet` et un salon par client passeront par le même flux. Voir [le bot Discord](docs/discord.md). |
| **D14** | Connecteur Claude | Chantier hors version, comme D13. Piilot sert d'autorisation OAuth 2.1 et de serveur MCP (`/mcp`) pour claude.ai, Desktop et Claude Code ; seules les deux identités publiques de Claude sont admises. Chaque outil rappelle la route REST de l'interface, au nom du compte : mêmes permissions, même validation, même audit, et chaque écriture de Claude s'inscrit au journal. Arbitré le 2026-12-01 : lecture puis tout le back-office, en quatre lots. Deux portées accordées à part sur l'écran de consentement : `piilot:write`, gestion de projet et CRM, plus les gestes qui écrivent au client (rapport, livrable ou document publié, PV ou avenant émis, réponse publique à un ticket), chacun confirmé par l'utilisateur ; `piilot:settings`, jamais cochée par défaut : référentiels, modules et intégrations secrets compris, comptes et rôles, RGPD et imports. Garde-fous : suppressions et envois annoncés à Claude comme irréversibles ou écrits au client, pour qu'il demande l'accord ; secrets en écriture seule ; jamais son propre compte, son rôle ni ses permissions, ni le dernier admin ; ni mise à jour de site ni de Piilot. Claude ne voit que les outils de ses portées : `tools/list` est filtré par connexion. Voir [le connecteur Claude](docs/connecteur-claude.md). |
| **D15** | Ordre des versions | La qualité (1.7) passe avant les nouvelles fonctionnalités : on n'ajoute pas un parcours qu'on ne sait pas tester sans le casser. Les documents de projet et la santé du site la rejoignent, leurs parcours compris dans les tests de bout en bout. Pas de démo, ni données ni compte. L'interface en anglais suit (1.8). |
| **D16** | Documents de projet | Un projet client ne passe en production qu'avec son devis et son cahier des charges acceptés, plus le DPA s'il traite des données personnelles, et en livré qu'avec son PV de recette, signé ou tacite. Projets internes exemptés ; l'admin passe outre avec un motif, au journal d'audit. Ce qui est rédigé ailleurs est déposé ; ce qui porte des données (PV de recette, avenant) est natif. La cession de droits n'est jamais exigée : déposée à la demande, à des conditions fixées dès le devis. |
