# RGPD : export et effacement

Piilot permet à un administrateur (permission `rgpd.manage`, réservée au rôle admin et non attribuable à un autre rôle : une demande d'effacement désactive le compte visé) d'exporter les données d'une personne ou d'un client, et d'en demander l'effacement. Ce document dit ce qui est effacé, ce qui est conservé et pourquoi, les durées, et ce qu'il faut faire après une restauration de sauvegarde.

## Deux sujets, deux effacements

| Sujet | Ce qui se passe | Pourquoi |
|---|---|---|
| **Un compte** (équipe ou portail) | **Anonymisation** : la ligne reste, tout ce qui identifie la personne part | Le temps saisi (`time_entries`) est une donnée de gestion de projet et de facturation ; le supprimer fausserait les rapports et les budgets des projets. La suppression de la ligne le supprimerait par cascade |
| **Un client** | **Suppression complète** : tout ce qui se rattache au client est supprimé, puis le client | Un client qui demande l'effacement de ses données les retire toutes. Proposez-lui d'abord l'export (archive zip) |

## Déroulé

1. **Demande** (`POST /api/v1/admin/rgpd/erasures`). L'effacement est planifié à l'échéance `RGPD_ERASURE_GRACE` (720 h, soit 30 jours, par défaut). Tout de suite : le compte, ou chaque compte du portail du client, est **désactivé** et ses sessions et connexions Claude sont **révoquées**. L'état précédent (désactivé ou non, et depuis quand) est gardé pour l'annulation. Personne ne demande l'effacement de son propre compte (`SELF_CHANGE`) : un autre administrateur le fait. La demande est refusée pour le dernier administrateur actif (`LAST_ADMIN`), y compris face à une désactivation ou un changement de rôle simultanés.
2. **Annulation** (`POST /api/v1/admin/rgpd/erasures/:id/cancel`), possible tant que l'effacement est « planifié » : rien n'est effacé, les comptes retrouvent leur état d'avant. Un compte déjà désactivé avant la demande le reste. Un compte que **un autre effacement planifié** vise encore (le sien et celui de son client) reste désactivé : il retrouve son état d'avant quand le dernier est annulé.
3. **Exécution** : une tâche de fond (toutes les minutes) exécute les effacements échus. Chacun tient dans **une seule transaction** : si une étape échoue, rien n'est modifié. L'effacement est alors marqué « échoué » (le détail est dans les logs) et ne se rejoue pas tout seul ; un administrateur en planifie un nouveau après avoir corrigé la cause. Deux instances de l'application ne peuvent pas exécuter le même effacement (verrou `SKIP LOCKED`).
4. **Fichiers** : leurs clés sont relevées dans la transaction, et les fichiers du disque sont supprimés **après** le COMMIT. Un échec de suppression est écrit dans les logs sans rien défaire : un fichier orphelin vaut mieux qu'un effacement annulé à moitié.

### Clients supprimés dans le CRM

Supprimer un client dans le CRM est une suppression **logique** : il disparaît des écrans mais toutes ses données restent en base. Il reste donc exportable et effaçable : l'onglet « Clients supprimés » de l'écran RGPD (`GET /api/v1/admin/rgpd/deleted-clients`) les liste, avec les boutons d'export et d'effacement. Un client supprimé du CRM pendant le délai de rétractation d'un effacement est effacé normalement à l'échéance.

## Ce qui est effacé

### Compte (anonymisation)
- Adresse e-mail remplacée par `supprime-<id>@invalid`, nom, prénom, civilité, téléphone, adresse, ville, pays, lien de prise de rendez-vous, avatar, dernière connexion. Mot de passe rendu inutilisable, double authentification retirée, compte marqué supprimé.
- Liaison et codes Discord (le bot reçoit l'événement de retrait des rôles).
- Sessions, connexions Claude (autorisations, codes et jetons OAuth), notifications, chrono en cours, favoris, liens de réinitialisation de mot de passe, invitations.
- Appartenances aux projets, affectations de tâches, désabonnements des rapports.
- E-mails sortants en attente ou envoyés vers son adresse, adresse retirée des destinataires de rapports, e-mails reçus de cette adresse.
- Tickets : adresse et nom du demandeur vidés ; messages : nom et adresse de l'expéditeur vidés.
- Traces d'import : lignes de rapport dont le libellé contient son adresse e-mail (cas d'une saisie de temps rejetée, dont le libellé est l'adresse) et clés d'import qui le désignent.
- Archives d'export RGPD dont le compte est le sujet (fichier supprimé, libellé effacé de l'historique).

### Client (suppression)
- Le client, ses contacts, ses projets avec leurs tâches, tickets et messages, jalons, livrables et versions, rapports, **temps saisi sur ces projets**, échanges, sites et sources, et tous leurs fichiers (pièces jointes de projets, de tâches et de tickets, logos de projets).
- E-mails reçus rattachés au client ou envoyés par ses contacts et comptes du portail, e-mails sortants à leurs adresses ou portant sur leurs rapports.
- Ses comptes du portail : anonymisés comme ci-dessus, puis détachés du client.
- Traces d'import (clés de correspondance et lignes de rapport) qui désignent ces éléments.
- Archives d'export RGPD dont le client est le sujet.

### Client qui a accepté des documents

Un client dont un accusé (lecture ou acceptation d'un document de projet, réponse à un PV de recette ou à un avenant), un PV réputé accepté ou un exemplaire signé hors plateforme (déposé par l'agence, à la date de son dépôt) date de moins de `EVIDENCE_RETENTION` est **sous conservation** : la demande d'effacement est refusée (`409 EVIDENCE_RETAINED`, avec la date de fin de conservation dans `details.retained_until`). Proposez-lui l'export, qui contient ces pièces.

Un administrateur peut forcer l'effacement avec un motif écrit (`evidence_override_reason`, au moins 10 caractères), gardé avec la demande et inscrit au journal d'audit. L'exécution retire alors aussi les documents, leurs versions, leurs fichiers, les PV de recette, leurs réserves et leurs envois, les avenants, les accusés, et les exemplaires signés avec leurs fichiers, remplacés compris.

L'export d'un client contient ses exemplaires signés en vigueur, fichiers compris, sans l'identité du salarié qui les a déposés ni le motif d'un remplacement. Un exemplaire **remplacé** n'y figure que par une ligne réduite (pièce, date de signature, canal) : il a pu être déposé par erreur, et être le document d'un autre client. Cette ligne dit si son fichier a été effacé pour cette raison (`file_erased_at`). L'effacement, lui, en supprime aussi le fichier.

**Fichier d'un autre client** : quand l'admin remplace un exemplaire déposé par erreur et coche « ce fichier concerne un autre client », l'ancien fichier quitte le disque, avec son nom et la note. La ligne garde sa date, son empreinte et le motif du remplacement, marquée « fichier effacé : pièce d'un autre client », et l'effacement entre au journal d'audit (`signed_copy.file_erased`). Le dossier de preuve et l'export le signalent, sans le servir. Si l'admin ne coche pas, le fichier reste rattaché au client sur lequel il a été déposé, ne s'ouvre plus qu'avec `documents.manage`, et seul l'effacement de ce client le supprime : l'effacement de l'autre client ne le trouve pas.

## Ce qui est conservé, et pourquoi

| Donnée | Raison |
|---|---|
| **Temps saisi par un compte effacé** | Donnée de gestion et de facturation des projets ; il n'est plus rattaché à une personne identifiable |
| **Ligne de l'utilisateur anonymisé** | Nécessaire à l'intégrité des références (tâches, tickets, livrables y pointent) ; elle ne contient plus aucune donnée personnelle |
| **Journal d'audit** | Intérêt légitime de sécurité. `actor_email` y est figé à l'écriture et **n'est pas effacé** ; il disparaît à l'expiration de `AUDIT_RETENTION` (365 jours par défaut). L'exécution d'un effacement y laisse une ligne `rgpd.erasure_executed` qui ne porte que des identifiants et des compteurs, aucun nom |
| **Preuves des documents de projet** | Les documents acceptés (devis, cahier des charges, DPA…), leurs versions publiées et les accusés du client servent à la constatation et à la défense des droits de l'agence (art. 17-3-e). Un accusé garde l'adresse, le nom, l'adresse IP et l'agent figés de qui l'a donné, même quand le compte est anonymisé. Les PV de recette gardent leur contenu exact et son empreinte, la réponse du client, ses réserves et les adresses auxquelles chaque relance est partie. Les avenants gardent leur contenu exact (périmètre, montant, heures, délai), son empreinte et la réponse du client. Les exemplaires signés hors plateforme gardent le PDF signé, son empreinte, celle de l'original, la date de signature, le canal et l'admin qui les a déposés ; au-delà de `EVIDENCE_RETENTION`, la purge probatoire vide l'identité de cet admin, et le reste demeure, comme les versions publiées. Au-delà de `EVIDENCE_RETENTION` (six ans), une tâche quotidienne vide ces quatre champs des accusés et les adresses des relances ; l'empreinte, la date, la décision, la phrase validée et le nombre de destinataires restent |
| **Historique des effacements et des exports** | Preuve que la demande a été traitée : sujet (type et identifiant), dates, compteurs. Le libellé devient « Supprimé » |
| **Texte libre saisi par l'équipe** | Commentaires de tâches, descriptions, notes de ticket : ils restent attachés à l'élément. Ils peuvent citer une personne par son nom ; pensez à les relire si la demande l'exige |

## Fichiers d'import CSV

Un fichier déposé dans l'import contient des données personnelles (clients, contacts, temps). Il est supprimé du disque dès que l'import réel s'est exécuté. Un fichier qui n'a **jamais été lancé** (dépôt abandonné) ou une **simulation jamais confirmée** est supprimé au bout de `IMPORT_FILE_TTL` (7 jours par défaut, au moins 1 h), par la tâche de fond des imports : le dépôt abandonné passe à « annulé », la simulation garde son rapport mais ne peut plus être confirmée (il faut redéposer le fichier). Ces fichiers ne sont pas rattachés à un client : l'effacement d'un client ne les retire pas, c'est ce délai qui les borne.

## Purge des comptes inactifs

`RGPD_INACTIVE_AFTER` vaut `0` par défaut : **la purge est désactivée**. Pour l'activer, indiquez une durée d'au moins `720h` ; `26280h` (3 ans) est un bon point de départ.

- Une passe quotidienne planifie l'effacement (motif « inactivité ») des comptes **non administrateurs** dont la dernière activité (connexion ou prolongation de session ; à défaut, la création) est plus ancienne que ce seuil. Les administrateurs ne sont jamais concernés. Les comptes désactivés manuellement le sont, eux.
- Ces comptes **ne sont pas désactivés** pendant le délai : se connecter, ou simplement rester connecté (la prolongation de session compte comme une activité), annule l'effacement (ligne d'audit `rgpd.erasure_cancelled`, avec `via: login` ou `via: refresh`).
- Si l'envoi d'e-mails est configuré (SMTP), un e-mail de préavis part au titulaire avec la date et le lien de connexion. Sans SMTP, aucun préavis n'est envoyé : activez la purge en connaissance de cause.

## Durées

| Réglage | Défaut | Rôle |
|---|---|---|
| `RGPD_ERASURE_GRACE` | 720 h | Délai entre la demande et l'exécution |
| `RGPD_INACTIVE_AFTER` | 0 (désactivée) | Inactivité au bout de laquelle un compte est planifié |
| `RGPD_EXPORT_TTL` | 168 h | Durée de vie d'une archive d'export prête |
| `IMPORT_FILE_TTL` | 168 h | Durée de garde d'un fichier d'import CSV non lancé (voir ci-dessous) |
| `AUDIT_RETENTION` | 365 jours | Durée du journal d'audit |
| `EVIDENCE_RETENTION` | 6 ans | Conservation des preuves des documents de projet (voir plus haut) |
| `BACKUP_KEEP_*` | 7 / 4 / 3 | Sauvegardes quotidiennes / hebdomadaires / mensuelles |

## Sauvegardes : rejouer les effacements après une restauration

Les sauvegardes sont des copies de la base **avant** l'effacement : une personne effacée y figure encore tant que la sauvegarde existe, soit **jusqu'à 3 mois** avec la rétention par défaut (`BACKUP_KEEP_MONTHLY`). Ces copies ne servent qu'à restaurer et ne sont pas relues autrement.

**Après toute restauration, il faut rejouer les effacements** : la table `rgpd_erasures` restaurée est celle de la date de la sauvegarde et ignore les effacements plus récents. Procédure :

1. Avant de restaurer, conservez la liste des effacements exécutés depuis la date de la sauvegarde : `SELECT id, subject_type, subject_id, executed_at FROM rgpd_erasures WHERE status = 'done' AND executed_at > '<date de la sauvegarde>'` (sur la base d'avant restauration, ou à partir des lignes d'audit `rgpd.erasure_executed`, dont le `target_id` est l'identifiant de l'effacement et les `details` le sujet).
2. Restaurez.
3. Pour chaque `subject_type` / `subject_id` de cette liste, planifiez un effacement (`POST /api/v1/admin/rgpd/erasures`) puis, si le délai de rétractation n'a plus lieu d'être, avancez `scheduled_for` en base pour l'exécuter à la prochaine minute. Seuls les identifiants sont utilisés : aucune donnée personnelle n'est nécessaire.
4. Vérifiez que les effacements sont à l'état « done ».

Les fichiers du disque supprimés ne reviennent pas avec une sauvegarde de la base ; si le volume de fichiers est lui aussi restauré, les mêmes effacements les suppriment de nouveau.
