# Documents de projet — conception (1.7)

> **Statut : conception validée le 27 novembre 2026**, questions ouvertes
> comprises (voir [Décisions](#décisions)). Réalisation par lots (§ 9).
> Complétée en 1.7.1 (livrables validés à la clôture du PV, § 1.3) et en
> 1.7.2 (exemplaires signés hors plateforme, § 1.7).
> Références : ROADMAP 1.7.0, décisions D1, D6, D9, D15 et D16.

## En bref

- **Trois objets, une seule preuve.** Documents déposés (PDF), PV de recette
  et avenants vivent dans leurs tables. Toute décision du client (« lu »,
  « accepté », issue du PV, réponse à un avenant) s'écrit dans **une seule
  table d'accusés**, en ajout seul. Chaque accusé recopie l'empreinte SHA-256
  de ce que le client a vu et la phrase exacte qu'il a validée.
- **Figé à la publication.** Une version de document publiée, un PV émis, un
  avenant émis ne se modifient plus : des déclencheurs l'interdisent. Corriger,
  c'est publier une nouvelle version ou émettre un nouveau PV.
- **Le contrôle des étapes vit dans une fonction SQL**,
  `project_stage_missing()`. Un déclencheur sur `projects` l'applique à toute
  écriture du statut (formulaire, création, import), et l'écran l'interroge
  pour afficher ce qui manque. On peut passer outre par une ligne motivée dans
  `project_stage_overrides`, doublée au journal d'audit.
- **Recette tacite en tâche de fond.** Les relances sont envoyées et tracées
  (destinataires figés). Le PV est réputé accepté si toutes les relances sont
  parties et le délai écoulé. Sans compte du portail, pas de relance, donc pas
  de recette tacite.
- **Signé hors plateforme (1.7.2).** Quand le client renvoie un devis, un PV
  ou un avenant signé par e-mail ou par courrier, l'admin dépose l'exemplaire
  signé à côté de l'original. Le dépôt vaut la décision du client, mais ce
  n'est pas un accusé : il s'écrit dans sa propre table, sans phrase validée
  ni adresse IP du client (§ 1.7).
- **Aucune dépendance nouvelle.** `crypto/sha256`, `archive/zip` et
  `encoding/json` suffisent. Pas de génération de PDF : le PV et l'avenant
  sont des pages, et leur contenu exact est conservé en octets.

## Principes retenus

1. **La preuve ne repose pas sur le journal d'audit.** Il est purgé au bout de
   `AUDIT_RETENTION` (365 jours). Chaque accusé porte donc lui-même l'heure,
   le compte (adresse et nom figés), l'adresse IP, l'agent utilisateur,
   l'empreinte et la phrase. Le journal le double pour l'administration.
2. **Accuser exige un compte connecté du client** (D9). Pas de lien public
   comme `/public/deliverables/:id/review`, pas d'accusé saisi par l'équipe
   « pour le compte » du client, contrairement aux livrables. Une pièce signée
   hors plateforme se dépose comme **exemplaire signé** (1.7.2, § 1.7) : la
   preuve reste distincte, « exemplaire signé hors plateforme, déposé par X »,
   et n'imite jamais un accusé.
3. **Le client accepte ce qu'il a vu.** Le portail renvoie l'empreinte
   affichée avec le clic. Si la version a changé entre l'affichage et le clic,
   le serveur répond 409 au lieu d'enregistrer un accusé sur un autre contenu.
4. **Un reçu par e-mail** part à la personne qui accepte : document, version,
   empreinte complète, date. Elle en garde une copie dans sa propre
   messagerie, hors de Piilot. C'est la pièce que la convention de preuve des
   CGV peut citer.
5. **Les états se déduisent des faits**, comme pour les livrables : pas de
   colonne « statut » à côté des dates. Un PV est un brouillon tant que
   `issued_at` est nul, en attente tant que `outcome` est nul, clos quand
   `closed_at` est posé. Des `CHECK` empêchent les combinaisons incohérentes.
6. **Montants hors de vue de `team` (D1), côté serveur.** Comme `HideBudget`
   aujourd'hui, la réponse est expurgée avant de partir. Masquer le champ dans
   le front ne suffit pas.

## Frontières avec l'existant

| Objet | Rôle | Différence |
|---|---|---|
| **Pièce jointe** (`attachments`) | Fichier de travail, partageable un par un (D6), supprimable | Rien n'y est figé. Les documents de projet n'y sont **pas** rangés, pour qu'aucune route `/admin/files/:id` ne puisse effacer une pièce acceptée ou changer sa visibilité |
| **Livrable** | Validation d'un travail produit, version par version, enregistrable par l'équipe | Le type de document « maquette » sert à autre chose : c'est une référence annexée au contrat, pas un travail soumis à validation |
| **Journal d'audit** | Trace administrative, purgée | Il double les accusés, il ne les remplace pas |

---

## 1. Modèle de données

Esquisses SQL : les noms et les contraintes sont ceux de la future migration,
les commentaires y seront complétés. Les numéros de migration seront fixés à
l'écriture. Le lot 1 a pris `000065_project_documents`, après
`000064_site_health` ; les lots suivants prennent les numéros d'après.

### 1.1 Documents déposés (lot 1)

Comme pour les livrables, le document est l'objet durable (« Devis
2026-014 ») et ses versions sont les fichiers successifs. Une version a un
numéro dès qu'elle est publiée. Avant, c'est un brouillon, invisible du client
et supprimable, et il n'y en a qu'un par document.

```sql
CREATE TABLE project_documents (
    id                 uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    project_id         uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    kind               text NOT NULL,
    title              text NOT NULL,
    -- Ce que l'agence attend du client sur chaque version publiee. Propose
    -- d'apres le type (devis, cahier des charges, contrat, DPA, cession :
    -- acceptation ; le reste : lecture), modifiable tant que rien n'est publie.
    expects            text NOT NULL,
    -- Derniere version publiee ; nulle tant que rien ne l'a ete.
    current_version_id uuid,
    created_by         uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    deleted_at         timestamptz,

    CONSTRAINT project_documents_kind_check CHECK (kind IN (
        'devis', 'cahier_des_charges', 'contrat', 'dpa', 'cession_droits',
        'compte_rendu', 'maquette', 'autre')),
    CONSTRAINT project_documents_expects_check CHECK (expects IN ('lecture', 'acceptation')),
    CONSTRAINT project_documents_title_check CHECK (btrim(title) <> '')
);

CREATE TABLE project_document_versions (
    id            uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    document_id   uuid NOT NULL REFERENCES project_documents (id) ON DELETE CASCADE,
    -- Attribue a la publication : le client voit v1, v2, v3 sans trou.
    numero        integer,
    filename      text NOT NULL,
    content_type  text NOT NULL,
    size_bytes    bigint NOT NULL,
    storage_key   text NOT NULL UNIQUE,
    -- Calculee par le serveur pendant l'ecriture sur disque, jamais recue.
    sha256        bytea NOT NULL,
    uploaded_by   uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    published_at  timestamptz,
    published_by  uuid REFERENCES users (id) ON DELETE SET NULL,
    -- Tenus par declencheur depuis les accuses : la liste les lit sans jointure.
    first_read_at timestamptz,
    accepted_at   timestamptz,

    CONSTRAINT project_document_versions_numero_unique UNIQUE (document_id, numero),
    CONSTRAINT project_document_versions_numero_check CHECK ((numero IS NULL) = (published_at IS NULL)),
    CONSTRAINT project_document_versions_pdf_check CHECK (content_type = 'application/pdf'),
    CONSTRAINT project_document_versions_size_check CHECK (size_bytes > 0),
    CONSTRAINT project_document_versions_sha256_check CHECK (octet_length(sha256) = 32)
);

ALTER TABLE project_documents ADD CONSTRAINT project_documents_current_version_fkey
    FOREIGN KEY (current_version_id) REFERENCES project_document_versions (id);

CREATE INDEX project_documents_project_idx
    ON project_documents (project_id, created_at DESC) WHERE deleted_at IS NULL;
-- Le controle des etapes cherche « le devis de ce projet ».
CREATE INDEX project_documents_kind_idx
    ON project_documents (project_id, kind) WHERE deleted_at IS NULL;
CREATE INDEX project_document_versions_document_idx
    ON project_document_versions (document_id, created_at DESC);
-- Un seul brouillon a la fois par document.
CREATE UNIQUE INDEX project_document_versions_one_draft
    ON project_document_versions (document_id) WHERE published_at IS NULL;
```

**Déclencheurs de garde**

- Une version publiée ne change plus : tout `UPDATE` qui touche autre chose
  que `first_read_at` et `accepted_at` est refusé. C'est le parti de
  `audit_log_guard`, qui n'autorise qu'une seule modification.
- Une version publiée ne s'efface pas, sauf dans une transaction qui déclare
  `piilot.evidence_purge = 'on'` (effacement RGPD), comme `piilot.audit_purge`.
- Un document qui a une version publiée ne se supprime pas (`deleted_at`
  refusé). Seul un document resté brouillon peut l'être.

### 1.2 Accusés : la table de preuve (lot 1, étendue aux lots 2 et 4)

Une ligne par manifestation de volonté du client. La cible est exactement
l'une des trois, sur le modèle de `attachments_owner`. Les colonnes
`acceptance_report_id` et `amendment_id` arrivent avec les lots 2 et 4, par
`ALTER TABLE`.

```sql
CREATE TABLE acknowledgements (
    id                   uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    at                   timestamptz NOT NULL DEFAULT now(),
    project_id           uuid NOT NULL REFERENCES projects (id),
    document_version_id  uuid REFERENCES project_document_versions (id),
    acceptance_report_id uuid REFERENCES acceptance_reports (id),   -- lot 2
    amendment_id         uuid REFERENCES project_amendments (id),   -- lot 4
    decision             text NOT NULL,
    -- Empreinte de ce que le client a eu sous les yeux, recopiee : l'accuse
    -- se verifie seul, sans relire la version.
    content_sha256       bytea NOT NULL,
    -- Phrase exacte affichee au moment du clic, construite par le serveur.
    statement            text NOT NULL,
    -- Ce que le client a saisi : reserves, motif d'un refus.
    input                jsonb NOT NULL DEFAULT '{}'::jsonb,
    -- Le compte, et ce qui l'identifiait au moment du geste.
    user_id              uuid REFERENCES users (id) ON DELETE SET NULL,
    actor_email          text NOT NULL,
    actor_name           text NOT NULL,
    client_id            uuid REFERENCES clients (id) ON DELETE SET NULL,
    client_name          text NOT NULL,
    ip                   text NOT NULL DEFAULT '',
    user_agent           text NOT NULL DEFAULT '',

    CONSTRAINT acknowledgements_owner
        CHECK (num_nonnulls(document_version_id, acceptance_report_id, amendment_id) = 1),
    CONSTRAINT acknowledgements_decision_check CHECK (
        (document_version_id  IS NOT NULL AND decision IN ('lu', 'accepte'))
     OR (acceptance_report_id IS NOT NULL AND decision IN ('sans_reserves', 'avec_reserves', 'refus'))
     OR (amendment_id         IS NOT NULL AND decision IN ('accepte', 'refuse'))),
    CONSTRAINT acknowledgements_sha256_check CHECK (octet_length(content_sha256) = 32)
);

-- Un « lu » et un « accepte » par compte et par version, pas davantage.
CREATE UNIQUE INDEX acknowledgements_version_unique
    ON acknowledgements (document_version_id, user_id, decision) WHERE document_version_id IS NOT NULL;
-- Un PV, un avenant : une seule decision, la premiere.
CREATE UNIQUE INDEX acknowledgements_report_unique
    ON acknowledgements (acceptance_report_id) WHERE acceptance_report_id IS NOT NULL;
CREATE UNIQUE INDEX acknowledgements_amendment_unique
    ON acknowledgements (amendment_id) WHERE amendment_id IS NOT NULL;
CREATE INDEX acknowledgements_project_idx ON acknowledgements (project_id, at DESC);
```

- **En ajout seul**, avec la même garde que `audit_log`. Les seules
  modifications admises sont les clés `user_id` et `client_id` remises à nul,
  quand le compte ou le client disparaît ; les valeurs figées restent.
  L'effacement, et l'anonymisation par la purge probatoire (§ 5), ne sont
  possibles que sous `piilot.evidence_purge`.
- Les clés étrangères sont en `NO ACTION`, sans cascade : supprimer un projet
  qui porte des accusés échoue, sauf si l'effacement RGPD supprime d'abord les
  accusés, explicitement (voir § 7).
- Un `AFTER INSERT` met à jour `first_read_at` et `accepted_at` sur la
  version, puis l'issue de la cible : `outcome` et `decided_at` du PV ou de
  l'avenant (§ 1.3, § 1.4).
- **La phrase**, par exemple : « J'accepte le document « Devis 2026-014 »,
  version 2 publiée le 3 mars 2026, d'empreinte SHA-256 9f86d081…, au nom de
  la société Exemple. » Elle est construite par le serveur à partir de données
  figées, affichée par le portail telle quelle, et réécrite telle quelle dans
  la ligne. Elle sera traduite en 1.8 : la ligne garde la langue affichée.

### 1.3 PV de recette (lot 2)

```sql
-- Reglages de la recette : une seule ligne, ecran Parametres > Documents.
CREATE TABLE document_settings (
    id               integer PRIMARY KEY DEFAULT 1,
    -- Relances, en jours apres l'emission.
    reminder_days    integer[] NOT NULL DEFAULT '{5,10}',
    tacit_after_days integer   NOT NULL DEFAULT 15,
    warranty_months  integer   NOT NULL DEFAULT 3,
    updated_at       timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT document_settings_singleton CHECK (id = 1),
    CONSTRAINT document_settings_reminders_check CHECK (cardinality(reminder_days) BETWEEN 1 AND 3),
    CONSTRAINT document_settings_tacit_check CHECK (tacit_after_days BETWEEN 7 AND 90),
    CONSTRAINT document_settings_warranty_check CHECK (warranty_months BETWEEN 0 AND 24)
);
INSERT INTO document_settings (id) VALUES (1);

CREATE TABLE acceptance_reports (
    id               uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    project_id       uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    -- Attribue a l'emission : « PV n° 2 » du projet.
    numero           integer,
    title            text NOT NULL,
    notes            text NOT NULL DEFAULT '',
    -- Conditions reprises des reglages a la creation, modifiables au
    -- brouillon, figees a l'emission : changer les reglages ne reecrit pas
    -- ce qui a ete propose au client.
    reminder_days    integer[] NOT NULL,
    tacit_after_days integer   NOT NULL,
    warranty_months  integer   NOT NULL,
    -- Contenu exact presente au client (JSON canonique) et son empreinte.
    -- Les octets sont gardes : sha256(content) = content_sha256 se reverifie
    -- sans reconstruire le JSON.
    content          bytea,
    content_sha256   bytea,
    issued_at        timestamptz,
    issued_by        uuid REFERENCES users (id) ON DELETE SET NULL,
    tacit_due_at     timestamptz,
    reminders_sent   integer NOT NULL DEFAULT 0,
    last_reminded_at timestamptz,
    -- Issue : sans_reserves, avec_reserves, refus (par le client) ou tacite.
    outcome          text,
    -- Date du PV : elle ouvre la garantie.
    decided_at       timestamptz,
    warranty_ends_on date,
    reservations_open integer NOT NULL DEFAULT 0,
    closed_at        timestamptz,
    -- La cloture a ete annoncee a l'equipe et au client. Posee avec closed_at
    -- sans reserves ou tacite ; par la tache de fond quand la levee de la
    -- derniere reserve a clos le PV (lot 2).
    closure_notified_at timestamptz,
    -- PV qui remplace un PV refuse.
    replaces_id      uuid REFERENCES acceptance_reports (id),
    created_by       uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    deleted_at       timestamptz,

    CONSTRAINT acceptance_reports_outcome_check
        CHECK (outcome IN ('sans_reserves', 'avec_reserves', 'refus', 'tacite')),
    CONSTRAINT acceptance_reports_issued_check CHECK (
        (issued_at IS NULL) = (numero IS NULL)
        AND (issued_at IS NULL) = (content_sha256 IS NULL)
        AND (issued_at IS NULL) = (tacit_due_at IS NULL)),
    CONSTRAINT acceptance_reports_decided_check CHECK (
        (outcome IS NULL) = (decided_at IS NULL)
        AND (outcome IS NULL OR issued_at IS NOT NULL)),
    CONSTRAINT acceptance_reports_closed_check
        CHECK (closed_at IS NULL OR outcome IN ('sans_reserves', 'avec_reserves', 'tacite')),
    -- Seul un brouillon se supprime.
    CONSTRAINT acceptance_reports_deleted_check CHECK (deleted_at IS NULL OR issued_at IS NULL)
);
CREATE UNIQUE INDEX acceptance_reports_numero_unique ON acceptance_reports (project_id, numero);
-- Un seul PV en attente de reponse par projet.
CREATE UNIQUE INDEX acceptance_reports_one_pending
    ON acceptance_reports (project_id) WHERE issued_at IS NOT NULL AND outcome IS NULL;
CREATE INDEX acceptance_reports_project_idx
    ON acceptance_reports (project_id, created_at DESC) WHERE deleted_at IS NULL;
-- La tache de fond : les PV qui attendent, par echeance.
CREATE INDEX acceptance_reports_pending_idx
    ON acceptance_reports (tacit_due_at) WHERE issued_at IS NOT NULL AND outcome IS NULL;

-- Les livrables recettes, et la version precise.
-- Un livrable ne se supprime que logiquement : la cascade ne joue qu'avec son
-- projet (effacement RGPD), et la garde la refuse pour un PV emis hors purge
-- declaree. Le contenu fige du PV garde la liste.
CREATE TABLE acceptance_report_items (
    report_id              uuid NOT NULL REFERENCES acceptance_reports (id) ON DELETE CASCADE,
    deliverable_id         uuid NOT NULL REFERENCES deliverables (id) ON DELETE CASCADE,
    deliverable_version_id uuid NOT NULL REFERENCES deliverable_versions (id) ON DELETE CASCADE,
    position               integer NOT NULL DEFAULT 0,
    PRIMARY KEY (report_id, deliverable_id)
);

-- Chaque reserve devient un ticket.
CREATE TABLE acceptance_reservations (
    id             uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    report_id      uuid NOT NULL REFERENCES acceptance_reports (id) ON DELETE CASCADE,
    deliverable_id uuid REFERENCES deliverables (id) ON DELETE SET NULL,
    -- Le texte du client, tel qu'il l'a ecrit.
    description    text NOT NULL,
    ticket_id      uuid UNIQUE REFERENCES tickets (id) ON DELETE SET NULL,
    lifted_at      timestamptz,
    -- corrigee (ticket termine) ou sans_suite (ticket annule ou supprime).
    lifted_how     text,
    created_at     timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT acceptance_reservations_description_check CHECK (btrim(description) <> ''),
    CONSTRAINT acceptance_reservations_lifted_check CHECK (
        (lifted_at IS NULL) = (lifted_how IS NULL)
        AND (lifted_how IS NULL OR lifted_how IN ('corrigee', 'sans_suite')))
);
CREATE INDEX acceptance_reservations_open_idx ON acceptance_reservations (report_id) WHERE lifted_at IS NULL;

-- Les envois au client : rang 0 a l'emission, puis une ligne par relance.
CREATE TABLE acceptance_report_reminders (
    id         uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    report_id  uuid NOT NULL REFERENCES acceptance_reports (id) ON DELETE CASCADE,
    rank       integer NOT NULL,
    sent_at    timestamptz NOT NULL DEFAULT now(),
    -- Destinataires figes : l'e-mail sortant peut etre purge, la trace reste.
    -- Vides apres la duree de conservation ; le nombre, lui, reste.
    recipients      text[]  NOT NULL,
    recipient_count integer NOT NULL,
    CONSTRAINT acceptance_report_reminders_rank_unique UNIQUE (report_id, rank),
    CONSTRAINT acceptance_report_reminders_count_check CHECK (recipient_count > 0)
);
```

**Déroulé**

1. **Brouillon.** L'équipe crée le PV depuis l'onglet Documents, choisit les
   livrables (version courante proposée) et ajuste les conditions.
2. **Émission.** Il faut au moins un livrable et au moins un compte du portail
   sur le projet (sinon 409 `NO_PORTAL_RECIPIENT`). À l'émission, dans une
   transaction :
   - le contenu canonique est construit (projet, livrables avec titre, numéro
     de version, nom et SHA-256 de chaque fichier, ou URL ; conditions ;
     notes), puis son empreinte calculée ;
   - le numéro est attribué, `tacit_due_at` vaut
     `issued_at + tacit_after_days` ;
   - l'e-mail d'émission part, et le rang 0 est inscrit.

   L'empreinte d'un fichier de livrable est calculée à ce moment, en relisant
   le disque local : les versions de livrables n'en ont pas aujourd'hui.
   Aujourd'hui, l'application ne dépose que des liens comme versions de
   livrables : le contenu fige alors l'URL, pas ce qu'elle sert. La preuve
   porte sur « tel lien, à telle date », pas sur le contenu de la
   préproduction.

   Un livrable qui a reçu une version depuis le brouillon bloque l'émission
   (409 `DELIVERABLE_CHANGED`) : l'agence réenregistre le brouillon, qui
   reprend la version courante, plutôt que d'émettre en silence autre chose
   que ce qu'elle a relu.
3. **Décision du client** sur le portail : sans réserves, avec réserves (au
   moins une) ou refus (un motif, des points facultatifs). Dans une seule
   transaction :
   - l'accusé est inscrit ;
   - chaque réserve, ou chaque point du refus, devient un ticket `anomalie`,
     visible du client, créé à son nom, rattaché au livrable cité ;
   - l'issue est posée sur le PV.
4. **Clôture.** Sans réserves ou tacite : `closed_at = decided_at`. Avec
   réserves : un déclencheur sur `tickets` (statut, `deleted_at`) lève la
   réserve quand son ticket passe à `done` (corrigée), `annule` ou supprimé
   (sans suite). Le PV est clos quand `reservations_open` revient à zéro. Un
   PV clos ne se rouvre pas : un ticket rouvert ensuite ne compte plus pour
   lui. **Le projet ne passe en « livré » qu'une fois le PV clos** (décision
   3) : avec réserves, il attend la levée de la dernière.

   Un déclencheur plutôt que l'applicatif, parce que le statut d'un ticket
   change par plusieurs chemins (fiche, tableau, e-mail, Git). C'est le parti
   des compteurs existants.
5. **Refus.** Le PV reste refusé, sans garantie ouverte. Le suivant est émis
   avec `replaces_id`.
6. **Garantie.** `warranty_ends_on` = date du PV (fuseau `app_timezone()`) +
   `warranty_months`. Sur le projet, `warranty_starts_on` et
   `warranty_ends_on` reprennent le dernier PV accepté (§ 1.5). Une
   **anomalie créée entre ces deux dates** s'affiche « sous garantie » ;
   créée après, « facturable ». C'est un calcul par ligne sur une jointure
   déjà faite par les listes de tickets : pas de colonne sur `tickets`, et un
   ticket reclassé change d'étiquette tout seul.

**Recette tacite** (tâche de fond, § 5). Un PV en attente devient `tacite`
quand trois conditions sont réunies :

- toutes ses relances sont parties (`reminders_sent = cardinality(reminder_days)`) ;
- `now() >= greatest(tacit_due_at, last_reminded_at + 48 h)` ;
- le client n'a pas répondu.

`decided_at` prend cette date seuil, pas l'heure de passage de la tâche : un
retard de la tâche ne décale pas la garantie. Les 48 h évitent qu'une
relance partie en retard tombe la veille de l'échéance ; de même, deux
relances ne partent jamais à moins de 24 h d'écart, quand la tâche rattrape
un arrêt. Sans destinataire, ou sans envoi d'e-mails configuré, la relance
n'est pas inscrite, donc la recette tacite ne court pas : la trace des envois
dit ce que le client a reçu, pas ce qu'il aurait pu recevoir. L'écran du PV
le signale à l'équipe (`tacit_blocked`).

**Les livrables validés à la clôture** (1.7.1, décision 10). Un PV clos
(accepté sans réserves, réputé accepté, ou dernière réserve levée) valide
dans le circuit des livrables chaque version qu'il recette et qui est encore
en attente.

- **Par déclencheur** (`000069`), sur le passage de `closed_at` de nul à
  posé : la dernière réserve se lève par le statut d'un ticket, quel que soit
  son chemin. La clôture est posée par un déclencheur `BEFORE` : un
  `AFTER UPDATE OF closed_at` ne partirait pas, d'où un `AFTER UPDATE` filtré
  par `WHEN`.
- **Même trace qu'une validation par le client** : `decided_at` = date de la
  clôture ; `decided_by` = le compte qui a répondu au PV, nul pour un PV
  réputé accepté ; `deliverable_versions.decided_by_report` = le PV, qui
  s'affiche « PV n° … ». Puis, posées par le service des PV : notification
  `deliverable_validated` à l'équipe, événement du journal du client, et une
  entrée `acceptance.deliverable_validated` au journal d'audit par livrable.
  Pour une clôture par levée de réserve, cette trace part avec l'annonce de
  la clôture, par la tâche de fond.
- **La version recettée, pas la version courante.** Une version déposée après
  l'émission n'est pas celle que le client a acceptée : le livrable reste en
  attente sur elle.
- **Une décision rendue ne bouge pas.** Une version déjà validée garde sa date
  et son auteur. Une version en « retours » le reste : le brouillon du PV
  avertit quand une version cochée a reçu des retours, et l'écran du PV clos
  liste les livrables restés en « retours », avec un lien.

### 1.4 Avenants (lot 4)

```sql
CREATE TABLE project_amendments (
    id             uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    project_id     uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    -- Le ticket « evolution » d'ou il part : la demande du client et son fil.
    -- Un ticket ne se supprime que logiquement : la cascade ne joue qu'avec
    -- son projet, et la garde la refuse pour un avenant emis.
    ticket_id      uuid NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    numero         integer,
    title          text NOT NULL,
    -- Perimetre : ce qui est ajoute, en texte.
    scope          text NOT NULL DEFAULT '',
    -- Montant HT en centimes. Nul tant que l'avenant n'est pas chiffre.
    amount_cents   bigint,
    -- Allongement du delai, en jours.
    delay_days     integer NOT NULL DEFAULT 0,
    -- Heures vendues en plus, facultatives : une donnee de budget, cachee
    -- comme le montant.
    hours_added    numeric(7, 2),
    content        bytea,
    content_sha256 bytea,
    issued_at      timestamptz,
    issued_by      uuid REFERENCES users (id) ON DELETE SET NULL,
    outcome        text,
    decided_at     timestamptz,
    withdrawn_at   timestamptz,
    -- L'admin a reporte les heures et les jours sur le projet.
    applied_at     timestamptz,
    applied_by     uuid REFERENCES users (id) ON DELETE SET NULL,
    replaces_id    uuid REFERENCES project_amendments (id),
    created_by     uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    deleted_at     timestamptz,

    CONSTRAINT project_amendments_title_check CHECK (btrim(title) <> ''),
    CONSTRAINT project_amendments_amount_check CHECK (amount_cents IS NULL OR amount_cents >= 0),
    CONSTRAINT project_amendments_delay_check CHECK (delay_days >= 0),
    CONSTRAINT project_amendments_hours_check CHECK (hours_added IS NULL OR hours_added > 0),
    -- On ne reporte qu'un avenant accepte.
    CONSTRAINT project_amendments_applied_check CHECK (applied_at IS NULL OR outcome = 'accepte'),
    CONSTRAINT project_amendments_outcome_check CHECK (outcome IN ('accepte', 'refuse')),
    CONSTRAINT project_amendments_issued_check CHECK (
        (issued_at IS NULL) = (numero IS NULL)
        AND (issued_at IS NULL) = (content_sha256 IS NULL)
        -- On n'emet pas un avenant non chiffre.
        AND (issued_at IS NULL OR amount_cents IS NOT NULL)),
    CONSTRAINT project_amendments_decided_check CHECK (
        (outcome IS NULL) = (decided_at IS NULL)
        AND (outcome IS NULL OR issued_at IS NOT NULL)),
    CONSTRAINT project_amendments_withdrawn_check
        CHECK (withdrawn_at IS NULL OR (issued_at IS NOT NULL AND outcome IS NULL)),
    CONSTRAINT project_amendments_deleted_check CHECK (deleted_at IS NULL OR issued_at IS NULL)
);
CREATE UNIQUE INDEX project_amendments_numero_unique ON project_amendments (project_id, numero);
CREATE INDEX project_amendments_project_idx
    ON project_amendments (project_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX project_amendments_ticket_idx ON project_amendments (ticket_id);
```

- **Ouvert depuis un ticket.** La création n'existe que sous
  `/tickets/:id/amendments`, et l'usecase refuse un ticket qui n'est pas une
  `evolution`. Une demande reçue au téléphone devient d'abord un ticket : un
  seul chemin d'entrée, et la demande du client reste tracée.
- **L'équipe rédige, l'admin chiffre et émet.** Le montant se lit et s'écrit
  avec `budgets.read` (D1). Comme l'émission exige un montant, elle exige
  aussi `budgets.read`. Sans cette permission, le montant est retiré de la
  réponse, et l'empreinte affichée ne révèle rien.
- Après émission, le contenu est figé, comme pour le PV. Un avenant à revoir
  est retiré, puis remplacé (`replaces_id`). Seuls `outcome`, `decided_at`,
  `withdrawn_at`, `applied_at` et `applied_by` bougent encore.
- **Report en un clic** (décision 8). Une fois l'avenant accepté, l'écran
  propose à l'admin « +12 h vendues, échéance au 14 mars ». Un clic ajoute
  `hours_added` à `projects.hours_sold` et `delay_days` à `projects.due_on`
  (si l'échéance existe), puis pose `applied_at`, dans une transaction. Rien
  n'est fait automatiquement : l'équipe a pu ajuster le projet entre-temps.
- Le client voit le montant et les heures : ce sont les siens.

Précisions du lot 4 :

- **Brouillon prérempli, si le client voit le ticket.** Quand la demande
  vient du client, le titre reprend le sujet du ticket (« Avenant n° 2 » le
  précède partout où il s'affiche) et le périmètre sa description. Un ticket
  ouvert par l'équipe reste interne : le brouillon s'appelle « Nouvel
  avenant », son périmètre est vide, et l'émission exige un périmètre. Le
  contenu figé ne cite le ticket que si le client le voit.
- **Empreinte non devinable.** Le contenu figé porte un aléa de 16 octets
  (`nonce`). Sans lui, un compte qui lit tout sauf le montant le
  retrouverait en essayant les montants jusqu'à l'empreinte affichée.
- **Export RGPD** : les avenants émis seulement ; un brouillon est un travail
  de l'agence, jamais soumis au client. Un avenant retiré ou refusé
  est remplacé par le brouillon suivant du même ticket (`replaces_id`, posé
  par le serveur). L'API accepte plusieurs avenants par ticket ; l'écran
  masque « Rédiger un avenant » tant qu'un brouillon ou un avenant en attente
  existe, pour éviter les doublons.
- **Montant à zéro admis.** Un avenant qui ne fait qu'allonger le délai
  s'émet à « 0,00 € HT ». L'émission exige un montant posé, pas un montant
  positif.
- **La phrase validée porte le montant.** « J'accepte l'avenant n° 2 « … »
  au projet …, d'un montant de 1 250,00 € HT, émis le …, d'empreinte
  SHA-256 …, au nom de … ». Sans `budgets.read`, l'écran de l'agence montre
  qui a répondu et quand, mais pas la phrase. L'adresse IP et l'agent de la
  réponse restent réservés à `documents.manage`, comme pour un document.
- **Ni relance ni acceptation tacite.** Un avenant engage une dépense : il
  attend la réponse du client, ou son retrait par l'agence. Il compte dans
  `client_actions_pending` et apparaît dans les actions de l'accueil du
  portail tant qu'il attend.
- **Notification** `amendment_decided` aux administrateurs, à l'équipe du
  projet et à qui a émis l'avenant ; elle mène à l'écran de l'avenant.
- **Fiche ticket.** Le montant de la liste `amendments` est retiré de la
  réponse sans `budgets.read`, dans le handler, comme sur l'écran de
  l'avenant.

### 1.5 Projets, clients et dérogations

```sql
ALTER TABLE projects
    -- Lot 1. Ce qui attend le client : documents a lire ou accepter, PV et
    -- avenants sans reponse. Tenu par declencheur.
    ADD COLUMN client_actions_pending integer NOT NULL DEFAULT 0,
    -- Lot 2. Garantie ouverte par le dernier PV accepte.
    ADD COLUMN warranty_starts_on date,
    ADD COLUMN warranty_ends_on   date,
    -- Lot 3. Le projet traite-t-il des donnees personnelles ? Nul : la
    -- question n'a pas ete posee, et le passage en production l'exige.
    ADD COLUMN personal_data boolean;

-- Lot 1. Somme pour le tableau de bord du portail, comme projects_active.
ALTER TABLE clients ADD COLUMN portal_actions_pending integer NOT NULL DEFAULT 0;

-- Lot 3. Les passages d'etape faits malgre un manque. Une table en plus du
-- journal d'audit : celui-ci est purge, la derogation doit rester lisible sur
-- la fiche du projet aussi longtemps que lui.
CREATE TABLE project_stage_overrides (
    id               uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    project_id       uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    from_status      text NOT NULL,          -- '' a la creation
    to_status        text NOT NULL,
    missing          text[] NOT NULL,        -- ce qui manquait a ce moment-la
    reason           text NOT NULL,
    created_by       uuid REFERENCES users (id) ON DELETE SET NULL,
    created_by_email text NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT project_stage_overrides_missing_check CHECK (cardinality(missing) > 0),
    CONSTRAINT project_stage_overrides_reason_check CHECK (char_length(btrim(reason)) >= 10)
);
CREATE INDEX project_stage_overrides_project_idx ON project_stage_overrides (project_id, created_at DESC);
```

### 1.6 Agrégats tenus par déclencheur

Depuis la 1.7.2, l'insertion d'un exemplaire signé qui porte une décision
écrit les mêmes colonnes qu'un accusé (`accepted_at` d'une version, `outcome`
et `decided_at` d'un PV ou d'un avenant), par son propre déclencheur
(§ 1.7). Les agrégats ci-dessous suivent sans code de plus.

| Colonne | Mise à jour par | Lue par |
|---|---|---|
| `project_document_versions.first_read_at`, `accepted_at` | insertion d'un accusé | onglet Documents, contrôle des étapes |
| `acceptance_reports.outcome`, `decided_at` | insertion d'un accusé (décision du client) ; tâche de fond (tacite) | tout |
| `acceptance_reports.reservations_open`, `closed_at` | réserves, statut des tickets liés | onglet Documents, portail |
| `projects.warranty_starts_on`, `warranty_ends_on` | issue d'un PV | listes et fiches de tickets |
| `projects.client_actions_pending` | documents, versions, accusés, PV, avenants | liste des projets, portail |
| `clients.portal_actions_pending` | même fonction, par somme sur les projets du client | tableau de bord du portail |

Toutes ces écritures passent par une fonction
`refresh_project_client_actions(project_id)`, qui recompte une poignée de
lignes à l'écriture, comme `refresh_client_ticket_stats`.

### 1.7 Exemplaires signés hors plateforme (1.7.2)

Le client a pu signer un devis sur papier, renvoyer un PV signé par e-mail, ou
signer un avenant dans un outil de signature tiers. L'admin dépose alors
l'exemplaire signé à côté de l'original, et ce dépôt vaut la décision du
client. Pièces concernées : les documents à accepter (devis, cahier des
charges, contrat, DPA, cession), le PV de recette et l'avenant.

```sql
CREATE TABLE signed_copies (
    id                   uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    created_at           timestamptz NOT NULL DEFAULT now(),
    project_id           uuid NOT NULL REFERENCES projects (id),
    -- Exactement une cible, sans cascade, comme un accuse.
    document_version_id  uuid REFERENCES project_document_versions (id),
    acceptance_report_id uuid REFERENCES acceptance_reports (id),
    amendment_id         uuid REFERENCES project_amendments (id),
    -- Empreinte de l'original signe, recopiee et verifiee a l'insertion.
    original_sha256      bytea NOT NULL,
    -- accepte (version, avenant) ; sans_reserves, avec_reserves, refus (PV).
    -- Nulle pour un complement ou un remplacement.
    decision             text,
    input                jsonb NOT NULL DEFAULT '{}'::jsonb,   -- reserves, motif
    signed_on            date NOT NULL,                         -- date la decision
    channel              text NOT NULL,   -- email, courrier, signature_electronique, autre
    note                 text NOT NULL DEFAULT '',
    filename, content_type, size_bytes, storage_key, sha256,   -- le PDF signe
    uploaded_by          uuid REFERENCES users (id) ON DELETE SET NULL,
    uploader_email       text NOT NULL,
    uploader_name        text NOT NULL,
    -- Remplacement d'un fichier errone, chaine lineaire.
    replaces_id          uuid UNIQUE REFERENCES signed_copies (id),
    replace_reason       text NOT NULL DEFAULT '',              -- 10 caracteres au moins
    -- Piece d'un autre client, effacee au remplacement : la ligne reste, sans
    -- fichier, nom ni note.
    file_erased_at       timestamptz
);
-- Un seul premier depot par cible : signed_copies_{version,report,amendment}_unique.
```

**Ce que le dépôt fait**

| Pièce | État | Effet |
|---|---|---|
| Version de document | brouillon | publiée en même temps, **sans e-mail** « nouveau document », puis acceptée |
| | publiée, courante, en attente | acceptée |
| | déjà acceptée (portail) | **complément** : la décision et sa date ne changent pas |
| | dépassée par une version plus récente | 409 `VERSION_OUTDATED` |
| PV | brouillon | émis en même temps, **sans e-mail ni compte du portail exigé**, puis reçoit l'issue de l'exemplaire |
| | en attente | reçoit l'issue de l'exemplaire |
| | accepté (avec ou sans réserves) ou réputé accepté | **complément**, sans issue ; une issue saisie rend 409 `REPORT_DECIDED` |
| | refusé | 409 `DECISION_REFUSED` : l'exemplaire va sur le PV suivant |
| Avenant | brouillon chiffré | émis en même temps, sans e-mail ni compte du portail exigé, puis accepté |
| | en attente | accepté |
| | déjà accepté | complément |
| | refusé ou retiré | 409 `DECISION_REFUSED` |

- **La date de la décision est la date de signature** saisie (minuit, fuseau
  de l'application), pas celle du dépôt : elle date l'acceptation du devis et
  ouvre la garantie du PV. Elle n'est jamais future, et ne précède pas la
  publication ou l'émission d'une pièce déjà publiée. Une pièce publiée ou
  émise avec son exemplaire peut avoir été signée avant d'arriver dans Piilot
  (projet repris) ; un plancher au 1er janvier 2000 arrête seulement une faute
  de frappe qui neutraliserait la garantie d'un PV.
- **Un déclencheur pose la décision**, comme celui des accusés : la garde des
  versions (dates « venues d'un déclencheur ») et celle des PV (issue qui ne
  se réécrit pas) restent valables. Le blocage d'étape, ce qui attend le
  client, la clôture du PV, la garantie et la validation des livrables de la
  1.7.1 suivent sans code de plus. Un autre déclencheur refait les contrôles
  de la cible : projet, empreinte de l'original, état attendu. Une ligne qui
  porte une décision l'a posée, ou l'insertion échoue : elle ne peut pas
  s'attribuer une décision prise entre-temps.
- **PV** : l'admin choisit l'issue que porte l'exemplaire. Les réserves, ou les
  points d'un refus, deviennent des tickets `anomalie` visibles du client,
  **ouverts au nom de l'admin**. Les livrables validés par un PV signé hors
  plateforme n'ont pas d'auteur, comme pour un PV réputé accepté.
- **Avenant** : l'exemplaire vaut acceptation ; le report sur le projet reste
  le geste de l'admin, comme aujourd'hui.
- **Pas de faux accusé.** Aucune ligne n'entre dans `acknowledgements` : ni
  phrase validée, ni adresse IP du client. La ligne nomme l'admin qui a
  déposé, avec son adresse et son nom figés. Le journal d'audit reçoit
  `document.signed_copy_added`, `acceptance.signed_copy_added` ou
  `amendment.signed_copy_added`, écrit **dans la transaction** du dépôt, avec
  l'IP de l'admin, la date de signature, le canal et l'empreinte.
- **Remplacement** d'un fichier erroné : un nouveau dépôt qui remplace le
  précédent, avec un motif d'au moins 10 caractères. L'ancien reste en base,
  au dossier de preuve et à l'écran de l'agence, marqué « remplacé » avec le
  motif. Seuls le fichier et la note changent ; la date de signature, le canal
  et l'issue restent ceux du premier dépôt. Le client ne voit plus que le
  nouveau : l'ancien a pu être le fichier d'un autre client. Pour la même
  raison, le fichier remplacé ne s'ouvre plus qu'avec `documents.manage`.
- **Fichier d'un autre client** (décision 16) : au remplacement, l'admin peut
  cocher « ce fichier concerne un autre client ». Le fichier remplacé quitte
  alors le disque, après la validation de la transaction, et son nom et la
  note partent avec lui. Sa ligne reste, avec ses dates, son empreinte et le
  motif (porté par la ligne qui la remplace), marquée « fichier effacé : pièce
  d'un autre client » (`file_erased_at`) ; `signed_copy.file_erased` entre au
  journal, avec l'empreinte et l'IP de l'admin. La garde n'admet l'effacement
  qu'une fois, dans la transaction du remplacement : il ne se fait pas après
  coup, et rien ne revient. Le téléchargement rend 410 `SIGNED_COPY_ERASED`,
  le dossier de preuve garde la ligne sans le fichier, l'export RGPD la
  signale. Si le disque refuse l'effacement, ou si le serveur s'arrête
  entre la validation et l'effacement, le fichier n'est plus jamais servi,
  et la purge quotidienne le retire encore (`ListErasedSignedCopyKeys`).
  L'écran demande de ne pas nommer l'autre client dans le motif, qui reste
  au dossier de ce client ; le journal de l'effacement ne le recopie pas.
- **Lecture** : les droits de l'original. L'exemplaire d'un devis, d'un
  contrat, d'une cession ou d'un avenant demande `budgets.read` ; celui d'un
  cahier des charges, d'un DPA ou d'un PV, `documents.read`. Sans
  `budgets.read`, l'écran de ces pièces chiffrées montre qu'un exemplaire
  existe, sans son nom de fichier, sa note ni ses motifs, qui peuvent citer un
  montant.
- **Portail** : le client voit l'exemplaire en vigueur à côté de l'original,
  avec la mention « Signé le …, reçu par e-mail », et le télécharge
  (`portal.signed_copy_downloaded` au journal). Aucun e-mail ne part au client,
  ni au dépôt ni en reçu.
- **Notifications** : les mêmes qu'une décision du portail
  (`document_accepted`, `acceptance_decided`, `amendment_decided`), à l'équipe
  du projet, sans l'admin qui dépose ; la charge utile porte `signed_copy`, et
  la cloche dit « exemplaire signé hors plateforme ». Un complément ou un
  remplacement ne notifie pas.
- **En ajout seul**, avec la garde des accusés : seule la clé vers le compte
  de l'admin se remet à nul quand il disparaît, et le fichier d'un autre
  client s'efface au remplacement (ci-dessus). L'effacement RGPD le déclare
  (`piilot.evidence_purge`).

---

## 2. Étapes bloquées : le contrôle à un seul endroit

### Où le mettre

Le statut d'un projet s'écrit aujourd'hui par `CreateProject`,
`UpdateProject` et l'import CSV (`data_import_projects.go`). Demain s'y
ajouteront peut-être d'autres chemins : actions en masse en 1.12, connecteur
Claude en écriture. Un contrôle en Go oblige chaque chemin à penser à
l'appeler. Je propose de faire comme les compteurs, dont la règle tient en un
seul endroit qu'aucun chemin d'écriture ne peut oublier :

```sql
-- Ce qui manque pour qu'un projet se trouve dans l'etape `stage`.
-- Une seule definition, lue par le declencheur (qui bloque) et par l'ecran
-- (qui affiche la liste). Les arguments sont les valeurs a venir : un
-- passage qui pose en meme temps le statut et la reponse sur les donnees
-- personnelles se juge sur les deux, et un projet pas encore cree aussi.
CREATE FUNCTION project_stage_missing(target uuid, internal boolean, personal boolean, stage text)
RETURNS text[] LANGUAGE sql STABLE AS $$
    SELECT CASE
        WHEN internal OR stage NOT IN ('production', 'livre', 'hebergement') THEN '{}'::text[]
        ELSE array_remove(ARRAY[
            CASE WHEN NOT project_document_accepted(target, 'devis') THEN 'devis' END,
            CASE WHEN NOT project_document_accepted(target, 'cahier_des_charges') THEN 'cahier_des_charges' END,
            CASE WHEN personal IS NULL THEN 'donnees_personnelles'
                 WHEN personal AND NOT project_document_accepted(target, 'dpa') THEN 'dpa' END,
            CASE WHEN stage IN ('livre', 'hebergement') AND NOT project_acceptance_granted(target) THEN 'pv_recette' END
        ], NULL)
    END;
$$;
```

- `project_document_accepted(project, kind)` : il existe un document de ce
  type, non supprimé, dont la **version courante** porte un accusé
  « accepté ». Publier une nouvelle version d'un devis accepté le fait donc
  repasser à « à accepter ». Un projet déjà en production y reste, mais une
  nouvelle entrée en production exigera la nouvelle version.
- `project_acceptance_granted(project)` : le **dernier PV émis** du projet est
  **clos** (`closed_at` posé). Sans réserves ou tacite, il l'est dès sa date ;
  avec réserves, à la levée de la dernière (décision 3). Un PV en attente,
  refusé ou dont des réserves restent ouvertes bloque.
- `personal_data` non renseigné bloque l'entrée en production (décision 5) :
  la question se pose dès le cadrage.
- Le contrôle s'applique à **tous les projets**, y compris ceux qui sont en
  cours le jour de la mise en service (décision 4). Un projet déjà en
  production sans PV passera en « livré » par une dérogation motivée.
- `livre` et `hebergement` exigent aussi le devis et le cahier des charges.
  On ne contourne donc pas la production en passant de `cadrage` à `livre`.
  `hebergement` est gardé comme `livre`, sinon `production → hebergement`
  sauterait le PV.

```sql
CREATE FUNCTION projects_stage_gate() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    missing text[];
BEGIN
    -- Ni le statut ni le caractere interne n'ont bouge : rien a controler.
    -- Un projet qui redevient client dans une etape gardee est controle comme
    -- une entree dans cette etape : sinon, cocher « interne » le temps de
    -- changer d'etape suffirait a passer.
    IF TG_OP = 'UPDATE' AND NEW.status = OLD.status
       AND NOT (OLD.is_internal AND NOT NEW.is_internal) THEN
        RETURN NEW;
    END IF;

    missing := project_stage_missing(NEW.id, NEW.is_internal, NEW.personal_data, NEW.status);
    IF cardinality(missing) = 0
       OR current_setting('piilot.stage_override', true) = NEW.id::text THEN
        RETURN NEW;
    END IF;

    RAISE EXCEPTION USING
        ERRCODE = 'PI409',
        MESSAGE = 'stage_blocked',
        DETAIL  = array_to_string(missing, ',');
END;
$$;

CREATE TRIGGER projects_stage_gate
BEFORE INSERT OR UPDATE OF status, is_internal ON projects
FOR EACH ROW EXECUTE FUNCTION projects_stage_gate();
```

- **Côté Go**, le dépôt traduit le SQLSTATE `PI409` en
  `domain.ErrStageBlocked` : 409, code `STAGE_BLOCKED`,
  `details: {status, missing: [...]}`. Le front affiche la liste à partir des
  codes, jamais du message.
- **Passer outre.** Il faut `documents.manage` et un motif d'au moins 10
  caractères. L'usecase fait tout dans une transaction :
  1. calcul de `project_stage_missing` ;
  2. insertion dans `project_stage_overrides` ;
  3. `set_config('piilot.stage_override', <id du projet>, true)`, qui ne vaut
     que pour la transaction et que pour ce projet ;
  4. écriture du statut.

  Le journal d'audit reçoit `project.stage_override` par la table
  `auditRules`.
- **Import CSV.** Un projet importé dans une étape gardée reçoit une
  dérogation au motif « Import CSV n° … » (les huit premiers caractères de
  l'identifiant de l'import), écrite par l'import lui-même, au nom de qui l'a
  lancé. Les projets historiques passent, et la trace reste. L'import fixe
  l'identifiant du projet avant l'insertion, pour que le réglage puisse le
  désigner ; la création par le formulaire fait de même.
- **Ce qui ne bloque jamais** : les projets internes, les passages vers
  `cadrage` ou `attente`, la cession de droits (aucun type n'est exigé en
  dehors du devis, du cahier des charges, du DPA et du PV).

**Inconvénient assumé** : une règle métier en plpgsql, alors que `domain` ne
connaît pas le SQL. Elle tient en une trentaine de lignes, les tests
d'intégration la couvrent contre une vraie base, et c'est le choix que le
projet a déjà fait pour tous ses invariants inter-tables.

---

## 3. Permissions

| Code | Libellé | admin | team | client |
|---|---|:-:|:-:|:-:|
| `documents.read` | Consulter les documents de projet | ✓ | ✓ | ✓ (ses projets, publiés seulement) |
| `documents.write` | Déposer et publier des documents, émettre PV et avenants | ✓ | ✓ | — |
| `documents.acknowledge` | Accuser réception, signer un PV, répondre à un avenant | ✓ (sans effet) | — | ✓ |
| `documents.manage` | Régler la recette, passer outre une étape, déposer et remplacer les exemplaires signés (1.7.2), exporter le dossier de preuve | ✓ | — | — |

Et la permission existante **`budgets.read`** (admin), qui porte D1 :

- lire et fixer le montant d'un avenant, et donc l'émettre ;
- **ouvrir le fichier** d'un devis, d'un contrat ou d'une cession de droits,
  et en déposer. L'équipe voit qu'ils existent et où ils en sont, pas leur
  contenu chiffré (décision 6) ;
- lire `hours_added` d'un avenant, et reporter un avenant sur le projet.

`documents.acknowledge` est accordée au rôle client, et à `admin` comme
toutes les permissions (c'est la règle de l'écran des rôles). Elle n'a d'effet
que sous `/client`, derrière `RequireRole("client")` : un compte de l'agence
ne peut pas accepter à la place du client, même en se l'attribuant.
`documents.manage` rejoint les permissions réservées à `admin` (`adminOnly`).

---

## 4. Routes par écran

Toutes sous `/api/v1`. Le contrat OpenAPI est écrit d'abord. Listes paginées
`{items, total, page, page_size}`, ou bornées par un `LIMIT` explicite quand
l'écran n'en montre qu'une partie.

### Back-office

| Écran | Route | Permission | Ce qu'elle rend ou fait |
|---|---|---|---|
| **Onglet Documents du projet** `/pm/projets/$id/documents` | `GET /admin/projects/:id/documents?page=` | `documents.read` | Étape : manques pour `production` et pour `livre` (fonction SQL), état de `personal_data`, dérogations passées. Documents paginés, avec la version courante et ses accusés. 20 derniers PV, 20 derniers avenants (montant retiré sans `budgets.read`) |
| | `POST /admin/projects/:id/documents` (multipart) | `documents.write` (+ `budgets.read` pour un type commercial) | Crée le document et son premier brouillon |
| | `GET /admin/projects/:id/documents/evidence` | `documents.manage` | Dossier de preuve en zip, écrit en flux (`archive/zip`) : PDF publiés, accusés, contenus de PV et d'avenants, relances, dérogations, exemplaires signés (un fichier effacé, pièce d'un autre client, n'y figure que par sa ligne), plus un `MANIFEST.json` des empreintes. Inscrit au journal |
| **Panneau d'un document** (`?document=` dans l'URL de l'onglet) | `GET /admin/documents/:id` | `documents.read` | Document, versions (50 dernières), accusés par version (IP et agent pour l'admin seulement) |
| | `PATCH /admin/documents/:id` | `documents.write` | Titre ; `expects` tant que rien n'est publié |
| | `DELETE /admin/documents/:id` | `documents.write` | Seulement sans version publiée |
| | `POST /admin/documents/:id/versions` (multipart) | `documents.write` | Nouveau brouillon (PDF, empreinte calculée au dépôt) |
| | `POST /admin/document-versions/:id/publish` | `documents.write` | Numérote, rend courante, avertit le client |
| | `DELETE /admin/document-versions/:id` | `documents.write` | Brouillon seulement |
| | `GET /admin/document-versions/:id/file` | `documents.read` (+ `budgets.read` si commercial) | Le PDF |
| **PV** `/pm/projets/$id/recettes/$reportId` | `POST /admin/projects/:id/acceptance-reports` | `documents.write` | Brouillon, conditions reprises des réglages |
| | `GET /admin/acceptance-reports/:id` | `documents.read` | PV, livrables, relances, décision, réserves avec l'état de leur ticket. Au brouillon : les livrables du projet à cocher |
| | `PATCH /admin/acceptance-reports/:id` | `documents.write` | Brouillon : titre, notes, livrables, conditions |
| | `POST /admin/acceptance-reports/:id/issue` | `documents.write` | Émission (409 sans destinataire) |
| | `DELETE /admin/acceptance-reports/:id` | `documents.write` | Brouillon seulement |
| **Fiche ticket** (évolution) | `GET /admin/tickets/:id` | `tickets.read` | Ajoute `amendments` (numéro, titre, état ; montant selon `budgets.read`) |
| | `POST /admin/tickets/:id/amendments` | `documents.write` | Brouillon d'avenant |
| **Avenant** `/pm/projets/$id/avenants/$amendmentId` | `GET /admin/amendments/:id` | `documents.read` | Avenant, décision ; montant selon `budgets.read` |
| | `PATCH /admin/amendments/:id` | `documents.write` (+ `budgets.read` pour `amount_cents`) | Brouillon |
| | `POST /admin/amendments/:id/issue` | `documents.write` + `budgets.read` | Émission |
| | `POST /admin/amendments/:id/withdraw` | `documents.write` | Retrait d'un avenant émis sans réponse |
| | `POST /admin/amendments/:id/apply` | `projects.write` + `budgets.read` | Report des heures et des jours sur le projet ; 409 si l'avenant n'est pas accepté ou déjà reporté |
| | `DELETE /admin/amendments/:id` | `documents.write` | Brouillon seulement |
| **Changement d'étape** (en-tête du projet, paramètres) | `PATCH /admin/projects/:id` | `projects.write` (+ `documents.manage` si `stage_override_reason`) | Champs ajoutés : `stage_override_reason`, `personal_data`. 409 `STAGE_BLOCKED` avec les manques |
| | `POST /admin/projects` | idem | Même règle à la création |
| | `GET /admin/projects/:id` | `projects.read` | Ajoute `personal_data` et `client_actions_pending`. Les manques par étape sont dans l'onglet Documents (`stage`) et dans le 409 d'un passage refusé |
| **Liste des projets** | `GET /admin/projects` | `projects.read` | Ajoute `client_actions_pending` |
| **Exemplaires signés** (1.7.2) | `POST /admin/projects/:id/documents/signed` (multipart : original et exemplaire) | `documents.manage` (+ `budgets.read` pour un type commercial) | Document déjà signé : publié accepté, sans e-mail |
| | `POST /admin/document-versions/:id/signed-copy` (multipart) | `documents.manage` (+ `budgets.read` si commercial) | Brouillon publié et accepté, version en attente acceptée, ou complément |
| | `POST /admin/acceptance-reports/:id/signed-copy` (multipart + `outcome`, `reservations` en JSON, `reason`) | `documents.manage` | PV émis et décidé, décidé, ou complément |
| | `POST /admin/amendments/:id/signed-copy` (multipart) | `documents.manage` + `budgets.read` | Avenant émis et accepté, accepté, ou complément |
| | `POST /admin/signed-copies/:id/replacement` (multipart + `reason`, `other_client`) | `documents.manage` | Remplace un fichier erroné ; avec `other_client=true`, efface l'ancien (pièce d'un autre client) ; 409 `SIGNED_COPY_REPLACED` sur un exemplaire déjà remplacé |
| | `GET /admin/signed-copies/:id/file` | `documents.read` (+ `budgets.read` si commercial ou avenant ; `documents.manage` si remplacé) | Le PDF, remplacés compris ; 410 `SIGNED_COPY_ERASED` pour un fichier effacé |
| **Paramètres > Documents** `/parametres/documents` | `GET`, `PUT /admin/documents/settings` (montée avant `/:id`) | `documents.manage` | Relances, délai de recette tacite, garantie. Le serveur refuse une relance à moins de 2 jours de l'échéance |

### Portail client

Chaque requête part du client de l'appelant, dans le SQL :
`p.client_id = <client de la session> AND NOT p.is_internal`, plus
`published_at IS NOT NULL`, `issued_at IS NOT NULL` ou
`withdrawn_at IS NULL` selon l'objet.

| Écran | Route | Permission | Ce qu'elle rend ou fait |
|---|---|---|---|
| **Tableau de bord** | `GET /client/dashboard` | `projects.read` | Les documents qui attendent un geste rejoignent les actions requises (`kind: document`) |
| **Fiche projet, onglet Documents** | `GET /client/projects/:id` | `projects.read` | La page sert déjà l'onglet Documents (fichiers partagés) : elle porte aussi `documents` (publiés, 100 au plus) et `documents_pending`. Un endpoint par vue : pas de route à part. Elle porte aussi `acceptance_reports` et `amendments` (émis seulement) |
| **Document** `/client/documents/$id` | `GET /client/documents/:id` | `documents.read` | Version courante, versions publiées antérieures, accusés de la version courante (qui, quand), phrases à afficher |
| | `GET /client/document-versions/:id/file` | `documents.read` | Le PDF (inscrit au journal, comme `/client/files/:id`) |
| | `POST /client/document-versions/:id/acknowledgements` `{decision, sha256}` | `documents.acknowledge` | 201 à la création, 200 quand l'accusé existait déjà (idempotent par compte) ; 409 `VERSION_CHANGED` si la version n'est plus la courante ou si l'empreinte diffère |
| **PV** `/client/recettes/$id` | `GET /client/acceptance-reports/:id` | `documents.read` | Contenu, livrables avec lien, échéance de la recette tacite, phrases |
| | `POST /client/acceptance-reports/:id/decision` `{outcome, reservations[], reason, sha256}` | `documents.acknowledge` | Accusé, réserves et tickets dans une seule transaction |
| **Avenant** `/client/avenants/$id` | `GET /client/amendments/:id` | `documents.read` | Avenant chiffré, ticket d'origine |
| | `POST /client/amendments/:id/decision` `{decision, reason, sha256}` | `documents.acknowledge` | Accusé |
| **Ticket** | `GET /client/tickets/:id` | `tickets.read` | Ajoute les avenants émis liés au ticket |
| **Exemplaire signé** (1.7.2) | `GET /client/signed-copies/:id/file` | `documents.read` | L'exemplaire en vigueur d'une pièce publiée ou émise du client ; un exemplaire remplacé rend 404 |

Le front a aussi un petit outil, **« Vérifier un fichier »**, sur le panneau
d'un document et sur la page du portail. Il calcule le SHA-256 d'un PDF dans
le navigateur (`crypto.subtle.digest`, sans envoi) et dit à quelle version il
correspond. C'est la réponse à un litige du type « le devis que j'ai n'est
pas celui-là ».

---

## 5. Tâches de fond

| Tâche | Fréquence | Ce qu'elle fait |
|---|---|---|
| **Recette** (`StartAcceptanceJob`) | 15 min | Pour chaque PV en attente (`SKIP LOCKED`, deux instances ne se gênent pas) : envoie la relance due (rang `reminders_sent + 1`, échéance `issued_at + reminder_days[rang]`), l'inscrit avec ses destinataires et met les compteurs à jour, dans la même transaction que la mise en file de l'e-mail. Puis déclare tacites les PV qui remplissent les conditions du § 1.3, ouvre la garantie, avertit l'équipe et informe le client. Elle écrit au journal `acceptance.tacit`, sans acteur |
| **Purge probatoire** | quotidienne | Au-delà de `EVIDENCE_RETENTION` (52 560 h, soit 6 ans, par défaut ; décision 2) : vide l'adresse, le nom, l'IP et l'agent des accusés, et les destinataires des relances, sous `piilot.evidence_purge`. Les empreintes, dates et décisions restent. Écrit au journal `evidence.purged`, avec des compteurs seulement |

Aucun e-mail ne part pendant une requête HTTP : tout passe par
`email_outbox`, comme aujourd'hui.

---

## 6. Journal d'audit, notifications, e-mails

**Journal** (table `auditRules`) :

| Route | Action |
|---|---|
| `POST /admin/document-versions/:id/publish` | `document.published` |
| `DELETE /admin/documents/:id` | `document.deleted` |
| `GET /admin/projects/:id/documents/evidence` | `export.document_evidence` |
| `GET /client/document-versions/:id/file` | `portal.document_downloaded` |
| `POST /client/document-versions/:id/acknowledgements` | `portal.document_acknowledged` (`decision`) |
| `POST /admin/acceptance-reports/:id/issue` | `acceptance.issued` |
| `POST /client/acceptance-reports/:id/decision` | `portal.acceptance_decided` (`outcome`) |
| `POST /admin/amendments/:id/issue` | `amendment.issued` |
| `POST /admin/amendments/:id/withdraw` | `amendment.withdrawn` |
| `POST /admin/amendments/:id/apply` | `amendment.applied` |
| `POST /admin/rgpd/erasures` (champ ajouté) | `rgpd.erasure_requested` (`evidence_override_reason`) |
| `POST /client/amendments/:id/decision` | `portal.amendment_decided` (`decision`) |
| `PATCH /admin/projects/:id` (`onlyIf: stage_override_reason`) | `project.stage_override` (`status`, `stage_override_reason`) |
| `PUT /admin/documents/settings` | `settings.documents_updated` |
| (tâches de fond) | `acceptance.tacit`, `evidence.purged` |
| `GET /client/signed-copies/:id/file` (1.7.2) | `portal.signed_copy_downloaded` |
| (service, dans la transaction du dépôt, 1.7.2) | `document.signed_copy_added`, `acceptance.signed_copy_added`, `amendment.signed_copy_added`, `signed_copy.replaced`, `signed_copy.file_erased` |

Le téléchargement d'un document par le client avant son acceptation est
ainsi tracé, sans être exigé.

**Notifications internes** (nouvelles valeurs de `notifications.kind`) :
`document_accepted`, `acceptance_decided`, `acceptance_tacit`,
`acceptance_closed`, `amendment_decided`. Elles vont à l'équipe du projet et
à qui a publié ou émis. Un simple « lu » ne notifie pas : il se voit dans
l'onglet. La contrainte `notifications_kind_check` se réécrit en entier à
chaque ajout. La migration qui l'étend reprend donc la liste complète en
vigueur, y compris `site_incident_opened` si la santé du site est fusionnée
avant.

**E-mails au client** : document publié en attente d'un geste, reçu
d'acceptation (§ Principes, 4), PV émis, relance n, PV réputé accepté, PV
clos, avenant émis, reçu de réponse à un avenant.

---

## 7. RGPD

**Export** (module de la 1.5)

- Sujet client : documents (PDF publiés et métadonnées), accusés, PV
  (contenu, décision, réserves, relances), avenants, dérogations, et
  exemplaires signés (1.7.2) : le fichier de chacun en vigueur ; pour un
  exemplaire remplacé, qui a pu être celui d'un autre client, une ligne
  réduite à ce qui le situe (pièce, date de signature, canal), sans fichier,
  qui dit si ce fichier a été effacé comme pièce d'un autre client
  (`file_erased_at`). Ni l'identité du salarié qui a déposé ni le motif d'un
  remplacement n'y figurent.
- Sujet compte : les accusés qu'il a donnés et les réserves qu'il a écrites.

**Conservation probatoire** (décisions 1 et 2). Une preuve est conservée
6 ans après sa date (`EVIDENCE_RETENTION`) : la prescription de 5 ans, plus
une marge. C'est une conservation pour la constatation et la défense de
droits en justice (art. 17-3-e). Est « sous conservation » un client qui a au
moins un accusé, un PV tacite ou un exemplaire signé (1.7.2, à la date de son
dépôt) de moins de 6 ans. Au-delà, la purge probatoire vide l'identité de
l'admin qui a déposé l'exemplaire, comme celle du client dans un accusé ; le
fichier signé, ses empreintes, ses dates et la décision restent, comme les
versions publiées.

**Effacement d'un compte** (anonymisation). Le compte est anonymisé comme
aujourd'hui. Ses accusés gardent l'adresse, le nom, l'IP et l'agent figés, et
les relances leurs destinataires, jusqu'à ce que la purge probatoire les vide.
Le parti est le même que pour `actor_email` dans le journal d'audit.

**Effacement d'un client** (suppression complète). Sans cette règle,
`DELETE FROM projects` emporterait le devis accepté, le PV et leurs accusés :
la preuve disparaîtrait au moment où le client part, c'est-à-dire souvent
quand un litige devient possible. Désormais :

- la demande (`POST /admin/rgpd/erasures`) est **refusée** pour un client
  sous conservation : 409 `EVIDENCE_RETAINED`, avec la date de fin de
  conservation. L'écran RGPD l'affiche et propose l'export ;
- l'admin peut **forcer** avec `evidence_override_reason` (au moins 10
  caractères). Le motif est gardé dans une colonne ajoutée à `rgpd_erasures`,
  et écrit au journal. Les comptes étant désactivés dès la demande, aucun
  accusé ne peut arriver pendant le délai de rétractation ;
- à l'exécution, l'effacement déclare `piilot.evidence_purge`, supprime
  explicitement les accusés avant les projets (clés en `NO ACTION`), relève
  les `storage_key` des versions de documents et les supprime du disque après
  le COMMIT, comme les autres fichiers. Depuis la 1.7.2, il supprime aussi
  les exemplaires signés avant les projets, et leurs fichiers, remplacés
  compris.

À reporter dans `docs/rgpd.md` avec le lot 1 : ce qui est conservé, pourquoi,
combien de temps, et le refus d'effacement.

---

## 8. Sécurité

- **Dépôt** : PDF seulement. `http.DetectContentType` doit rendre
  `application/pdf` et le contenu commencer par `%PDF-`. Limite
  `MAX_UPLOAD_MIB`, clé tirée au sort par `storage.Save`, nom de fichier
  nettoyé et tronqué. L'empreinte est calculée pendant l'écriture
  (`io.TeeReader` vers `sha256.New()`) : jamais reçue du client, jamais
  recalculée après coup sur un fichier qui aurait pu bouger.
- **Téléchargement** : `Content-Type: application/pdf`,
  `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`,
  `Content-Security-Policy: sandbox`.
- **Portail** : filtre sur le client de l'appelant dans chaque requête SQL,
  sans exception. Un identifiant d'un autre client rend 404, pas 403.
- **Accusés** : rôle client, permission, version courante, empreinte
  identique, projet non interne. Le portail renvoie aussi la phrase affichée :
  si le titre ou le nom du client a changé entre l'affichage et le clic, la
  phrase composée par le serveur diffère et la réponse est 409. L'IP vient de
  la même source que le journal d'audit (proxys de confiance) : derrière un
  proxy qui ajoute à un `X-Forwarded-For` fourni par le client, elle ne serait
  pas fiable, ce qui dépend du déploiement.
- **Réaffectation** : un projet qui porte un document publié ou un accusé ne
  change pas de client (déclencheur, 409 `PROJECT_CLIENT_LOCKED`). Sinon, le
  nouveau client lirait les pièces et les accusés de l'ancien.
- **Nom de fichier** : sans chemin, sans caractère de contrôle ni de format
  Unicode, et toujours terminé par `.pdf`.
- **Montants** : retirés de la réponse côté serveur, jamais seulement masqués
  à l'écran.
- **Exemplaires signés** (1.7.2) : `documents.manage`, redit par le service ;
  même contrôle du PDF que les documents (contenu, taille, nom, empreinte à
  l'écriture). Le portail ne sert que l'exemplaire en vigueur d'une pièce de
  son client.
- **Immutabilité** : gardes sur les versions publiées, les PV et avenants
  émis, les accusés et les exemplaires signés. Les dates de lecture et
  d'acceptation ne s'écrivent que depuis le déclencheur des accusés ou celui
  des exemplaires signés ; la version courante est toujours une
  version publiée du même document ; un accusé porte le projet et l'empreinte
  de sa version, vérifiés à l'insertion. Sortie unique :
  `piilot.evidence_purge`, posé par l'effacement RGPD et la purge probatoire.
  L'effacement revérifie la conservation à son exécution, pour un accusé
  arrivé pendant le délai de rétractation.
- Pas de nouvelle surface publique : aucune route sous `/public`. Les outils
  du connecteur Claude (D14) rappellent les routes de l'agence ci-dessus, sans
  chemin à part ni garde de moins : dépôt et brouillons d'abord, publication
  et émission confirmées par l'utilisateur ensuite.

---

## 9. Découpage en lots

Un lot = une pull request : migration, contrat OpenAPI, API, front, tests.
Chacun se livre seul et laisse l'application cohérente.

### Lot 1 — Documents déposés

- Migration : les quatre permissions, `project_documents`,
  `project_document_versions`, `acknowledgements` (cible document seulement),
  gardes, `client_actions_pending` et `portal_actions_pending`, leurs
  déclencheurs.
- API : routes du § 4 pour les documents (admin et portail), dossier de
  preuve, règles d'audit, e-mails de publication et de reçu, notification
  `document_accepted`. RGPD : export, refus d'effacement d'un client sous
  conservation (et son forçage motivé), relevé des clés de fichiers,
  purge probatoire, mise à jour de `docs/rgpd.md`.
- Front : onglet Documents, panneau d'un document, onglet et page Document du
  portail, compteur « en attente du client », outil de vérification.
- Tests : intégration (immutabilité, unicité des accusés, 409 sur empreinte
  changée, filtre par client, devis, contrat et cession invisibles de `team`,
  effacement refusé sous conservation, purge au-delà de 6 ans) et bout en bout
  « acceptation d'un document ».
- **Terminé quand** un client accepte un devis depuis le portail, reçoit son
  reçu, et l'agence voit l'accusé horodaté avec l'empreinte.

### Lot 2 — PV de recette

- Migration : `document_settings`, `acceptance_reports`, items, réserves,
  relances, cible PV dans `acknowledgements`, garantie sur `projects`,
  déclencheur sur `tickets`.
- API : routes PV (admin et portail), `GET` et `PUT /admin/documents/settings`,
  tâche de fond, tickets créés depuis les réserves, étiquette « sous
  garantie » ou « facturable » dans les listes et fiches de tickets.
- Front : écran PV (brouillon, émis, décidé), page PV du portail avec saisie
  des réserves, Paramètres > Documents.
- Tests : intégration (tacite au bon moment et pas avant, pas de tacite sans
  destinataire, clôture à la levée de la dernière réserve, garantie) et bout
  en bout « PV de recette ».
- **Terminé quand** un PV avec réserves crée ses tickets et se clôt tout seul
  quand le dernier est terminé, et qu'un PV sans réponse devient tacite après
  ses relances.

### Lot 3 — Étapes bloquées

- Migration : `personal_data`, `project_document_accepted`,
  `project_acceptance_granted`, `project_stage_missing`, déclencheur,
  `project_stage_overrides`.
- API : traduction du SQLSTATE en 409, dérogation dans `PATCH` et `POST`
  projets, dérogation automatique à l'import, `stage_missing` sur la fiche.
- Front : question « données personnelles » dans les paramètres du projet,
  dialogue de blocage avec la liste des manques et, pour l'admin, le champ
  motif ; dérogations visibles dans l'onglet Documents.
- Tests : intégration sur chaque chemin d'écriture du statut (création,
  modification, import, bascule « interne »), PV avec réserves ouvertes qui
  bloque « livré », et bout en bout « passage d'étape bloqué ».
- **Terminé quand** aucun chemin ne fait passer un projet client en
  production sans devis ni cahier des charges acceptés, ni en livré sans PV
  clos, sauf par une dérogation motivée.

### Lot 4 — Avenant

- Migration : `project_amendments`, cible avenant dans `acknowledgements`.
- API : routes avenant, ajout à la fiche ticket (admin et portail), montant
  et heures sous `budgets.read`, report sur le projet, e-mails, notification.
- Front : bouton « Rédiger un avenant » sur un ticket évolution, écran
  avenant avec le report en un clic, page avenant du portail.
- Tests : intégration (montant et heures absents de toute réponse pour
  `team`, émission refusée sans montant ni `budgets.read`, ticket non
  évolution refusé, report unique et réservé à un avenant accepté).
- **Terminé quand** un client accepte sur le portail un avenant chiffré ouvert
  depuis son ticket, et qu'un compte `team` n'en a jamais vu le montant.

Les lots 1 et 2 ne bloquent rien. Le lot 3 bloque : il passe après les deux
premiers, pour que l'équipe puisse satisfaire les conditions dès que le
blocage existe.

---

## Hors périmètre et non retenu

- **Prestataire de signature, horodatage qualifié (RFC 3161)** : écartés par
  D9. Le reçu par e-mail donne au client une copie indépendante de
  l'empreinte, sans dépendance.
- **PDF générés pour le PV et l'avenant** : il faudrait une bibliothèque.
  La page s'imprime depuis le navigateur, et la preuve repose sur le contenu
  conservé en octets et son empreinte.
- **PV signé sur papier** : traité en 1.7.2 par l'exemplaire signé (§ 1.7),
  qui remplace le contournement d'origine (scan déposé en « autre » et
  dérogation motivée).
- **Relance manuelle immédiate**, **écran transverse** « documents en
  attente », **événements** CRM, Discord ou connecteur Claude pour ces
  objets : plus tard, si le besoin se confirme.
- **Facturation de l'avenant** : hors de Piilot.
- **Report automatique d'un avenant accepté** sur le budget ou l'échéance :
  écarté au profit du report en un clic (décision 8).
- **Comptes « signataires »** : tout compte du portail engage le client
  (décision 7), ce que les CGV doivent dire.

---

## Décisions

Tranchées par Maxence le 27 novembre 2026.

| # | Question | Décision |
|---|---|---|
| 1 | Quand un client demande l'effacement de ses données, faut-il effacer aussi ses devis acceptés, ses PV et leurs accusés ? | Non. L'effacement est refusé pendant la conservation ; l'admin peut forcer avec un motif (§ 7) |
| 2 | Combien de temps garder ces preuves ? | 6 ans après l'accusé, puis anonymisation par la purge probatoire (§ 5) |
| 3 | Un projet peut-il passer en « livré » tant que des réserves ne sont pas levées ? | Non. « Livré » attend la clôture du PV (§ 2) |
| 4 | Le contrôle s'applique-t-il aux projets déjà en cours ? | Oui, à tous, avec dérogation au cas par cas |
| 5 | Un projet sans réponse sur les données personnelles peut-il passer en production ? | Non, la réponse est exigée |
| 6 | L'équipe peut-elle ouvrir le devis, le contrat et la cession de droits ? | Non, elle voit seulement leur état : les trois portent des montants |
| 7 | Tout compte du portail peut-il engager le client ? | Oui, sans drapeau « signataire » |
| 8 | Que deviennent le budget et l'échéance quand un avenant est accepté ? | L'admin les reporte en un clic (§ 1.4) |
| 9 | Les valeurs par défaut conviennent-elles ? | Oui : relances à J+5 et J+10, recette tacite à J+15, garantie de 3 mois |
| 10 | Un PV accepté valide-t-il les livrables qu'il recette ? (1.7.1) | Oui, à la clôture du PV ; une version en « retours » le reste, et l'écran le signale (§ 1.3) |
| 11 | L'admin peut-il déposer l'exemplaire signé hors plateforme d'un document, d'un PV ou d'un avenant ? (1.7.2, 1er décembre 2026) | Oui, l'admin seulement (`documents.manage`), à côté de l'original ; le dépôt vaut décision, sans e-mail au client (§ 1.7) |
| 12 | Quelle date pour la décision ? (1.7.2) | La date de signature saisie, pas celle du dépôt |
| 13 | Une pièce déjà acceptée sur le portail, ou un PV réputé accepté, reçoit-elle un exemplaire ? (1.7.2) | Oui, en complément, sans changer la décision ; une pièce refusée ou retirée le refuse (409) |
| 14 | Un fichier déposé par erreur se remplace-t-il ? (1.7.2) | Oui, avec un motif d'au moins 10 caractères ; l'ancien reste visible, marqué « remplacé » |
| 15 | Émettre un PV ou un avenant avec son exemplaire exige-t-il un compte du portail ? (1.7.2) | Non : aucun e-mail ne part |
| 16 | Un fichier remplacé parce qu'il était la pièce d'un autre client reste-t-il ? (1.7.2, 2 décembre 2026) | Non : « Effacer le fichier, garder la trace ». L'admin coche « ce fichier concerne un autre client » au remplacement ; le fichier quitte le disque, la ligne reste avec sa date, son empreinte et le motif, et l'effacement entre au journal (§ 1.7) |

### Préalables côté agence, hors code

Les conditions générales de l'agence doivent porter, avant la mise en
service :

- la convention de preuve : l'acceptation depuis le portail vaut signature ;
- la clause de recette tacite, avec les délais de la décision 9 ;
- le fait que tout compte du portail ouvert par le client l'engage
  (décision 7) ;
- les conditions de la cession de droits.

La durée de conservation de 6 ans est à faire confirmer par le conseil de
l'agence.
