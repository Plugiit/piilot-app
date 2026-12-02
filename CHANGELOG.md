# Changelog

Toutes les versions notables de Piilot. Format inspiré de
[Keep a Changelog](https://keepachangelog.com/fr/1.1.0/), numérotation
[SemVer](https://semver.org/lang/fr/). La feuille de route est dans
[ROADMAP.md](ROADMAP.md).

Chaque section est rédigée au moment de la release, à partir d'un brouillon
de Claude Code relu avant publication, puis reprise telle quelle sur la page
de release GitHub. Voir « Publier une version » dans le README.

<!-- releases -->

## [1.7.2] — Exemplaires signés et connecteur Claude en écriture · 2026-12-02

Deux nouveautés et un correctif. L'admin enregistre désormais une pièce signée hors du portail (un devis renvoyé signé par e-mail, un PV signé sur papier), qui vaut décision. Le connecteur Claude passe de la lecture à l'écriture sur tout le back-office. Enfin, l'API refuse les gestes dangereux sur son propre compte et ne laisse plus disparaître le dernier admin.

### Nouveautés

#### Exemplaires signés hors plateforme

- **Sur les documents à accepter, les PV de recette et les avenants**, l'admin dépose l'exemplaire signé par le client, en PDF, avec la date de signature, le canal de réception (e-mail, courrier, signature électronique tierce, autre) et une note. L'exemplaire est figé par son empreinte SHA-256.
- **Il vaut décision**, à la date de signature : la version du document passe acceptée, ce qui lève le blocage d'étape et l'« en attente du client » ; pour un PV, l'admin choisit l'issue (sans réserves, avec réserves qui deviennent des tickets, refus) ; un avenant signé vaut acceptation.
- **Deux cas** : déposer l'original et l'exemplaire signé ensemble (la version est publiée déjà acceptée, sans e-mail au client), ou joindre l'exemplaire à une version déjà publiée. Un PV ou un avenant peut être émis et signé en une fois, sans compte du portail.
- **Décision déjà prise** sur le portail, ou PV tacite : l'exemplaire s'ajoute en complément, sans changer la décision. Une pièce refusée ou retirée le refuse.
- **Remplacement** d'un exemplaire déposé par erreur, avec un motif : l'ancien reste visible de l'admin, marqué « remplacé ». S'il concernait un autre client, une case l'efface du disque en gardant sa trace (date, empreinte, motif).
- **Portail** : le client voit l'original et l'exemplaire signé, avec « Signé le …, reçu par … », et peut les télécharger. Aucun e-mail ne part.
- **Preuve distincte** : l'exemplaire est en ajout seul, inscrit au journal d'audit, au dossier de preuve et à l'export RGPD, et n'imite jamais un accusé du client. Seul l'admin le dépose (`documents.manage`) ; une pièce chiffrée reste sous `budgets.read`.

#### Connecteur Claude en écriture

- **Deux portées nouvelles**, chacune accordée à part sur l'écran de consentement : `piilot:write` (« Modifier », gestion de projet, CRM, envois au client) et `piilot:settings` (« Régler », jamais cochée par défaut : référentiels, modules et intégrations, comptes et rôles, RGPD et imports). Une connexion existante n'obtient une nouvelle portée que par un nouveau consentement.
- **Outils** : projets, équipe, tâches, sous-tâches, commentaires, jalons, temps et chrono, tickets, livrables, documents, PV, avenants ; clients, contacts, interactions ; modèles de projet, services, réponses types, formules de maintenance, applications de la barre latérale, réglages de la recette et des rapports ; modules, comptes et rôles, RGPD, imports.
- **Liste filtrée par portée** : Claude ne reçoit que les outils de ce qui a été accordé (38 en lecture, 114 avec « Modifier », 198 avec tout), ce qui réduit ce que chaque conversation charge.
- **Garde-fous** : tout geste qui atteint le client (réponse publique, publication, émission, envoi de rapport) exige une confirmation explicite ; chaque suppression est annoncée irréversible ; aucun geste sur son propre compte ; les secrets s'écrivent sans jamais être relus. Restent fermés à tout outil : lancer une mise à jour de Piilot ou d'un site, et tirer le jeton de sauvegarde d'un site.
- Chaque outil rappelle la route de l'interface au nom du compte : mêmes permissions, même validation, même journal d'audit (agent « Piilot MCP (Claude) »).

### Corrections

- **Gestes sur son propre compte** : l'API refuse (409 `SELF_CHANGE`) d'envoyer un lien de réinitialisation ou de lancer un effacement RGPD sur le compte de l'appelant.
- **Dernier admin** : il est compté sous verrou dans la transaction qui le retire. Deux désactivations ou changements de rôle simultanés ne peuvent plus laisser l'instance sans admin actif (409 `LAST_ADMIN`).

### À savoir pour le déploiement

- Migration appliquée au démarrage : 000070, exemplaires signés hors plateforme.
- Connecteur Claude : les connexions existantes restent en lecture. Pour écrire ou régler, reconnecter Piilot dans Claude et cocher « Modifier » ou « Régler ». La documentation (`docs/connecteur-claude.md`) et la décision D14 décrivent le périmètre et ses garde-fous.

## [1.7.1] — Correctifs · 2026-11-30

Trois correctifs après la 1.7.0 : un PV de recette clos valide ses livrables, le client lit un libellé clair quand son site tombe, et l'adresse du visiteur est la bonne derrière Cloudflare.

### Corrections

- **Un PV clos valide ses livrables** : à la clôture d'un PV de recette (accepté sans réserves, réputé accepté, ou dernière réserve levée), les versions qu'il recette passent « validées », avec l'origine « PV n° … », la date de la clôture, une notification et une entrée au journal d'audit par livrable. C'est la version recettée qui est validée : une version déposée après l'émission du PV reste en attente. Une version sur laquelle le client avait donné des retours ne change pas ; le brouillon du PV le signale, et le PV clos liste ces livrables. Les PV clos avant cette version ne sont pas rejoués.
- **Libellé clair des pannes pour le client** : la page *Santé du site* et le rapport mensuel (page et e-mail) affichent « Le site ne répondait pas », « Erreur du serveur », « Page introuvable », « Certificat invalide », « Adresse introuvable » ou « Site indisponible », au lieu de la raison brute d'Uptime Kuma. L'équipe voit toujours la raison brute, dans l'aperçu du rapport (masquée à l'impression) et dans l'alerte d'incident. Les rapports déjà envoyés en profitent aussi.
- **Adresse du visiteur derrière Cloudflare** : quand une requête arrive d'une adresse de Cloudflare, la passerelle prend l'adresse du visiteur dans `CF-Connecting-IP` ; venu d'ailleurs, cet en-tête est ignoré. Avant, l'adresse enregistrée avec les accusés et au journal d'audit était celle de Cloudflare, et la limite de tentatives de connexion par adresse était partagée entre tous les visiteurs passant par le même nœud. Sans Cloudflare, rien ne change.

### Technique

- API du portail : l'incident d'un site porte `reason` (le libellé) à la place de `message` ; dans le rapport, `reason` s'ajoute et `message` arrive vide pour le client.
- Exemple nginx du README : il transmet désormais `X-Forwarded-For`.

### À savoir pour le déploiement

- Migration appliquée au démarrage : 000069, origine « PV n° … » des versions de livrables et validation à la clôture du PV.
- Nouvelle variable d'environnement, facultative, sur le service `app` : `CLOUDFLARE_IPS`. Vide, les plages publiées par Cloudflare intégrées à l'image ; `off`, l'en-tête `CF-Connecting-IP` n'est jamais lu ; une liste de plages séparées par des virgules remplace celles de l'image (avec Cloudflare Tunnel, l'adresse de `cloudflared`).
- Après déploiement derrière Cloudflare, une connexion depuis l'extérieur doit laisser au journal d'audit l'adresse du poste, et non une adresse de Cloudflare.

## [1.7.0] — Qualité, documents et santé du site · 2026-11-30

Chaque projet client a désormais son cadre écrit, du devis au PV de recette, et Piilot refuse de faire avancer un projet sans ses pièces. Le client accepte ces pièces depuis le portail, sans prestataire de signature : un accusé horodaté, depuis son compte, sur une version figée par son empreinte. Il voit aussi la santé de ses sites. Enfin, les parcours clés sont joués de bout en bout à chaque pull request : la CI échoue si l'un d'eux casse.

### Points forts

- **Documents de projet** : devis, cahier des charges, contrat, DPA, cession de droits, compte rendu, maquette… déposés en PDF, figés par leur empreinte SHA-256 à la publication, lus ou acceptés par le client sur le portail, avec un reçu par e-mail.
- **PV de recette** : rédigé dans Piilot et tranché par le client (sans réserves, avec réserves, refus). Chaque réserve devient un ticket, le PV se clôt à la levée de la dernière, et un PV sans réponse après relances est réputé accepté. Sa date ouvre la garantie.
- **Avenant** : ouvert depuis un ticket « évolution », chiffré, accepté par le client sur le portail, puis reporté sur le projet en un clic.
- **Étapes bloquées** : un projet client ne passe plus en production sans devis ni cahier des charges acceptés (plus le DPA s'il traite des données personnelles), ni en livré sans PV de recette clos. L'admin peut passer outre, avec un motif inscrit au journal.
- **Santé du site sur le portail** : pastille, certificat, incidents du mois, et alerte à l'équipe à l'ouverture d'un incident.
- **Tests de bout en bout** en CI, sur l'image de production.

### Nouveautés

#### Équipe et administration

- **Onglet Documents** de la fiche projet : dépôt d'un PDF en brouillon, publication qui fige la version et prévient le client, panneau des versions et de ce que le client en a dit, vérification d'un fichier par son empreinte dans le navigateur. L'admin exporte le dossier de preuve du projet en zip, chaque empreinte revérifiée à l'export.
- **Procès-verbaux de recette** dans le même onglet : brouillon avec les livrables recettés, émission confirmée, suivi des relances et des réserves. Les délais de relance, de recette tacite et la durée de garantie se règlent dans *Paramètres › Recette des projets*.
- **Garantie** : les anomalies portent l'étiquette « sous garantie » ou « facturable », dans les listes, le kanban et la fiche ticket.
- **Avenant** : « Rédiger un avenant » sur un ticket « évolution » ; périmètre, montant, heures et délai, émission au client, puis report du montant et des heures sur le projet une fois accepté.
- **Étapes du projet** : chaque changement d'étape (en-tête, liste, paramètres, création) affiche « Il manque des pièces » avec la liste des manques ; l'admin peut déroger avec un motif d'au moins 10 caractères. Les paramètres du projet demandent s'il traite des données personnelles. L'onglet Documents montre ce qui manque pour la production et la livraison, et les dérogations passées.
- **Alerte d'incident** : cloche et e-mail aux comptes qui gèrent les rapports, dans les 15 secondes. Un site qui retombe dans l'heure ne prévient pas une seconde fois ; la préproduction, les projets internes et les sites sans projet ne préviennent jamais.

#### Client

- **Documents, PV et avenants** sur la fiche projet et dans les actions requises de l'accueil, chacun avec sa page : lecture ou acceptation d'un document, réponse à un PV avec saisie des réserves, acceptation ou refus d'un avenant. Un reçu part par e-mail à chaque acceptation.
- **Santé du site** : une pastille dans le bandeau du projet (« Tout va bien », « Certificat à renouveler », « N incidents ce mois-ci », « Hors ligne ») et une page *Santé du site* avec la disponibilité sur 30 jours, le certificat et son échéance, et les incidents du mois.

### Comportements à connaître

- Le contrôle des étapes porte aussi sur la **création** : un projet client ne naît plus directement en production sans ses pièces ni une dérogation. Les projets déjà en cours ne sont contrôlés qu'à leur prochain changement d'étape. L'import CSV passe par une dérogation automatique, tracée.
- Sans envoi d'e-mails configuré, aucune relance de PV n'est inscrite et **la recette tacite ne court pas** ; l'écran du PV le dit.
- Un avenant n'a **ni relance ni acceptation tacite** : il engage une dépense. Un montant à zéro est admis, pour un avenant qui ne fait qu'allonger le délai.
- Accepter un PV ne valide pas les livrables qu'il recette : ils suivent leur propre circuit.
- La raison d'un incident est montrée au client telle qu'Uptime Kuma la donne, comme dans le rapport mensuel.
- Kuma ne donnant que des jours restants, l'échéance du certificat est juste à un jour près.

### Technique

- **Preuve** : versions publiées, PV émis, avenants émis et accusés ne se modifient ni ne s'effacent, garde en base comprise ; seuls l'effacement RGPD et la purge, déclarés, y dérogent. L'accusé porte l'empreinte et la phrase affichées au client : un écart est refusé (409).
- **Étapes** : la règle tient en base, par un déclencheur sur la création, le statut et le passage d'interne à client. Aucun chemin d'écriture du statut ne peut l'oublier.
- **D1** : devis, contrat, cession et montants des avenants restent hors de vue du rôle `team` (permission `budgets.read`).
- **RGPD** : documents, PV, avenants émis et dérogations dans l'export du client. L'effacement d'un client qui a accepté une pièce est refusé pendant la durée de conservation (409 `EVIDENCE_RETAINED`), sauf motif écrit ; au-delà, une purge quotidienne efface l'identité des accusés.
- **Tests de bout en bout** : Playwright, 16 tests contre l'image de production sur une pile jetable (`make e2e`), et un job `e2e` en CI, sans nouvelle tentative. Les traces partent en artefact quand un parcours casse.

### À savoir pour le déploiement

- Migrations appliquées au démarrage :
  - 000064 : alerte et incidents du mois de la santé du site.
  - 000065 : documents de projet, versions, accusés, et les permissions `documents.read` et `documents.write` (admin et équipe), `documents.acknowledge` (client) et `documents.manage` (admin).
  - 000066 : PV de recette, réserves, relances, réglages de la recette et garantie des projets.
  - 000067 : étapes bloquées, question des données personnelles et dérogations.
  - 000068 : avenants.
- Nouvelle variable d'environnement, facultative : `EVIDENCE_RETENTION`, durée de conservation des preuves (`52560h`, soit 6 ans, par défaut).
- L'adresse IP enregistrée avec un accusé n'est fiable que si le proxy de production réécrit `X-Forwarded-For`.
- Préalable côté agence, hors code : les conditions générales doivent porter la convention de preuve (l'acceptation depuis le portail vaut signature), la clause de recette tacite et les conditions de la cession de droits. Sans elles, Piilot garde la trace mais ne protège pas.

## [1.6.1] — Correctifs · 2026-11-30

Cette version corrige la publication des images. Une release rejouée ne peut plus faire reculer `latest`, et une instance qui tire par erreur une image plus ancienne que sa base s'arrête avec un message clair au lieu de redémarrer sans explication.

### Corrections

- **Image `latest`** : le tag `latest`, le tag `X.Y` et le label « Latest » de la release GitHub ne sont plus posés que pour la plus haute version stable. Le 16 novembre, la republication simultanée des tags v1.5.0 et v1.6.0 avait fait pointer `latest` sur la 1.5.0. Il a été remis sur la 1.6.0 le 30 novembre.
- **Démarrage sur une base plus récente que l'image** : l'API refuse de démarrer et indique la version de la base, la dernière version que l'image connaît, et qu'il faut vérifier `PIILOT_TAG` ou le tag `latest`. Avant, l'erreur brute du migrateur ne disait rien de la cause. Le schéma n'est pas touché.
- **Release rejouée** : une release GitHub déjà publiée est mise à jour au lieu de faire échouer la publication.

### Si votre instance redémarre en boucle

Une instance qui suit `latest` et qui a été redéployée entre le 16 et le 30 novembre a pu tirer la 1.5.0 alors que sa base était déjà en 1.6.0 : le service `server` redémarre en boucle et l'application reste injoignable. Redéployer suffit, `latest` pointe de nouveau sur la dernière version. Aucune donnée n'est touchée : la 1.5.0 s'arrête avant d'écrire en base.

### Documentation

- **Feuille de route** : la 1.7 réunit la qualité (tests de bout en bout en CI), les documents de projet (devis, cahier des charges, PV de recette, avenant) et la santé du site sur le portail. La démo n'est plus prévue.

## [1.6.0] — Sources du rapport · 2026-11-16

Cette version permet aux rapports de maintenance de s'appuyer sur ce qui a réellement été mis en ligne et fusionné. Depuis l'espace Admin, on connecte Piilot à une instance Coolify et on lie chaque projet à ses applications. Les pull requests fusionnées sur GitHub sont rattrapées quand le webhook en a manqué. Le rapport indique au client d'où viennent les mises en ligne, et un brouillon est retenu tant que ses sources ne sont pas à jour.

### Points forts

- **Module Coolify** : Piilot relève les applications et les déploiements réussis d'une instance Coolify. Le rapport s'appuie sur ces déploiements en priorité sur ceux reçus par webhook.
- **Liaison des projets** : chaque projet se lie à ses applications Coolify de production et de préproduction, depuis son onglet Maintenance.
- **Rattrapage des pull requests** : les pull requests fusionnées sur GitHub sont synchronisées avec leurs étiquettes, ce qui complète ce que le webhook n'a pas reçu.
- **Source des mises en ligne** : le rapport précise si les mises en ligne sont établies d'après Coolify ou d'après le dépôt.
- **Brouillons retenus** : un brouillon de rapport est retenu tant que les déploiements ou la synchronisation Git du projet ne sont pas à jour.

### Nouveautés

#### Admin

- **Paramètres › Modules › Coolify** : vous activez le module et renseignez l'adresse de l'instance, le jeton d'API et la fréquence de relève, de 15 minutes à 24 heures (60 minutes par défaut). L'écran affiche la date de la dernière relève et sa dernière erreur. Un bouton lance une relève immédiate. Le jeton n'est jamais réaffiché.
- **Applications Coolify** : le module liste les applications de l'instance. Une application qui disparaît de Coolify reste visible et marquée absente.
- **Onglet Maintenance › Déploiements** : sur un projet, vous choisissez ses applications Coolify et indiquez pour chacune s'il s'agit de la production ou de la préproduction. La carte affiche les derniers déploiements relevés.
- **Onglet Maintenance › Pull requests fusionnées** : la carte affiche l'état de la synchronisation des pull requests du projet (dernier succès, dernière erreur) et permet de la relancer. Seuls les dépôts GitHub sont pris en charge pour l'instant ; GitLab reste couvert par son webhook.
- **Rapports** : avant la création d'un brouillon, Piilot demande une relève des déploiements et attend la synchronisation Git du projet, pendant un délai borné. La vue du rapport affiche la source des mises en ligne et, le cas échéant, le motif de retenue (déploiements périmés ou synchronisation Git périmée), avec un lien vers l'onglet Maintenance. Ces motifs restent réservés à l'équipe.

#### Client

- **Rapport de maintenance** : le mail, en HTML comme en texte, et la page du rapport indiquent si les mises en ligne sont établies « d'après Coolify » ou « d'après le dépôt ».

### Améliorations

- **Détection des mises à jour et des correctifs** : une pull request portant l'étiquette « dependencies » compte comme une mise à jour de dépendance. Une pull request portant l'étiquette « security » ou « sécurité » compte comme un correctif de sécurité. Les étiquettes reçues par webhook sont désormais enregistrées. Un correctif de sécurité de Dependabot sans étiquette ni mention dans le titre n'est pas compté.

### Technique

- Le jeton Coolify est chiffré en base. Il faut le ressaisir quand l'hôte de l'adresse de l'instance change.
- Le client Coolify ne suit pas les redirections, pour que le jeton ne parte jamais vers une autre adresse. Il refuse les réponses trop volumineuses au lieu de les tronquer.
- La relève des déploiements ne dépend pas de l'ordre de pagination de Coolify. Elle lit au plus 2 000 déploiements par application et échoue au-delà plutôt que de tronquer la liste. Elle est idempotente : un même déploiement n'est jamais enregistré deux fois.
- Relève Coolify et synchronisation Git s'exécutent en tâches de fond, avec un délai maximal (2 minutes par application et 15 minutes au total pour Coolify, une minute par projet pour Git). Un dépassement est enregistré comme une erreur lisible et n'est pas retenté en boucle.
- Lecture des pull requests GitHub paginée, avec un plafond explicite. Le lien de page suivante n'est suivi que vers le même hôte.

### À savoir pour le déploiement

- Migrations appliquées au démarrage :
  - 000061 : tables des réglages et des applications du module Coolify.
  - 000062 : liaison des projets aux applications Coolify et identifiant externe des déploiements. La contrainte d'unicité des déploiements est remplacée par deux index uniques, un pour les webhooks et un pour Coolify. Un retour arrière supprime les déploiements relevés chez Coolify ; ils se relisent ensuite sur les deux derniers mois seulement.
  - 000063 : étiquettes des pull requests et état de la synchronisation Git par projet.
- Nouvelles variables d'environnement, facultatives :
  - `COOLIFY_API_URL` : adresse de l'instance Coolify, sans `/api/v1`. Une valeur qui ne commence pas par `http://` ou `https://` empêche l'API de démarrer.
  - `COOLIFY_API_TOKEN` : jeton d'API complet, tel que Coolify l'affiche (identifiant, `|`, secret).
  - Quand elles sont renseignées, ces variables priment sur *Paramètres › Modules*, et l'écran les affiche en lecture seule. `COOLIFY_URL` n'est volontairement pas lue : Coolify l'injecte dans chaque conteneur avec l'adresse de l'application elle-même.
- Prérequis :
  - Coolify : activer l'API dans les réglages de l'instance, créer un jeton limité à la lecture des ressources utiles et autoriser l'adresse IP de Piilot.
  - GitHub : ajouter la permission « Pull requests : lecture » au jeton GitHub déjà enregistré dans Piilot.
- Le module Coolify, la liaison des projets, la synchronisation Git, leurs limites connues et les points à vérifier sur une instance Coolify réelle sont décrits dans `docs/maintenance-des-sites.md`.

## [1.5.0] — Import et RGPD · 2026-11-15

Cette version permet à l'agence de reprendre ses données existantes et de remplir ses obligations RGPD depuis l'espace Admin. On peut importer et exporter en CSV les clients, contacts, projets et saisies du temps, exporter les données d'une personne et planifier leur effacement avec un délai de rétractation. Les membres de l'équipe peuvent aussi connecter Claude à leur compte pour consulter Piilot en lecture, avec leurs propres droits.

### Points forts

- **Import CSV** : clients, contacts, projets et saisies du temps se chargent depuis un fichier, avec la correspondance des colonnes, une simulation qui n'écrit rien et un rapport ligne par ligne. Relancer un import ne crée pas de doublon.
- **Export CSV** : chaque entité s'exporte dans un fichier que l'import sait relire.
- **Export RGPD** : une archive des données d'un compte ou d'un client, fichiers compris, se prépare en arrière-plan et se télécharge jusqu'à son expiration.
- **Effacement RGPD** : un effacement se planifie avec un délai de rétractation et peut être annulé jusqu'à son exécution. Un effacement automatique des comptes inactifs peut être activé.
- **Connecteur Claude** : claude.ai, Claude Desktop et Claude Code se connectent à un compte Admin ou Team et consultent Piilot avec les droits de ce compte.

### Nouveautés

#### Admin

- **Paramètres › Import et export** : vous déposez un fichier, vous associez ses colonnes aux champs de Piilot, puis vous lancez une simulation ou l'import réel. L'import se déroule en arrière-plan. Le rapport indique pour chaque ligne si elle a été créée, ignorée ou rejetée, et pourquoi. Un import peut être supprimé.
- **Lecture des fichiers** : le séparateur (point-virgule, virgule ou tabulation) et l'encodage (UTF-8 ou Windows-1252) sont détectés. La correspondance des colonnes est mémorisée d'un import à l'autre.
- **Doublons** : Piilot reconnaît une ligne déjà importée à son identifiant Piilot, à sa clé d'import ou, pour un client, à son SIRET et à son nom. Un doublon est ignoré, jamais mis à jour. Un client homonyme dont le SIRET diffère est refusé.
- **Export CSV** : clients, contacts, projets et saisies du temps s'exportent par entité. Les cellules qu'un tableur pourrait interpréter comme une formule sont neutralisées, sans altérer les valeurs lors d'un nouvel import.
- **Paramètres › RGPD** : un seul écran regroupe les exports et les effacements, avec leur état, ainsi que la liste des clients supprimés du CRM, qui restent exportables et effaçables.
- **Export des données d'une personne** : depuis la fiche client ou depuis *Paramètres › Comptes*, vous demandez une archive des données du client ou du compte, pièces jointes des tâches et des tickets et logos de projets compris. Un seul export peut être en cours par personne.
- **Demande d'effacement** : après confirmation dans un dialogue, l'effacement est planifié. Le compte visé est désactivé pendant le délai de rétractation. Un bandeau sur la fiche client et dans les comptes signale l'effacement prévu et permet de l'annuler, ce qui rétablit l'état antérieur du compte.
- **Effacement des comptes inactifs** : s'il est activé, un compte non admin resté inactif pendant la durée choisie est planifié pour effacement. Une nouvelle connexion ou un renouvellement de session annule cet effacement.
- Ces opérations figurent au journal d'audit. Import, export et RGPD sont réservés au rôle admin.

#### Admin et Team

- **Mon compte › Intégrations › Claude** : la carte donne l'adresse à saisir dans Claude et la commande pour Claude Code. Elle liste les connexions en cours, que l'on coupe d'un geste après confirmation.
- **Écran de consentement** : il indique qui demande l'accès, pour quel compte et où partira le code d'autorisation. Il signale aussi un retour vers la machine locale. Seul le navigateur qui a lancé la demande peut l'accepter ou la refuser.
- **Outils de lecture pour Claude** : Claude consulte Piilot avec les permissions du compte connecté, relues à chaque appel. Chaque appel suit les mêmes contrôles et le même journal d'audit que l'interface. Les contenus venus de clients sont transmis à Claude comme des données, pas comme des instructions.
- **Rôles** : la permission « Connecter Claude à son compte » apparaît dans un groupe Claude de l'écran des rôles.

### Corrections

- Un lien de connexion forgé pouvait renvoyer vers un site tiers une fois les identifiants saisis. Après la connexion, seuls un chemin de l'application ou une adresse sur l'un de ses domaines sont désormais acceptés.

### Technique

- Connecteur Claude : serveur d'autorisation OAuth 2.1 qui n'accepte que les clients de Claude, sans enregistrement dynamique. PKCE S256, code à usage unique, jeton de renouvellement remplacé à chaque usage. Un code ou un jeton réutilisé révoque l'autorisation.
- Les connexions de Claude sont révoquées lors d'un changement ou d'une réinitialisation du mot de passe, d'un vol de session et de la désactivation du compte. Seules les empreintes des codes et des jetons sont conservées, et elles sont purgées à expiration.
- Serveur MCP sur `/mcp`, limité à 120 appels par minute, qui refuse les cookies de session et les origines étrangères. Nouvelle dépendance : `modelcontextprotocol/go-sdk` v1.8.0.
- Import, export RGPD et effacements s'exécutent en tâches de fond. L'import procède par lots de 500 lignes, et une ligne invalide n'affecte pas les autres.
- Les fichiers d'import jamais lancés et les archives RGPD expirées sont purgés automatiquement.
- Lecture et écriture CSV sans nouvelle dépendance.

### À savoir pour le déploiement

- Migrations appliquées au démarrage, toutes en ajout :
  - 000057 : permission `claude.connect` (rôles admin et team) et tables du connecteur Claude.
  - 000058 : permissions `data.import` et `data.export` (rôle admin) et tables de l'import.
  - 000059 : permission `rgpd.manage` (rôle admin), tables des exports et des effacements RGPD.
  - 000060 : un seul export RGPD en cours par personne ; les doublons éventuels sont marqués interrompus.
- Nouvelles variables d'environnement, toutes avec une valeur par défaut dans `docker-compose.yml` et contrôlées au démarrage (une valeur invalide empêche l'API de démarrer) :
  - `IMPORT_MAX_MIB` (10) : taille maximale d'un fichier d'import, sans dépasser `MAX_UPLOAD_MIB`. Si `MAX_UPLOAD_MIB` a été abaissé sous 10, abaissez aussi `IMPORT_MAX_MIB`.
  - `IMPORT_MAX_ROWS` (50000) : nombre maximal de lignes d'un fichier d'import.
  - `IMPORT_FILE_TTL` (168h) : conservation d'un fichier d'import jamais lancé.
  - `RGPD_EXPORT_TTL` (168h) : durée pendant laquelle une archive RGPD reste téléchargeable.
  - `RGPD_EXPORT_MAX_MIB` (2048) : taille maximale d'une archive RGPD.
  - `RGPD_ERASURE_GRACE` (720h) : délai de rétractation avant l'exécution d'un effacement.
  - `RGPD_INACTIVE_AFTER` (0, désactivé) : durée d'inactivité avant l'effacement automatique d'un compte non admin, 720h au minimum si activé.
- Connecteur Claude : il est servi sous `/oauth`, `/.well-known` et `/mcp`. Voir `docs/connecteur-claude.md`.
- RGPD : `docs/rgpd.md` décrit ce qu'un effacement supprime, ce qu'il conserve et ce qu'il faut rejouer après la restauration d'une sauvegarde.

## [1.4.2] — Maintenance des sites et bot Discord · 2026-11-07

Piilot suit la santé des sites qu'il maintient : sauvegardes, domaines, mises à jour lancées sur l'environnement choisi. Le rapport mensuel ne part plus seul quand il a un doute. Le portail client est repensé, et un bot Discord peut relier les membres du serveur de l'agence à leur compte.

### Points forts

- **Mises à jour des sites** : l'environnement, production ou préproduction, se choisit explicitement pour chaque projet. Piilot demande au dépôt GitHub de lancer son workflow et attend son compte rendu. Il n'exécute rien sur le site : un compte rendu qui n'arrive pas vaut échec, et un échec arrête la planification.
- **Sauvegardes et domaines** : les sauvegardes d'un site se signalent à Piilot avec un jeton propre au projet, et l'échéance des domaines est relevée chaque semaine par RDAP. Une sauvegarde qui ne se signale plus déclenche une alerte aux admins, dans la cloche et par e-mail.
- **Rapport mensuel fiable** : sections Mises à jour, Sauvegardes et Domaine. Ce qui retient un rapport de partir seul est affiché, valider exige la version relue, et un e-mail abandonné se voit et se relance.
- **Portail client repensé** : accueil centré sur ce qui attend le client et le parcours de chaque projet ; Projets, fiche projet et Statistiques au dessin du back-office.
- **Bot Discord** : un membre lie son compte par un code à usage unique, depuis *Mon compte › Intégrations*. Le bot passe par un accès machine cloisonné et un flux d'événements. Piilot n'appelle jamais Discord.

### Nouveautés

#### Admin et Team

- **Paramètres du projet › Maintenance** : environnement des mises à jour, lancement à la demande ou planifié (tous les 1 à 90 jours), confirmation avant la production ; sauvegardes surveillées avec leur délai attendu et la date du dernier test de restauration ; domaines suivis, alerte à 60, 30, 14, 7 et 1 jours de l'échéance.
- **Paramètres › Dépôts Git** : jeton GitHub qui sert à lancer les workflows, chiffré, jamais réaffiché. Les pull requests de sécurité sont reconnues à leur étiquette.
- **Rapports mensuels** : la liste signale ce qui attend. La relecture montre ce qui retient l'envoi et les adresses qui n'ont pas reçu le rapport, avec leur relance. Un projet peut exiger la relecture de son rapport, et les formules proposent les nouvelles sections.
- **Mon compte › Intégrations** : carte Discord, pour lier son compte, en changer ou le délier. Sans bot branché, la carte le dit.
- Formulaires : erreurs affichées par champ ; le focus entre dans les confirmations en ligne, puis revient.

#### Portail client

- **Accueil** : « Ce mois-ci » en quatre tuiles, une seule boîte « À faire », chaque projet en cours en frise d'étapes (« vous êtes ici », de qui dépend la suite), l'historique d'un projet en tiroir.
- **Projets** et **fiche projet** aux cartes et au dessin de l'admin, onglets ancrés dans l'adresse.
- **Statistiques** : une carte du monde des pays, avec leur classement.
- Toutes les pages sur feuille blanche.

#### Bot Discord

- Clés machine `piilot_bot_…`, créées, listées et révoquées par la commande `bot-key` du conteneur, au journal d'audit. Elles ne valent que sous `/api/v1/bot`.
- Code de liaison de 8 caractères, valable 10 minutes, à usage unique. Le rachat est limité à 5 essais par membre et 60 au total par quart d'heure.
- Flux d'événements `discord_link.upserted` et `discord_link.removed`, écrit dans la transaction du changement : un changement de rôle, une désactivation ou une réactivation prévient le bot.

### Corrections

- Un projet en erreur ne prive plus les autres de leur rapport, et l'échec d'une étape ne bloque plus le passage des rapports.
- « Envoyé » voulait dire « mis en file » : la remise de chaque e-mail de rapport est désormais suivie.
- Les intitulés des champs de formulaire n'étaient pas reliés aux champs : ils sont désormais annoncés par les lecteurs d'écran.
- Une erreur serveur journalisait le chemin reçu, qui peut porter un identifiant ou un jeton de lien : elle journalise le motif de la route, et la passerelle tronque les chemins.
- Umami : un site disparu qu'aucun projet n'utilise est retiré à la synchronisation.

### À savoir pour le déploiement

- Migrations 000053 à 000056, en ajout : suivi de la remise des rapports ; sauvegardes signalées par les sites et échéance des domaines ; cibles et lancements des mises à jour ; rôle système `bot`, clés machine, liaisons Discord et flux d'événements. Permission `discord.link` accordée aux rôles admin, team et client.
- Aucune nouvelle variable d'environnement.
- Mises à jour des sites : un jeton GitHub à portée fine (« Actions : lecture et écriture ») dans *Paramètres › Dépôts Git*, et un workflow dans chaque dépôt. Voir `docs/maintenance-des-sites.md`.
- Bot Discord, facultatif : `bot-key create <nom>` dans le conteneur `server`, puis l'adresse interne de la passerelle pour le bot. Voir `docs/discord.md`.

## [1.4.1] — Portail : bandeau des sites · 2026-10-13

Le portail montre à chaque client l'audience et la disponibilité de ses sites, dès la page Projets. Et les sites des équipes Umami sont enfin lus.

### Points forts

- **Bandeau des sites** sous la barre des pages Projets : les visiteurs sur trente jours, en escalier, un site à la fois. Sur la page d'un projet, son site seul et sa disponibilité (« En ligne · 99,98 % sur 30 jours ») ; sans statistiques, la disponibilité seule.
- **Barre du portail épurée** et pages en pleine largeur, posées sur l'orange de la marque en feuille aux coins hauts arrondis.

### Nouveautés

#### Admin et Team

- Un projet dont le site de production est surveillé mais sans site Umami lié le signale, sur sa fiche et dans son onglet Disponibilité : le client n'en voit que la disponibilité. Un lien mène au choix du site Umami.

#### Portail client

- Sur la liste des projets, le site le plus visité d'abord, un sélecteur pour les autres. Au survol, les visiteurs du jour.
- La disponibilité est montrée à tous les clients dès qu'un site de production est surveillé ; hors ligne, l'étiquette passe en blanc plein pour se voir.
- La barre perd son filet et son bouton « + » ; l'adresse du compte, avec un chevron, ouvre le menu. Survol et état actif ont le même style.

### Corrections

- Umami : seuls les sites du compte étaient lus, pas ceux de ses équipes. Les équipes sont désormais lues une à une, quelle que soit la version d'Umami et le rôle du compte dans l'équipe.

### À savoir pour le déploiement

- Aucune migration, aucune nouvelle variable.
- Après la mise à jour, « Tester la connexion » dans *Paramètres › Modules › Umami* fait apparaître tout de suite les sites des équipes ; sinon, à la vérification horaire.
- L'endpoint du bandeau est `GET /api/v1/client/sites`, lu dans les tables locales des deux modules.

## [1.4.0] — Maintenance et rapport mensuel · 2026-10-13

Le temps passé en maintenance devient visible pour le client : les interventions sont tracées, comptées sur la formule du projet, et réunies chaque mois dans un rapport relu par l'agence avant d'être envoyé.

### Points forts

- **Interventions** : une saisie de temps qualifiée (contenu, correctif, mise à jour, support, autre), saisie une seule fois — elle compte aussi dans les rapports de temps. Visible ou non du client, avec une note écrite pour lui.
- **Formules de maintenance** : un temps inclus par mois, sans report, et les sections du rapport. Changer de formule ne réécrit pas les mois passés ; le dépassement s'affiche en minutes (« +35 min »), sans montant.
- **Rapport mensuel** : un brouillon par projet sous formule le 1er du mois — disponibilité (Uptime Kuma), audience (Umami), interventions, mises en ligne. Relu, complété d'un mot du mois, validé puis envoyé. Ses données sont figées à la génération ; un rapport envoyé ne change plus, la base le refuse.

### Nouveautés

#### Admin et Team

- **Suivi du temps** : une saisie peut être marquée comme intervention, avec sa nature et, si elle est visible, la note destinée au client.
- **Gestion de projet › Interventions** : le journal du mois, filtrable par projet, avec pour chaque projet le temps consommé sur le temps inclus.
- **Paramètres › Formules de maintenance** (admins) : créer, modifier, retirer une formule (une formule qui a servi ne se supprime pas) ; réglages d'envoi des rapports.
- **Paramètres du projet › Maintenance** : la formule à partir d'un mois, l'historique des périodes, les destinataires du rapport — comptes du portail moins ceux qu'on exclut, plus des adresses ajoutées.
- **Gestion de projet › Rapports mensuels** (admins) : liste par mois et par statut, génération à la demande, relecture, mot du mois, validation, envoi, régénération d'un brouillon. *Télécharger en PDF* par l'impression du navigateur.
- **E-mail du rapport** : chiffres clés, incidents, interventions, pages et sources en barres — pas de graphique (les messageries n'affichent pas le SVG), pas de pièce jointe — et un lien vers le rapport complet.

#### Portail client

- Page **Maintenance** d'un projet sous formule : temps consommé sur le temps inclus, interventions visibles du mois avec leur note, et la mention du temps passé en interventions internes.
- **Rapports mensuels** : l'archive des rapports envoyés et chaque rapport en entier, imprimable. Le lien de l'e-mail passe par la connexion puis y ramène.

### Corrections

- Ouvrir un lien profond du portail sans session affichait « Votre session a expiré » au lieu de mener simplement à la connexion.

### À savoir pour le déploiement

- Migrations 000050 à 000052, en ajout : nature, visibilité et note client des saisies de temps ; formules, périodes des projets et cumul mensuel des interventions tenu par déclencheur ; rapports figés, réglages d'envoi, destinataires ajoutés et exclus ; temps visible du client à côté du temps consommé. Permission `reports.write` accordée aux admins.
- Aucune nouvelle variable. L'envoi automatique existe mais est désactivé : un rapport ne part qu'après relecture, tant qu'il n'est pas activé dans *Paramètres › Formules de maintenance*.
- Les e-mails des rapports passent par la file d'envoi existante : SMTP doit être réglé pour qu'ils partent.

## [1.3.0] — Modules : disponibilité et statistiques · 2026-10-13

Piilot lit désormais la surveillance et l'audience des sites de l'agence — Uptime Kuma et Umami — sans jamais les appeler pendant une requête. Et le portail client s'ouvre sur un vrai tableau de bord.

### Points forts

- **Disponibilité des sites (Uptime Kuma)** : relève de `/metrics` toutes les 1 à 5 minutes, agrégats quotidiens gardés sans limite, incidents ouverts et fermés à la seconde par webhook — déduits des relèves à défaut. Un contrôle manquant ne compte ni pour ni contre la disponibilité.
- **Statistiques des sites (Umami)** : une page « Statistiques » sur le portail, pour le site de production du projet — visiteurs, visites, pages vues, rebond, durée, comparés à la période précédente, courbe, pages, sources, pays, appareils, visiteurs du moment. Tout est servi depuis un cache local rempli par une tâche de fond.
- **Tableau de bord du portail** repensé : quatre chiffres, un projet suivi mis en avant (onglets quand le client en a plusieurs), ses étapes, livrables, demandes et interlocuteurs, les actions requises et l'historique.
- **Fuseau de l'agence** réglable : `APP_TIMEZONE` remplace l'Europe/Paris écrite en dur.

### Nouveautés

#### Admin et Team

- **Paramètres › Modules** : les intégrations en cartes, chaque module sur sa page à onglets (réglages, sites, incidents). Adresse et clé chiffrées en base, « Tester la connexion » servi par la tâche de fond ; les variables `KUMA_*` et `UMAMI_*` priment et l'écran les montre en lecture seule.
- **Umami** : instance auto-hébergée (compte, jeton renouvelé seul) ou Umami Cloud (clé d'API). Version 2.x ou 3.x détectée d'après les réponses, changement de version reconnu et signalé, choix manuel possible.
- **Paramètres du projet › Disponibilité** et **› Statistiques** : lier un ou plusieurs sites, en production ou en préproduction, par une recherche qui s'ouvre au focus. Trente derniers jours, certificat, incidents ; un seul site de production par projet pour les statistiques.
- **Tableau de bord** : les tuiles « Projets », « Clients » et « Heures vendues » portent leur graphique (statuts empilés, courbe cumulée, barres mensuelles). Plus d'ombre sur le jour choisi de l'agenda.
- Les onglets des paramètres du projet passent en mode compact sous 1536 px pour tenir à 1024 px.
- Après une mise à jour, les onglets ouverts se rechargent d'eux-mêmes au premier moment sûr, au lieu d'un bandeau.

#### Portail client

- Tableau de bord : avancement moyen, livrables à valider, demandes en cours (courbe lissée sur trente jours), prochaine échéance ; projet suivi avec ses étapes et livrables ; actions requises, en rouge passé trois jours.
- *Projets* liste chaque projet avec son avancement et sa prochaine étape.
- Barre de navigation orange, compacte, avec une icône par page.
- Bouton **Statistiques du site** sur un projet dont le site de production est lié. Périodes prêtes (7 et 30 jours, mois en cours, mois précédent, 12 mois) ou personnalisées, vingt-quatre mois au plus.

### Corrections

- La fiche d'un projet du portail échouait quand le client n'avait pas de chargé de compte.

### À savoir pour le déploiement

- Migrations 000045 à 000049, en ajout : compteurs du tableau de bord du portail tenus par déclencheurs (avec un historique quotidien des demandes), tables du module de disponibilité, fuseau de l'agence recopié en base (`app_timezone()`), tables du module de statistiques (cache, demandes, visiteurs du moment, photo du mois).
- Nouvelles variables, toutes facultatives : `APP_TIMEZONE` (Europe/Paris ; un fuseau inconnu empêche le démarrage), `KUMA_URL`, `KUMA_API_KEY`, `UMAMI_URL`, `UMAMI_USERNAME`, `UMAMI_PASSWORD`, `UMAMI_API_KEY`. Sans réglage, les modules restent éteints.
- La clé d'API de Kuma, le mot de passe et la clé d'API d'Umami sont chiffrés avec une clé dérivée de `JWT_SECRET` : le changer oblige à les ressaisir.
- Pour des incidents à la seconde, ajouter dans Kuma une notification *Webhook* vers l'adresse affichée dans Piilot.

## [1.2.0] — E-mail ↔ tickets · 2026-10-07

Le client écrit un e-mail, Piilot en fait un ticket ; il répond à l'e-mail, sa réponse arrive sur le ticket. Et chaque geste sensible laisse une trace.

### Points forts

- **Tickets par e-mail** : une adresse de support relevée en IMAP ou poussée par webhook (Postmark, Mailgun, Brevo, e-mail brut). Une nouvelle demande devient un ticket avec accusé de réception ; une réponse rejoint son ticket, sans la citation du message précédent.
- **À trier** : ce que Piilot ne sait pas ranger seul attend un geste — ouvrir un ticket sur le bon projet, l'ajouter à un ticket, l'écarter. Rien n'est rejeté en silence.
- **Réponses types** à insérer dans la réponse à un ticket, variables remplies.
- **Journal d'audit** en ajout seul : connexions et échecs, rôles et permissions, invitations, suppressions, exports, portail, secrets. Filtrable, exportable en CSV.

### Nouveautés

#### Admin et Team

- **Paramètres › E-mails entrants** : adresse de support, relève IMAP (mot de passe chiffré en base, « Relever maintenant »), adresses des webhooks avec leur secret, état de la relève et du rangement. Les variables `INBOUND_*` priment et sont signalées.
- **Fil e-mail des tickets** : chaque e-mail au client porte une adresse de réponse `support+t47.<signature>@…` et un identifiant de message signés ; la réponse revient sur le bon ticket, et un numéro deviné sans sa signature ne mène nulle part.
- **Rangement** : réponse du client ajoutée au fil avec ses pièces jointes (un ticket clos rouvre) ; réponse d'un collègue en note interne ; nouvelle demande d'un compte du portail ou d'un contact du CRM ouverte en « Assistance » sur le projet du client s'il n'en a qu'un en cours. Réponses automatiques, rebonds, listes et e-mails de Piilot qui reviennent sont écartés ; au-delà de dix demandes en une heure, une adresse attend un humain.
- **Tickets › À trier** : lien dans la barre d'outils des tickets quand il y a quelque chose à trier, raison de la mise de côté, projets du client deviné, e-mail complet à la demande. Les admins sont prévenus dans la cloche.
- **Fiche ticket** : les messages arrivés par e-mail sont marqués « par e-mail », avec le nom de qui a écrit même sans compte ; « Déposé par » montre l'adresse d'un demandeur sans compte. Menu **Réponses types** au-dessus de la zone de réponse.
- **Paramètres › Réponses types** : créer, modifier, retirer ; `{prenom}`, `{numero}`, `{sujet}`, `{projet}`.
- **Paramètres › Journal d'audit** (admins) : filtres par famille d'action, dates et recherche, export CSV, rétention affichée.
- Menu des paramètres : un groupe **Intégrations** (Dépôts Git, E-mails entrants).

#### Portail client

- Un client sans compte du portail — un contact du CRM — suit sa demande par e-mail : les réponses lui arrivent, sans lien vers un espace qu'il n'a pas.
- Un e-mail de ticket invite à répondre directement quand l'adresse de support est réglée.

### Corrections

- Les e-mails de Piilot disaient tous « Merci de ne pas y répondre », y compris ceux auxquels on peut désormais répondre.

### À savoir pour le déploiement

- Migration 000044, en ajout : réglages et file de l'e-mail entrant, demandeur et messages par e-mail des tickets, fil des e-mails sortants, réponses types, journal d'audit (avec son déclencheur d'ajout seul), permission `audit.read` accordée aux admins, notification `inbound_email_held`.
- Nouvelles variables, toutes facultatives : `INBOUND_ADDRESS`, `INBOUND_IMAP_*`, `INBOUND_WEBHOOK_SECRET`, `AUDIT_RETENTION` (un an). Sans réglage, rien ne change : les tickets passent par le portail comme avant.
- La boîte de support doit accepter les adresses « plus » (support+…@) pour le rangement le plus fiable.
- Les signatures des adresses de réponse et le chiffrement du mot de passe IMAP dérivent de `JWT_SECRET` : le changer invalide les adresses de réponse déjà envoyées et oblige à ressaisir le mot de passe IMAP.

## [1.1.0] — Portail : livrables et prochaine étape · 2026-10-07

Le client voit ce qui vient et répond sans se connecter. Et l'instance se sauvegarde toute seule.

### Points forts

- **Valider** et **Faire un retour** directement depuis l'e-mail de dépôt : des liens signés, personnels, valables trente jours. Ouvrir le lien ne décide rien — c'est le geste sur la page qui enregistre la réponse.
- **Prochaine étape** et **interlocuteurs** sur la fiche d'un projet du portail : le prochain jalon, ce qui attend le client, où en est l'équipe, et qui joindre, avec un lien de rendez-vous.
- **Sauvegardes** : un service `backup` dans le `docker-compose.yml`, une archive par nuit (base + fichiers), rétention 7 jours / 4 semaines / 3 mois, copie S3 facultative, restauration testée en CI, état dans *Paramètres > Sauvegardes* et alerte aux admins quand elle manque.

### Nouveautés

#### Admin et Team

- **Onglet Livrables** sur la fiche d'un projet : la liste et l'état de ses livrables, sans passer par l'écran global filtré. « Déposer un livrable » y a le projet déjà choisi et propose le prochain jalon à atteindre.
- **Lien de rendez-vous** dans Mon compte (Cal.com, Calendly, Google Agenda…) : les clients le voient sur le portail à côté de l'e-mail et du téléphone. Pas de créneaux dans Piilot, rien à synchroniser.
- **Paramètres > Sauvegardes** (admins) : la dernière sauvegarde réussie, le journal des vingt derniers passages — échecs compris —, la marche à suivre pour restaurer. Une notification dans la cloche quand aucune sauvegarde n'a réussi depuis 36 h (`BACKUP_STALE_AFTER`), une fois par jour.

#### Portail client

- **Prochaine étape**, en tête de la fiche d'un projet : le prochain jalon non atteint et sa date, le nombre de livrables à valider (lien direct), les tâches terminées sur le total. Un site hébergé sans jalon ni livrable en attente n'affiche rien.
- **Vos interlocuteurs** : le chargé de compte du client puis l'équipe du projet, avec e-mail, téléphone et « Prendre rendez-vous ». Jamais un compte du portail, jamais un compte fermé.
- **Répondre depuis l'e-mail** : la page `/client/livrables/{id}/repondre` s'ouvre sans session, montre la version à juger, et enregistre la réponse au nom du compte destinataire par le même chemin que depuis le portail — mêmes notifications, même journal, même refus si la version a déjà sa réponse. Un lien altéré, périmé, ou qui désigne une version remplacée par une plus récente, renvoie vers l'espace client.

#### Exploitation

- **Service `backup`** : `pg_dump` au format custom et archive des pièces jointes dans un seul `.tar` posé sur le volume `piilot-backups` à `BACKUP_AT` (03:00, Europe/Paris) ; première sauvegarde tout de suite au premier démarrage, et dès que la dernière réussie date de plus de 24 h. Rétention `BACKUP_KEEP_DAILY` / `WEEKLY` / `MONTHLY`. Copie vers un S3 compatible (`BACKUP_S3_*`, signature v4 écrite dans le projet, sans SDK) avec la même rétention. `backup now`, `backup list`, `backup restore [archive]`.
- **Restauration testée en CI** : une base migrée et remplie est sauvegardée par la commande, restaurée dans une base vide, et l'API démarre dessus.

### À savoir pour le déploiement

- Migration 000043, en ajout : `users.booking_url`, table `app_backups`, notification `backup_stale`.
- Nouveau service **`backup`** et volume **`piilot-backups`** dans le `docker-compose.yml` : `docker compose up -d` les crée. Le service lit la base et les fichiers (montés en lecture seule) ; rien à configurer pour les sauvegardes locales, `BACKUP_S3_*` pour les mettre à l'abri hors du serveur.
- L'image embarque désormais `postgresql17-client` (`pg_dump`, `pg_restore`).
- Les liens de réponse sont signés avec une clé dérivée de `JWT_SECRET` : changer ce secret invalide les liens déjà envoyés.
- Les anciennes commandes de sauvegarde à la main du README restent valables, mais le service les remplace.

## [1.0.0] — V1 : le temps de l'équipe · 2026-10-07

Première version majeure. Elle est tournée vers un seul objectif : que l'équipe et le client passent moins de temps dans l'outil pour le même résultat. Chercher d'une touche, créer d'une ligne, agir sans changer d'écran, et laisser Git, le registre des entreprises et la Base Adresse remplir ce qu'on tapait à la main.

### Points forts

- Palette `Cmd+K` : chercher projets, clients, contacts, tâches et tickets, aller partout, créer sans passer par le bon écran.
- Intégration GitHub et GitLab par webhook : une pull request qui nomme `#47` ou `T-123` fait avancer le ticket et la tâche ; une mise en ligne clôt les tickets fusionnés avec un mot au client et atteint le jalon « Mise en ligne ».
- Chrono sur les tâches et les tickets, visible de tous les écrans, qui devient une saisie de temps à l'arrêt.
- La session ne s'expire plus tous les quarts d'heure.

### Nouveautés

#### Admin et Team

- **Palette Cmd+K** (ou `/`, ou le champ Rechercher du panneau) : résultats serveur par famille selon les permissions, navigation vers chaque écran, création de projet, tâche, ticket, client, contact ou interaction.
- **Tâches en une ligne** : ligne d'ajout rapide en tête des tâches d'un projet, Entrée crée et attend la suivante. « demain », « lundi », « 12/10 », « !haute » se lisent dans le libellé. La fenêtre de création assigne à soi par défaut et sait « Créer et ajouter une autre ».
- **Mon travail agit** : case pour terminer, statut cliquable, temps du jour posé d'un clic, sans quitter la page. Les cartes prennent la coque du tableau de bord.
- **Chrono** : « Démarrer » dans le panneau d'une tâche et sur un ticket ; un seul par personne, stocké côté serveur, qui suit d'un poste à l'autre. Basculer ailleurs enregistre le précédent.
- **Feuille de temps** : « Reprendre la semaine précédente » rouvre les lignes projet/tâche de la semaine passée. « 45m » et « 45 min » sont des durées.
- **Filtres mémorisés** par écran et par navigateur : projets, tâches, tickets, clients, contacts, interactions, livrables.
- **Relance des livrables** : un livrable sans réponse du client depuis 72 h est relancé par e-mail, une fois par version.
- **Inviter sur le portail** depuis la ligne d'un contact, fenêtre déjà remplie ; le panneau « Comptes portail » vide le propose aussi.
- **Fiche client et kanban** : « Nouveau projet » (client déjà choisi), « Nouveau contact » (déjà rattaché) ; sur la carte du pipeline, appeler, écrire, noter une interaction, nouveau projet.
- **Adresse autocomplétée** par la Base Adresse Nationale : code postal, ville et pays se remplissent. Création et modification de client, Mon compte.
- **Logo par projet** (SVG, PNG, JPEG, WEBP, GIF), déposé depuis ses paramètres, affiché à côté du nom partout : liste, fiche, raccourcis, Mon travail, fiche client, portail.
- **Kanban par défaut** sur les onglets Tâches et Tickets d'un projet.
- **Jalon atteint tout seul** quand tous ses livrables sont validés ; il se rouvre si un livrable s'ajoute ou retombe, sauf s'il a été atteint à la main.
- **Comptes et rôles** sur le châssis des tâches : recherche et filtres en haut, Inviter au bout de la ligne, onglets, tableau sur toute la largeur. Une recherche sur Invitations et Rôles aussi.
- **Dépôts Git** : *Paramètres > Dépôts Git* affiche l'adresse du webhook et son secret, à copier une fois chez GitHub (organisation ou dépôt) ou GitLab (groupe ou projet, instance auto-hébergée comprise). Chaque projet indique son dépôt. Rien à lier à la main : `#47` ou `ticket-47` nomme le ticket 47, `T-123` ou `task-123` la tâche 123, dans le titre, la branche ou la description d'une pull request. Ouverte : en revue. Fusionnée : ticket prêt à déployer, tâche terminée. Mise en ligne (release, tag, déploiement réussi) : tickets clos avec un mot au client, jalon « Mise en ligne » atteint, journal du client. Les pull requests se lisent sur la fiche du ticket et dans le panneau de la tâche, qui affiche son numéro.

#### Portail client

- « Dernière mise en ligne le … » sur la fiche d'un projet.
- Logo du projet sur la liste et la fiche.

### Corrections

- La session expirait toutes les 15 minutes : le front n'appelait jamais le rafraîchissement. Un 401 rafraîchit maintenant la session, une seule fois à la fois, puis rejoue la requête. Elle dure désormais `REFRESH_TOKEN_TTL` (30 jours).
- Une notification émise sans acteur humain (tâche de fond, intégration Git) violait la base.
- Un message automatique sur un ticket s'affichait « Compte supprimé » : il s'affiche « Piilot ».

### À savoir pour le déploiement

- Migrations 000038 à 000042, toutes en ajout : logo de projet, chrono, relance des livrables, jalon automatique, intégration Git (dépôt par projet, numéro de tâche, secret, pull requests, mises en ligne).
- `DELIVERABLE_REMINDER_AFTER` (72 h par défaut, `0` pour couper) et `GIT_WEBHOOK_SECRET` (facultatif) dans le `docker-compose.yml`.
- L'intégration Git se règle dans *Paramètres > Dépôts Git* ; sans réglage, rien ne change.
- Les critères de sortie listés dans ROADMAP.md pour la V1 (recette, sauvegardes, export RGPD, journal d'audit, tests de bout en bout) restent à traiter : ils suivront en versions mineures.

## [0.9.6] — Projets hébergés · 2026-10-06

Cette version ajoute le statut **Hébergement** : un projet livré que l'agence continue d'héberger, sans échéance ni avancement à suivre.

### Nouveautés

#### Admin et Team

- **Statut Hébergement**, après Livré. Le projet n'affiche plus d'échéance ni d'avancement — ni sur la carte de la liste, ni sur sa fiche, ni sur celle du client — et la page Planning retire ces deux champs. Côté production, il compte comme livré : hors des projets actifs du client, des alertes de budget, de « Mon travail » et du tableau de bord, jamais en retard. Il reste ouvert aux tickets et au temps passé.

#### Portail client

- Un projet hébergé se présente comme un site en ligne, « hébergé par l'agence », avec une invitation à ouvrir un ticket, à la place de la jauge d'avancement.

### À savoir pour le déploiement

- Migration 000037 : le statut et le calcul des projets actifs d'un client. Un retour arrière remet les projets hébergés en « livré ».

## [0.9.5] — Mise à jour sans coupure et clients particuliers · 2026-10-06

Cette version met Piilot à jour sans interruption de service et distingue, à la création d'un client, un particulier d'un professionnel dont le SIRET est vérifié au registre des entreprises.

### Points forts

- Mise à jour sans coupure : la nouvelle version démarre à côté de l'ancienne, et le trafic bascule de l'une à l'autre sans qu'une requête échoue.
- Clients particuliers ou professionnels, avec vérification du SIRET au registre des entreprises.
- Une carte « Nouvelle version » au bas du menu pour installer la mise à jour.

### Nouveautés

#### Admin et Team

- **Client particulier ou professionnel** : deux cartes pour choisir à la création. Pour un professionnel, le SIRET est vérifié au registre des entreprises (API publique de l'État, gratuite) : établissement actif, fermé ou inconnu. Le registre remplit la forme juridique, l'adresse et le numéro de TVA, et la raison sociale saisie y est comparée, avec de quoi reprendre celle du registre d'un clic. Pour un particulier : prénom, nom, e-mail, téléphone et adresse ; la personne devient le contact principal.
- **Fiche client** : raison sociale, forme juridique et SIRET marqué « Vérifié » pour un professionnel ; un particulier n'affiche que ses coordonnées. Un SIRET changé à la modification est revérifié.

#### Admin

- **Carte « Nouvelle version »** au bas du menu latéral, à la place du bouton de l'en-tête : la version disponible, celle installée, et un bouton Installer. Pendant l'installation, elle en suit l'avancement.

#### Toute l'application

- **Mise à jour sans coupure** : une passerelle se place devant l'application et ne s'arrête jamais. Pendant une mise à jour, la nouvelle version démarre à côté de l'ancienne ; la passerelle bascule le trafic dès qu'elle est saine, puis l'ancienne s'arrête après avoir fini ses requêtes. Si la nouvelle version ne démarre pas, l'ancienne n'a jamais cessé de servir. Rien ne dépend de Coolify ni de Traefik.
- **Page de maintenance** : si le serveur ne répond plus pendant plus de quelques secondes, la passerelle sert une page « Mise à jour en cours » qui se recharge d'elle-même, et un onglet ouvert affiche le même écran.

### Améliorations

- Un onglet ouvert avant une mise à jour se recharge de lui-même quand il lui manque un morceau de la nouvelle version, au lieu d'échouer en changeant d'écran.

### Corrections

- Le champ téléphone de « Mon compte » est de nouveau utilisable : le sélecteur d'indicatif occupait toute la ligne.
- La limite de tentatives de connexion par adresse IP valait pour tout le monde derrière un proxy : l'application voyait l'adresse du proxy, et non celle de l'appelant.
- La mise à jour depuis l'interface échouait sur les serveurs Docker récents (stockage d'images containerd) : l'image en cours devenait illisible après le téléchargement de la nouvelle.

### À savoir pour le déploiement

- **Redéployer une fois** (*Redeploy* dans Coolify, ou `git pull && docker compose up -d --remove-orphans`). La pile passe à cinq services : `app` devient la passerelle et garde le domaine configuré, l'application devient `server`. Ce redéploiement coupe brièvement ; les mises à jour suivantes, non. Une mise à jour depuis l'interface sans ce redéploiement fonctionne, mais sans passerelle, donc avec coupure.
- `create-admin` se lance désormais dans le conteneur `server`.
- Nouvelle variable `DRAIN_DELAY` (5 s par défaut) : le temps pendant lequel une instance qui s'arrête sert encore.
- Migration 000036 : type de client, raison sociale, forme juridique et date de vérification du SIRET. Les clients existants deviennent professionnels.
- Les migrations suivent désormais une règle : elles ajoutent sans supprimer ni renommer dans la même version (voir le README).

## [0.9.4] — Agenda et finitions · 2026-10-06

Cette version remet l'agenda sur le tableau de bord, cette fois avec les vraies échéances, et soigne plusieurs écrans du quotidien.

### Nouveautés

#### Admin et Team

- **Agenda du tableau de bord** : le panneau de droite revient. Il montre la semaine du jour choisi avec les jalons et les échéances des projets, et ses propres tâches, filtrables ; un point marque les jours chargés, et chaque entrée mène au projet, à ses jalons ou à la tâche. Il se replie toujours depuis l'en-tête.
- **Client d'un nouveau projet** : une liste déroulante des clients, avec recherche, remplace le champ texte. Un client absent se crée depuis la même liste, marqué « nouveau ».

### Améliorations

- Les chiffres de « Mon travail » prennent la carte du tableau de bord.
- Sans photo de profil, le bas du rail affiche les initiales du compte sur fond orange.

### Corrections

- La fenêtre de création de projet défile : sur un écran de 900 px de haut, le bouton de création restait hors d'atteinte.

## [0.9.3] — Nouvelles versions détectées · 2026-10-06

Cette version fait apparaître une nouvelle version de Piilot le jour même de sa sortie, sur toutes les installations, sans rien configurer côté GitHub.

### Points forts

- Vérification des nouvelles versions tous les quarts d'heure, au lieu de toutes les six heures.
- « Rechercher une mise à jour » dans le menu du compte, pour vérifier sans attendre.
- Une nouvelle version s'annonce dans la cloche des admins.

### Nouveautés

#### Admin

- **Rechercher une mise à jour** (menu du compte, en bas du rail) : la réponse arrive en quelques secondes — « Piilot est à jour », ou « Piilot 0.9.4 est disponible » avec le bouton « Mettre à jour » dans l'en-tête.
- **Annonce dans la cloche** : chaque admin est prévenu d'une nouvelle version, une seule fois.
- **Bouton de l'en-tête** : il apparaît dans les deux minutes qui suivent la détection d'une version.

### Technique

- Chaque instance interroge GitHub elle-même, en requête conditionnelle : quand rien n'a changé, GitHub répond 304, ce qui ne compte pas dans sa limite d'appels. Aucun webhook à configurer, donc valable pour toute installation auto-hébergée.
- `UPDATE_CHECK_INTERVAL` règle l'intervalle (15 minutes par défaut, 5 au minimum) ; `UPDATE_CHECK=false` coupe toujours tout appel.
- `POST /api/v1/admin/system/update/check` : la vérification part de la tâche de fond, dans les quinze secondes, jamais pendant la requête.
- Migration `000035` : empreinte de la dernière réponse, demande de vérification, dernière version annoncée.
- Les instances en 0.9.2 ou avant vérifient encore toutes les six heures : un Redeploy les met sur ce nouveau rythme.

## [0.9.2] — Un domaine par rôle · 2026-10-06

Cette version corrige le passage d'un domaine à l'autre en multi-domaines : un administrateur fait désormais tout son travail sur le domaine d'administration, sans jamais en changer.

### Corrections

- **Back-office sur le domaine du rôle** : le domaine d'administration sert tout le back-office — Mon travail, projets, tâches, CRM, temps — en plus du tableau de bord de l'agence et des paramètres. Un administrateur y navigue sans changer de domaine ni recharger la page ; l'équipe garde le sien, sans les écrans d'administration.
- **Ramené sur son domaine** : un administrateur qui ouvre une adresse du domaine de l'équipe arrive sur la même page du domaine d'administration, et inversement pour l'équipe.
- **Après la connexion**, un administrateur va directement sur le domaine d'administration.
- **E-mails de tickets** : le lien envoyé à un administrateur pointe vers le domaine d'administration.

## [0.9.1] — Un domaine par espace · 2026-10-06

Cette version permet de donner à chaque espace de Piilot son propre domaine — connexion, équipe, administration, portail client — et rend l'ajout d'une interaction CRM plus évident.

### Points forts

- Un domaine par espace, au choix : `auth`, `team`, `admin` et `client`, avec une seule connexion pour tous.
- Ajout d'une interaction depuis un bouton dédié, en deux temps : le client, puis ce qui s'est dit.

### Nouveautés

#### Tous les espaces

- **Un domaine par espace** (facultatif) : avec `AUTH_URL`, `TEAM_URL`, `ADMIN_URL` et `CLIENT_URL`, la connexion, le travail de l'équipe, l'administration et le portail ont chacun leur domaine. Une adresse ouverte sur le mauvais domaine est renvoyée vers le bon, et les e-mails pointent vers le domaine de leur espace. Sans ces variables, tout reste sur un seul domaine.

#### Admin et Team

- **Ajouter une interaction** (CRM › Interactions) : un bouton à droite, séparé des filtres, ouvre une fenêtre qui demande d'abord le client, cherché par son nom, puis affiche le formulaire seul. Sa hauteur s'anime d'une étape à l'autre.
- **Administration réservée aux administrateurs** en multi-domaines : l'équipe arrive sur « Mon travail » et ne voit plus les paramètres ; les référentiels (services, modèles de projet) se modifient depuis l'administration.

### Technique

- Les quatre domaines partagent un domaine parent, sur lequel se pose le cookie de session : `COOKIE_DOMAIN` s'en déduit. L'API refuse au démarrage une configuration incomplète, sans parent commun ou en double.
- Le serveur écrit les domaines dans une balise meta d'`index.html` ; le front s'en sert pour changer de domaine quand une navigation quitte l'espace courant.
- Avec Coolify : renseigner les quatre variables et lister les quatre domaines sur le service `app` (voir le README).

## [0.9.0] — Portail client : tickets · 2026-10-03

Cette version fait passer le support client par Piilot plutôt que par la boîte mail : le client dépose sa demande dans son portail, suit la conversation avec l'agence, et chacun est prévenu par e-mail de ce que l'autre écrit.

### Points forts

- Nouvelle demande depuis le portail : projet, nature, description, priorité, captures d'écran.
- Une conversation par demande, comme une messagerie, avec les changements de statut.
- E-mails dans les deux sens : nouvelle demande et réponse du client pour l'agence, réponse et statut pour le client.
- Les notes internes de l'équipe ne sortent jamais du back-office.

### Nouveautés

#### Client

- **Support** : les demandes en cours et les demandes résolues ou fermées, chacune avec son statut et sa dernière mise à jour.
- **Nouvelle demande** : le projet concerné, la nature (un problème, une évolution, une question), un titre, une description guidée, la priorité (basse, normale ou haute) et jusqu'à dix pièces jointes.
- **Conversation** : les messages de l'agence et du client en fil, les changements de statut en mots simples (reçue, en cours de traitement, prête à être mise en ligne, résolue, fermée), la réponse et l'ajout de fichiers depuis la même page.
- **E-mails** : une réponse publique de l'agence ou un changement de statut part par e-mail à la personne qui a ouvert la demande, avec le lien direct.

#### Admin et Team

- **Demandes du portail** : un ticket ouvert par un client porte la pastille « Visible du client », montre ses pièces jointes, et le rédacteur rappelle si une réponse part chez le client.
- **E-mails** : une nouvelle demande ou une réponse du client part par e-mail à la personne qui traite le ticket, ou aux administrateurs tant que personne ne l'a pris. Les notifications dans l'application suivent comme pour les autres tickets.

### Technique

- Routes `/api/v1/client/tickets*` réservées au rôle `client`, isolées par le client de l'appelant. La requête des messages écarte elle-même les notes internes ; seuls les changements de statut sont exposés, en regroupant les étapes internes.
- Les urgences et criticités se décident côté agence : le portail n'accepte que les priorités basse, normale et haute.
- Migration `000034` : `tickets.client_visible` (les tickets déjà ouverts par un compte client le deviennent), `attachments.ticket_id`.
- Tests d'isolation dans la suite d'intégration : notes internes absentes du fil et des e-mails, tickets internes et tickets d'un autre client introuvables, pièces jointes protégées.

## [0.8.0] — Portail client : suivi · 2026-10-03

Cette version ouvre le portail aux clients de l'agence : ils suivent leurs projets, consultent les documents partagés et valident un livrable — ou disent ce qui doit changer — sans e-mail ni appel, y compris depuis leur téléphone.

### Points forts

- Mes projets : avancement, prochaine étape et livrables à valider, d'un coup d'œil.
- Validation des livrables dans le portail, avec retours écrits et historique des versions.
- Documents partagés fichier par fichier : un fichier de projet reste interne par défaut.
- Une API du portail isolée par client dans chaque requête SQL, sous tests d'isolation.

### Nouveautés

#### Client

- **Mes projets** : chaque projet avec son statut, son avancement, sa prochaine étape et sa dernière activité. Un bandeau en tête rassemble les livrables qui attendent une réponse.
- **Projet** : les livrables à valider d'abord, puis les étapes du projet, les autres livrables et les documents partagés à télécharger.
- **Livrable** : ouvrir la version, la valider d'un geste ou demander des retours en écrivant ce qui doit changer. Les versions précédentes restent lisibles, avec leurs réponses.
- **E-mail à chaque version** : un nouveau livrable ou une nouvelle version à valider part par e-mail, avec le lien direct vers la page.
- **Nouvelle présentation du portail**, pensée pour le téléphone : une barre en haut et deux entrées, Mes projets et Support.

#### Admin et Team

- **Partager un fichier avec le client** : sur la fiche projet, chaque fichier porte une pastille « Interne » ou « Partagé », qui se bascule d'un clic.
- La réponse du client notifie l'équipe du projet (déjà en place depuis la 0.6.0) et s'inscrit au journal du client quand il valide.

### Corrections

- Une seconde réponse sur une version déjà tranchée était acceptée en silence et notifiait l'équipe une nouvelle fois : elle est maintenant refusée.

### Technique

- API `/api/v1/client/*`, réservée au rôle `client` : chaque requête part du compte de l'appelant et de son client. Un identifiant d'un autre client rend 404, comme un identifiant inconnu ; un brouillon et un fichier interne ne sortent jamais.
- Tests d'isolation dans la suite d'intégration (exécutée par la CI) et tests de garde sur les routes : un compte interne n'entre pas dans le portail, un compte client n'entre pas dans le back-office.
- Migration `000033` : colonne `attachments.shared_with_client`, index des projets par client pour le portail.

## [0.7.0] — Projets et CRM avancés · 2026-10-02

Cette version donne aux projets leurs étapes et à la relation client sa mémoire : des jalons reliés aux livrables, un planning qui les montre, des modèles pour démarrer un projet en un geste, et un journal par client qui se remplit en partie tout seul.

### Points forts

- Jalons : les étapes datées d'un projet, avec les livrables qui les tiennent.
- Planning : un calendrier du mois avec les jalons, les échéances et ses tâches.
- Modèles de projet : jalons, tâches et services posés dès la création.
- Journal client : notes, appels, rendez-vous et e-mails, plus les événements automatiques.

### Nouveautés

#### Admin et Team

- **Jalons** (onglet du projet) : une frise des étapes, chacune avec son échéance, sa description et ses livrables. Le nombre de livrables validés se lit sur chaque jalon ; on le coche quand il est atteint, il passe « en retard » quand son échéance est dépassée. Un livrable se rattache à un jalon à son dépôt ou depuis la frise, et la liste des livrables affiche son jalon.
- **Planning** : le mois en calendrier, avec les jalons, les échéances des projets et ses propres tâches. Bascule entre ses projets et toute l'agence (l'équipe démarre sur ses projets). Chaque entrée mène au projet, à ses jalons ou à la tâche.
- **Modèles de projet** (Paramètres) : un nom, des services, des jalons et des tâches dont les échéances se comptent en jours depuis le début du projet. Tout s'édite sur une page et s'enregistre d'un bloc.
- **Partir d'un modèle** : à la création d'un projet, le modèle choisi lui donne ses jalons, ses tâches et ses services.
- **Journal client** (fiche client et écran Interactions) : notes, appels, rendez-vous et e-mails saisis à la main, datés après coup si besoin ; projet créé, livrable validé et ticket ouvert s'y inscrivent seuls. Filtres par client et par source, chargement des entrées plus anciennes.

### Technique

- Migration `000032` : tables `milestones`, `project_templates` (et leurs jalons, tâches et services), `client_interactions`, colonne `deliverables.milestone_id`. Les compteurs de livrables des jalons sont tenus par déclencheur.
- Les événements du journal s'écrivent dans la transaction du geste qui les provoque.
- Planning borné à 62 jours par requête, en une seule requête SQL.
- Nouveaux endpoints : jalons, `PUT /deliverables/:id/milestone`, `GET /planning`, modèles de projet, interactions CRM.

## [0.6.0] — Espace team · 2026-10-02

Cette version donne à l'équipe un espace à elle : une page qui dit par quoi commencer la journée, une feuille de temps à la semaine, un menu débarrassé des outils de direction, et des notifications qui suivent aussi les tickets et les livrables.

### Points forts

- « Mon travail » : tâches en retard, tickets confiés, livrables à reprendre et projets en cours, sur une seule page.
- Feuille de temps à la semaine, qu'on remplit d'une case à l'autre.
- Le menu ne montre que ce que les droits du compte permettent.
- Notifications pour les tickets (confié, réponse, statut) et les livrables (validation, retours).

### Nouveautés

#### Team

- **Mon travail** : l'accueil de l'équipe. Les tâches assignées, les retards d'abord ; les tickets ouverts confiés, les plus urgents d'abord ; les livrables à déposer ou à reprendre après des retours, avec l'extrait du retour ; les projets en cours avec leur avancement et leur échéance ; le temps saisi depuis lundi.
- **Feuille de la semaine** (Suivi du temps) : une grille projet et tâche par jour. Une case vide ou à une seule saisie se modifie sur place (90, 1h30 ou 1,5, puis Entrée ou Tab) ; la vider retire la saisie. Une case qui en regroupe plusieurs mène à sa journée. « Ajouter une ligne » ouvre un projet qui n'a encore rien cette semaine.
- **Menu selon les droits** : les entrées, onglets et filtres qu'un compte ne peut pas ouvrir disparaissent, et une adresse saisie à la main ramène vers un écran permis. Un membre de l'équipe arrive sur « Mon travail » plutôt que sur le tableau de bord.

#### Tous les espaces internes

- **Notifications des tickets** : ticket ouvert ou confié, réponse, changement de statut. Elles mènent à la fiche du ticket.
- **Notifications des livrables** : validation ou retours du client, pour l'équipe du projet et la personne qui a déposé la version. Elles mènent aux livrables du projet.

#### Admin

- **Rôles** : un groupe « Pilotage » avec le tableau de bord de l'agence et les budgets ; le pipeline commercial rejoint le CRM.

### Améliorations

- Les notifications des tâches arrivent de nouveau en temps réel : leur diffusion n'était jamais branchée.
- La saisie du temps suit enfin la permission « Saisir du temps passé », que l'écran des rôles proposait sans effet.

### Technique

- Trois permissions : `dashboard.read`, `budgets.read`, `pipeline.read`, accordées au rôle `admin`. `time.read` devient la lecture des rapports de toute l'équipe. Le rôle `team` perd `time.read` et `roles.read` à la migration.
- Sans `budgets.read`, l'API retire les heures vendues et l'état du budget des projets, ignore le filtre et le tri sur le budget, et refuse de fixer des heures vendues.
- `GET /api/v1/admin/me/work` : la page « Mon travail » en un appel, cinq requêtes bornées.
- Les notifications portent désormais `ticket_id` et `deliverable_id`.

## [0.5.0] — Gestion des comptes · 2026-10-02

Cette version met fin à la création des comptes en ligne de commande : les administrateurs invitent, gèrent et désactivent les comptes depuis Piilot, et règlent ce que chaque rôle permet. Chacun peut aussi retrouver l'accès à son compte après un mot de passe oublié.

### Points forts

- Invitation par e-mail : la personne choisit son mot de passe et arrive connectée dans son espace.
- Mot de passe oublié, avec un lien à usage unique valable une heure.
- Écran des rôles : les permissions de chaque rôle se règlent en quelques cases.
- Un compte désactivé ou un rôle modifié prend effet immédiatement, sans attendre la reconnexion.

### Nouveautés

#### Admin

- **Comptes et rôles** (Paramètres) : la liste des comptes de l'agence et du portail, avec leur rôle, leur client et leur dernière connexion, filtrable par rôle et par état.
- **Inviter** : une adresse, un rôle (administrateur, équipe ou client, avec son client) et, si l'on veut, un nom. Le lien d'invitation, valable sept jours, part par e-mail et s'affiche aussi pour être copié.
- **Invitations** : les invitations en attente ou expirées, à renvoyer avec un nouveau lien ou à annuler.
- **Gérer un compte** : passer administrateur ou en équipe, désactiver (le compte est déconnecté de tous ses appareils et ne peut plus se connecter), réactiver, ou créer un lien de réinitialisation du mot de passe.
- **Rôles** : la grille des permissions par rôle. Le rôle administrateur garde tout ; gérer les comptes, les rôles et les mises à jour reste réservé aux administrateurs ; le portail ne reçoit que les permissions du portail.

#### Tous les espaces

- **Activation du compte** : la page de l'invitation dit qui invite et pour quel rôle, puis demande le nom et un mot de passe de douze caractères au moins, avec une jauge pendant la saisie.
- **Mot de passe oublié** : depuis la page de connexion, avec l'adresse déjà saisie. Le changement de mot de passe ferme toutes les sessions du compte et ramène à la connexion, adresse pré-remplie.
- **Compte désactivé** : la connexion l'explique au lieu de répondre « identifiants incorrects ».

### Améliorations

- Les libellés des permissions et du rôle « Équipe » prennent leurs accents.

### Technique

- E-mails par n'importe quel serveur SMTP (`SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM`, `SMTP_SECURITY`), via une file d'attente en base et une tâche de fond, avec de nouvelles tentatives espacées. Les corps des e-mails sont effacés une fois partis : aucun lien valable ne reste en base.
- Jetons d'invitation et de réinitialisation à usage unique, stockés hachés. Pages publiques bornées par adresse IP ; « mot de passe oublié » répond de la même façon que l'adresse existe ou non, et plafonne les demandes par compte.
- La garde relit à chaque requête l'état et le rôle du compte en base : une désactivation ou un changement de rôle s'applique à la requête suivante.
- Mailpit dans `docker-compose.dev.yml` pour lire les e-mails en développement.
- Routes `/api/v1/admin/accounts`, `/api/v1/admin/roles` et, sans session, `/api/v1/auth/invitations/{token}` et `/api/v1/auth/password/…`.

### À savoir pour le déploiement

- Migration `000030_accounts`, appliquée au démarrage : désactivation des comptes, invitations, liens de réinitialisation et file d'envoi des e-mails.
- Pour envoyer les e-mails, renseigner `SMTP_HOST` et `SMTP_FROM` (et les identifiants du fournisseur). Sans eux, tout fonctionne, mais les liens se transmettent à la main depuis l'écran des comptes.
- `PUBLIC_BASE_URL` doit être l'adresse publique de l'application : c'est elle qui figure dans les liens des e-mails.

## [0.4.2] — Mise à jour depuis l'interface · 2026-10-02

Cette version permet aux administrateurs de mettre Piilot à jour depuis l'application, sans passer par le serveur ni par un outil de déploiement. Elle change aussi la façon d'installer Piilot : l'image publiée est désormais tirée telle quelle au lieu d'être reconstruite sur le serveur.

### Points forts

- Bouton **Mettre à jour** pour les administrateurs, dès qu'une nouvelle version est publiée.
- Mise à jour en une à deux minutes, avec retour automatique à la version précédente si la nouvelle ne démarre pas.
- Bandeau proposant à tous de recharger la page quand une nouvelle version est en ligne.

### Nouveautés

#### Admin

- **Mise à jour depuis l'interface** : quand une version plus récente existe, un bouton apparaît dans l'en-tête. Il présente les notes de version et les précautions à prendre, puis lance la mise à jour après confirmation. Son avancement s'affiche étape par étape. Réservé à la nouvelle permission `system.update`, accordée au seul rôle admin.

#### Tous les espaces

- **Nouvelle version en ligne** : un onglet resté ouvert pendant un déploiement affiche un bandeau qui propose de recharger la page. Il évite aussi les écrans qui ne se chargent plus après un déploiement.

### Technique

- Nouveau service **`updater`** dans `docker-compose.yml`, le seul conteneur à recevoir le socket Docker. Il n'ouvre aucun port et ne reçoit ses ordres que par la base : il tire la nouvelle image, recrée le conteneur de l'application à l'identique et revient à l'ancien si le nouveau ne répond pas à sa sonde de santé. Il ne dépend d'aucun outil de déploiement.
- `docker-compose.yml` tire l'image `ghcr.io/plugiit/piilot-app` (`PIILOT_TAG`, `latest` par défaut) au lieu de la construire ; `docker-compose.build.yml` construit depuis les sources.
- Vérification des nouvelles versions auprès des releases GitHub, toutes les 6 heures, en tâche de fond (`UPDATE_CHECK`, actif par défaut).
- Routes `GET` et `POST /api/v1/admin/system/update`.

### À savoir pour le déploiement

- Migration `000029_app_updates`, appliquée au démarrage : crée les tables de suivi des versions et des mises à jour, et la permission `system.update`.
- **Redéployer une fois** avec le nouveau `docker-compose.yml` : il ajoute le service `updater`, qui monte `/var/run/docker.sock`, et tire l'image au lieu de la construire. Les mises à jour suivantes pourront passer par le bouton.
- Nouvelles variables facultatives : `PIILOT_TAG` (`latest` par défaut ; une version figée désactive la mise à jour depuis l'interface) et `UPDATE_CHECK` (`true` par défaut).
- **Faire une sauvegarde avant chaque mise à jour** : le retour automatique remet l'ancienne version de l'application, pas l'ancien schéma de la base.

## [0.4.1] — Image arm64 · 2026-10-02

Cette version publie l'image Docker de Piilot pour les processeurs ARM, en plus des processeurs x86. Elle s'adresse à ceux qui hébergent Piilot sur un serveur ARM ou le font tourner sur un Mac Apple Silicon. L'application elle-même ne change pas.

### Technique

- L'image `ghcr.io/plugiit/piilot-app` est publiée pour `linux/amd64` et `linux/arm64`. Docker choisit seul la bonne architecture au téléchargement.
- Le front, la compilation et les tests ne tournent qu'une fois par build, sur la machine de build ; Go compile directement pour chaque architecture. Seule l'image finale est construite par émulation, ce qui garde un temps de build proche de celui d'une seule architecture.
- La CI construit désormais les deux architectures, pour qu'une image arm64 cassée se voie avant la release.

### À savoir pour le déploiement

- Aucune migration, aucune nouvelle variable d'environnement.

## [0.4.0] — Temps et budgets · 2026-10-02

Cette version termine le pilotage du temps : chaque projet affiche où il en est de son budget, et le tableau de bord ne montre plus que des données réelles. Elle s'adresse aux administrateurs qui suivent la rentabilité des projets et la charge de l'équipe. C'est aussi la première version publiée sous licence libre.

### Points forts

- Budget de chaque projet : heures consommées sur heures vendues, avec une alerte à 80 % et au-delà de 100 %.
- Liste des projets filtrable et triable par budget, pour retrouver d'un coup ceux qui dérivent.
- Tableau de bord entièrement réel : activité de l'année, charge par projet, temps de l'équipe du jour et de la semaine.
- Piilot est distribué sous licence AGPL-3.0, et son image Docker est publiée sur GitHub.

### Nouveautés

#### Admin

- **Budget sur la carte projet** : heures consommées sur heures vendues, à côté de l'échéance. La mention passe en orange « À surveiller » à partir de 80 % du budget consommé, et en rouge « Hors budget » au-delà. Les projets internes et ceux sans heures vendues n'ont pas d'alerte.
- **Budget sur la fiche projet** : une barre sous l'avancement, avec les heures restantes ou dépassées. Un projet sans heures vendues propose un lien vers la page où les saisir.
- **Filtre « Budget »** dans la liste des projets (« À surveiller », « Hors budget ») et tri par part du budget consommée.
- **Charge par projet** (tableau de bord) : les huit projets en cours les plus avancés dans leur budget, avec la part consommée et le dépassement, et le nombre de projets hors budget ou à surveiller. Un clic sur une barre ouvre le projet.
- **Équipe aujourd'hui** (tableau de bord) : pour chaque membre, le temps saisi dans la journée et depuis lundi, la part facturable du jour et le dernier projet sur lequel il a pointé.
- **Activité par jour** (tableau de bord) : une case par jour de l'année, selon le nombre de tâches terminées, de tickets ouverts et de versions de livrables déposées.

### Améliorations

- La page Budget d'un projet recalcule l'alerte pendant la saisie des heures vendues, avec le même seuil que le reste de l'application.
- L'agenda du tableau de bord, qui n'affichait que des événements d'exemple, est retiré. Il reviendra avec le planning.
- **Glisser-déposer animé** dans les kanbans des tâches et le pipeline CRM : la colonne survolée s'allonge pour faire place à la carte, et les cartes voisines glissent au lieu de sauter.
- Chaque colonne de kanban affiche son total réel, et indique quand elle n'est pas affichée en entier (« 50 affichées sur 538, les plus récentes »).

### Corrections

- L'écran **Tâches** n'affichait que des tâches terminées dès que l'agence dépassait 300 tâches : les colonnes « À faire », « En cours » et « En revue » restaient vides, et une carte qu'on y déposait disparaissait. Chaque colonne du kanban est désormais plafonnée séparément (50 cartes, les terminées les plus récentes d'abord), et la vue liste est paginée.

### Technique

- Licence AGPL-3.0, guide de contribution, politique de sécurité et modèles d'issue et de pull request.
- Chaque version publie l'image sur `ghcr.io/plugiit/piilot-app`, avec les tags `X.Y.Z`, `X.Y` et `latest`.
- L'activité quotidienne est précalculée par déclencheur dans une table dédiée : le tableau de bord la lit sans rien recompter.
- `GET /api/v1/admin/tasks` est paginé (`page`, `page_size`) ; nouvelle route `GET /api/v1/admin/tasks/board` pour le kanban de l'écran Tâches. Le tableau d'un projet (`GET /api/v1/admin/projects/{id}/tasks`) renvoie le total de chaque colonne à la place de `total` et `limit`, avec 100 cartes au plus par colonne.
- Paramètre `budget` (`warning`, `over`) sur `GET /api/v1/admin/projects`, champ `budget_state` sur les projets, et nouveaux blocs dans `GET /api/v1/admin/dashboard`.
- Nom technique aligné sur Piilot : cookies de session, émetteur des jetons et base de développement.

### À savoir pour le déploiement

- Migration `000028_daily_activity`, appliquée au démarrage : crée la table d'activité quotidienne et la remplit à partir des tâches terminées, des tickets et des versions de livrables existants.
- Les cookies de session changent de nom : **tout le monde est déconnecté une fois** après la mise à jour.
- Aucune nouvelle variable d'environnement.

## [0.3.2] — Rapports de temps · 2026-09-19

Cette version ouvre l'écran des rapports de temps : le temps de toute l'équipe sur une période, réparti entre facturable et non facturable, filtrable et exportable. Elle s'adresse aux administrateurs qui bouclent le mois ou suivent la charge d'un projet.

### Points forts

- Rapport sur une période au choix, avec des raccourcis (semaine, mois, trimestre, année, 12 derniers mois) ou une plage libre d'un an au plus.
- Répartition du temps par projet, personne, service ou client ; un clic sur une ligne filtre tout l'écran.
- Export CSV prêt pour Excel.

### Nouveautés

#### Admin

- **Rapports de temps** (Suivi du temps → Rapports) : filtres par projet, personne, service, client et facturation, combinables. L'état de l'écran est conservé dans l'adresse : un rapport se partage par son lien.
- **Chiffres clés** : temps saisi et nombre de saisies, temps facturable et non facturable avec leur part du total, nombre de personnes et de projets concernés.
- **Évolution** : barres empilées facturable / non facturable, par jour, semaine ou mois selon la longueur de la période. Les jours sans saisie restent visibles.
- **Répartition** : tableau par projet (avec son client), personne, service ou client, trié du plus gros poste au plus petit.
- **Détail des saisies** : date, personne, projet et client, tâche, service, note et durée, avec la mention « Interne » pour les projets internes.
- **Export CSV** des saisies filtrées : séparateur point-virgule, accents conservés, durées en heures décimales à la virgule.

### Technique

- Trois routes sous `/api/v1/admin/time-reports` (rapport, détail, export), protégées par la permission `time.read`. Le rôle `team` la possède également.
- Les cellules du CSV qui commencent par `=`, `+`, `-` ou `@` sont écrites comme du texte, pour qu'un tableur ne les exécute pas comme des formules.
- Les totaux du rapport sont calculés à la lecture, sur une période bornée à un an : des filtres choisis à la volée ne peuvent pas être précalculés.

### À savoir pour le déploiement

- Aucune migration, aucune nouvelle variable d'environnement.

## [0.3.1] — Temps facturable · 2026-09-19

Cette version distingue le temps facturable du temps interne, et le tableau de bord affiche désormais la répartition réelle des heures. Elle corrige aussi le logo de la page de connexion et simplifie la création du premier compte.

### Nouveautés

#### Admin

- **Projet interne** : une case dans les paramètres d'un projet le marque comme interne (site de l'agence, outils, formation). Le temps saisi dessus est non facturable, y compris celui déjà saisi : changer le statut d'un projet reclasse tout son temps.
- **Temps facturable** : le bloc du tableau de bord affiche les heures facturables (projets clients), non facturables (projets internes) et restantes sur les heures vendues. Il se met à jour après chaque saisie de temps et chaque changement de statut d'un projet. Le montant en euros, jusqu'ici fictif, est retiré : Piilot ne connaît pas encore de taux horaire.

### Corrections

- La page de connexion affichait un logo générique au-dessus du formulaire, et l'onglet du navigateur un « P » qui n'était pas celui de l'agence. Les deux reprennent le logo Plugiit.

### Technique

- Commande `create-admin` dans l'image : crée un compte administrateur en posant les questions, mot de passe masqué et confirmé. La commande `seed` reste disponible pour les scripts et les autres rôles.
- Roadmap réorganisée par fonctionnalités, avec le détail des versions déjà livrées.

### À savoir pour le déploiement

- La migration `000027_project_internal` s'applique au démarrage : elle ajoute l'indicateur « projet interne », désactivé pour tous les projets existants. Tout le temps déjà saisi reste donc facturable jusqu'à ce qu'un projet soit coché.
- Premier compte : `create-admin` depuis le terminal du conteneur `app` (voir le README).

## [0.3.0] — Back-office PM et CRM · 2026-09-19

Première version publiée de Piilot. Elle regroupe les jalons internes 0.1 (socle) et 0.2 (gestion de projet), et livre le back-office de l'agence : gestion de projet (PM) et relation client (CRM). L'espace Admin couvre les projets, les tâches, les tickets, les livrables et la saisie du temps, ainsi que le suivi des clients et des contacts. Tous les comptes disposent de la connexion sécurisée et de leur page de compte.

### Points forts

- Projets et tâches en un seul endroit : liste filtrable, fiche projet, kanban avec glisser-déposer et panneau de détail de la tâche.
- CRM avec un pipeline commercial en kanban, les contacts et le contact principal de chaque client.
- Tickets d'anomalie, d'évolution et d'assistance, avec un numéro unique, un fil de messages et un historique des changements.
- Livrables versionnés, avec la décision (validé ou retours) et son commentaire enregistrés à chaque version.
- Saisie du temps par projet, tâche et service, qui alimente les heures consommées des projets.

### Nouveautés

#### Admin

- **Tableau de bord** : nombre de projets, de clients, heures vendues et avancement des tâches par service, calculés sur les données réelles.
- **Liste des projets** : filtres, tri et mise en favori personnelle. Chaque projet porte une description, une priorité et une échéance.
- **Fiche projet** : onglets Vue d'ensemble et Tâches, équipe du projet, pièces jointes et tickets du projet. Trois liens de travail sont nommés : maquette Figma, production et préproduction.
- **Paramètres du projet** : écrans dédiés pour modifier les informations, les liens et l'équipe.
- **Tâches** : vue kanban avec glisser-déposer, vue en liste et écran regroupant toutes les tâches. Chaque tâche a une priorité et un ou plusieurs services.
- **Panneau de tâche** : sous-tâches, commentaires, pièces jointes et affectations, sans quitter le tableau. Les cartes du kanban affichent les compteurs de sous-tâches, de commentaires et de pièces jointes.
- **Notifications en temps réel** : vous êtes prévenu quand une tâche est créée, change de statut ou d'échéance, vous est affectée ou retirée, ou reçoit un commentaire. C'est aussi le cas à la création d'un projet. Les notifications se marquent comme lues une par une ou toutes ensemble.
- **Clients** : liste et fiche client avec site, téléphone, adresse, SIRET, numéro de TVA, chargé de compte et nombre de projets actifs.
- **Pipeline commercial** : les clients sont rangés en kanban par étape (lead, devis, actif, veille, perdu) et changent d'étape par glisser-déposer. L'ancienneté dans l'étape permet de repérer les dossiers qui stagnent.
- **Contacts** : liste des contacts avec fonction, e-mail et téléphone. Un contact peut exister avant d'être rattaché à un client. Chaque client désigne son contact principal.
- **Tickets** : création, statut du backlog jusqu'au déploiement, priorité et affectation. L'écran « Mes tickets » existe en liste et en tableau.
- **Fil d'un ticket** : messages et notes internes, qui ne sont jamais destinées au client. Un journal date chaque changement de statut, de priorité, de type, d'affectation ou de sujet.
- **Livrables** : suivi par projet avec des versions successives, sous forme de fichier ou de lien. Chaque version reçoit une décision, validée ou à reprendre, avec son commentaire. La validation par le client lui-même arrivera avec le portail.
- **Saisie du temps** : pointage par jour, en minutes, sur un projet, avec la tâche, le service et une note facultatifs. Les heures consommées du projet se mettent à jour automatiquement.
- **Services** : référentiel des prestations de l'agence, avec une couleur. Un projet ou une tâche peut relever de plusieurs services.
- **Applications du rail** : les outils affichés dans la barre latérale se gèrent depuis les paramètres, sans redéploiement. Le logo est récupéré automatiquement depuis l'adresse de l'outil, ou déposé à la main.
- **Navigation** : barre latérale organisée par module, fil d'Ariane et affichage adapté au mobile avec un menu en tiroir.

#### Tous les espaces

- **Connexion** : connexion, déconnexion et session prolongée automatiquement.
- **Compte** : modification du profil (nom, sexe, téléphone, adresse postale), de la photo et du mot de passe.

### Technique

- Authentification par jetons en cookie httpOnly avec rotation. La réutilisation d'un jeton déjà utilisé révoque toutes les sessions qui en dérivent.
- Mots de passe hachés avec bcrypt (coût 12). Les jetons de session sont stockés hachés.
- Rôles et permissions en base, relus à chaque requête : le retrait d'un droit prend effet immédiatement.
- Limitation des tentatives de connexion à 30 par IP et 5 par compte sur 15 minutes. Elle s'appuie sur Redis ; si Redis ne répond pas, les connexions sont acceptées et l'incident est journalisé.
- Purge quotidienne des jetons de session expirés depuis plus de 7 jours.
- Spécification OpenAPI publiée sur `/openapi.json`. Un test vérifie qu'elle correspond aux routes montées.
- Sondes `/health/live` et `/health/ready`.
- Image Docker unique : l'API sert aussi l'interface, sur la même origine.
- Pièces jointes, avatars et logos stockés sur disque local.
- Intégration continue GitHub Actions (lint, types, tests, tests d'intégration contre Postgres et Redis) et workflow de release.

### À savoir pour le déploiement

- Les migrations `000001` à `000026` s'appliquent au démarrage (`RUN_MIGRATIONS=true` par défaut) :
  - `000001_init` à `000003` : comptes, sessions, rôles et permissions. Le rôle `admin` reçoit 17 permissions, `team` 15 et `client` 5.
  - `000004_pm` à `000008` : clients, projets, tâches, pièces jointes, favoris et liens de projet.
  - `000009` à `000010` : champs du profil utilisateur et notifications.
  - `000011` à `000015` : comptes du portail rattachés à un client, contacts, pipeline commercial et date d'entrée dans l'étape.
  - `000016` à `000019` : tickets, avec leurs messages et leur journal.
  - `000020` à `000023` : livrables, services et rattachement de plusieurs services aux projets et aux tâches.
  - `000024` à `000025` : applications du rail et récupération automatique des favicons.
  - `000026` : saisie du temps.
- Les migrations reprennent aussi des données existantes :
  - les interlocuteurs déjà saisis sur les clients deviennent des contacts ;
  - les clients qui ont un projet passent à l'étape « actif » ;
  - quatre applications sont créées dans le rail : Google Drive, Coolify, Uptime Kuma et Proxmox.
- Prérequis Postgres :
  - Postgres 15 minimum ;
  - droits suffisants pour créer les extensions `citext`, `pg_trgm` et `uuid-ossp`.
- Variables obligatoires :
  - `DATABASE_URL` ;
  - `JWT_SECRET`, d'au moins 32 caractères.
- Variables facultatives, avec leur valeur par défaut :
  - `APP_ENV` (`production` dans l'image ; `development` ou `staging` sinon) ;
  - `REDIS_URL` ;
  - `PUBLIC_BASE_URL` ;
  - `COOKIE_DOMAIN` ;
  - `ADMIN_ORIGINS` ;
  - `ACCESS_TOKEN_TTL` (15 min) ;
  - `REFRESH_TOKEN_TTL` (30 jours) ;
  - `FILES_DIR` (`./data/files`) ;
  - `MAX_UPLOAD_MIB` (25) ;
  - `STATIC_DIR` ;
  - `RUN_MIGRATIONS`.
- Le répertoire `FILES_DIR` contient les fichiers déposés : il doit être conservé d'un déploiement à l'autre.
- Hors Coolify, copier `.env.example` en `.env`, remplacer les valeurs `A_GENERER`, puis utiliser `docker-compose.selfhost.yml`.
- Action manuelle : créer le premier compte administrateur avec la commande `seed`.

