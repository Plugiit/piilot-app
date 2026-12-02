-- Documents de projet : les PDF rediges ailleurs, leurs versions et les
-- accuses du client. Voir docs/documents-de-projet.md.
--
-- L'etat d'un document n'est pas une colonne : brouillon tant qu'aucune
-- version n'est publiee, puis lu ou accepte selon les horodatages de sa
-- version courante, tenus par declencheur depuis les accuses.

-- name: GetProjectForDocuments :one
-- Le projet qui recoit un document : il doit exister, et son client sert a
-- prevenir les comptes du portail.
SELECT p.id, p.name, p.is_internal, p.client_id, p.client_actions_pending, c.name AS client_name
FROM projects p
JOIN clients c ON c.id = p.client_id
WHERE p.id = sqlc.arg('id') AND p.deleted_at IS NULL;

-- name: CreateProjectDocument :one
INSERT INTO project_documents (project_id, kind, title, expects, created_by)
VALUES (sqlc.arg('project_id'), sqlc.arg('kind'), sqlc.arg('title'), sqlc.arg('expects'), sqlc.narg('created_by'))
RETURNING id;

-- name: CreateDocumentVersion :one
-- Un brouillon : ni numero ni date de publication.
INSERT INTO project_document_versions (document_id, filename, content_type, size_bytes, storage_key, sha256, uploaded_by)
VALUES (
    sqlc.arg('document_id'), sqlc.arg('filename'), sqlc.arg('content_type'), sqlc.arg('size_bytes'),
    sqlc.arg('storage_key'), sqlc.arg('sha256'), sqlc.narg('uploaded_by')
)
RETURNING id;

-- name: LockProjectDocument :one
-- Verrou du document le temps d'un geste : numeroter une version et la rendre
-- courante ne se font pas en deux transactions concurrentes.
SELECT d.id, d.project_id, d.kind, d.title, d.expects, d.current_version_id
FROM project_documents d
JOIN projects p ON p.id = d.project_id AND p.deleted_at IS NULL
WHERE d.id = sqlc.arg('id') AND d.deleted_at IS NULL
FOR UPDATE OF d;

-- name: UpdateProjectDocument :one
UPDATE project_documents
SET title = coalesce(sqlc.narg('title')::text, title),
    expects = coalesce(sqlc.narg('expects')::text, expects),
    updated_at = now()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL
RETURNING id;

-- name: SoftDeleteProjectDocument :execrows
-- Seulement un brouillon : un document publie, le declencheur le refuserait
-- de toute facon, mais la requete ne le tente meme pas.
UPDATE project_documents
SET deleted_at = now(), updated_at = now()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL AND current_version_id IS NULL;

-- name: DeleteDocumentDrafts :many
-- Les brouillons d'un document, et la cle de leur fichier a retirer du disque.
DELETE FROM project_document_versions
WHERE document_id = sqlc.arg('document_id') AND published_at IS NULL
RETURNING storage_key;

-- name: GetDocumentVersion :one
-- Une version et ce qu'il faut savoir de son document pour la servir.
SELECT
    v.id, v.document_id, v.numero, v.filename, v.content_type, v.size_bytes, v.storage_key, v.sha256,
    v.created_at, v.published_at, v.first_read_at, v.accepted_at,
    d.project_id, d.kind, d.title, d.expects, d.current_version_id
FROM project_document_versions v
JOIN project_documents d ON d.id = v.document_id AND d.deleted_at IS NULL
JOIN projects p ON p.id = d.project_id AND p.deleted_at IS NULL
WHERE v.id = sqlc.arg('id');

-- name: NextDocumentVersionNumero :one
-- A appeler sous le verrou du document.
SELECT (coalesce(max(numero), 0) + 1)::integer AS numero
FROM project_document_versions
WHERE document_id = sqlc.arg('document_id');

-- name: PublishDocumentVersion :execrows
UPDATE project_document_versions
SET numero = sqlc.arg('numero'), published_at = now(), published_by = sqlc.narg('published_by')
WHERE id = sqlc.arg('id') AND published_at IS NULL;

-- name: SetProjectDocumentCurrentVersion :exec
UPDATE project_documents
SET current_version_id = sqlc.arg('version_id'), updated_at = now()
WHERE id = sqlc.arg('id');

-- name: DeleteDraftVersion :one
-- Un brouillon seulement ; rend la cle du fichier a retirer du disque.
DELETE FROM project_document_versions
WHERE id = sqlc.arg('id') AND published_at IS NULL
RETURNING storage_key;

-- name: ListProjectDocuments :many
-- L'onglet Documents d'un projet : chaque document, sa version courante, qui
-- l'a acceptee, et s'il attend un brouillon. Les plus recents d'abord.
SELECT
    d.id,
    d.kind,
    d.title,
    d.expects,
    d.created_at,
    v.id            AS version_id,
    v.numero        AS version_numero,
    v.filename      AS version_filename,
    v.size_bytes    AS version_size_bytes,
    v.sha256        AS version_sha256,
    v.published_at  AS version_published_at,
    v.first_read_at AS version_first_read_at,
    v.accepted_at   AS version_accepted_at,
    coalesce(acc.actor_name, '')::text AS accepted_by,
    coalesce(to_char(sc.signed_on, 'YYYY-MM-DD'), '')::text AS signed_on,
    EXISTS (
        SELECT 1 FROM project_document_versions dv
        WHERE dv.document_id = d.id AND dv.published_at IS NULL
    ) AS has_draft
FROM project_documents d
LEFT JOIN project_document_versions v ON v.id = d.current_version_id
LEFT JOIN LATERAL (
    SELECT a.actor_name
    FROM acknowledgements a
    WHERE a.document_version_id = v.id AND a.decision = 'accepte'
    ORDER BY a.at
    LIMIT 1
) acc ON true
-- 1.7.2 : l'exemplaire signe hors plateforme de la version courante ; un
-- remplacement garde la date de signature.
LEFT JOIN LATERAL (
    SELECT s.signed_on
    FROM signed_copies s
    WHERE s.document_version_id = v.id
    ORDER BY s.created_at DESC
    LIMIT 1
) sc ON true
WHERE d.project_id = sqlc.arg('project_id') AND d.deleted_at IS NULL
ORDER BY d.created_at DESC, d.id
LIMIT sqlc.arg('page_size') OFFSET sqlc.arg('page_offset');

-- name: CountProjectDocuments :one
SELECT count(*) FROM project_documents
WHERE project_id = sqlc.arg('project_id') AND deleted_at IS NULL;

-- name: GetProjectDocument :one
-- Un document, son projet et son client, pour le panneau.
SELECT
    d.id, d.kind, d.title, d.expects, d.current_version_id, d.created_at,
    p.id AS project_id, p.name AS project_name,
    c.id AS client_id, c.name AS client_name
FROM project_documents d
JOIN projects p ON p.id = d.project_id AND p.deleted_at IS NULL
JOIN clients c ON c.id = p.client_id
WHERE d.id = sqlc.arg('id') AND d.deleted_at IS NULL;

-- name: ListDocumentVersions :many
-- Les versions d'un document, brouillon compris, de la plus recente a la plus
-- ancienne.
SELECT
    v.id, v.numero, v.filename, v.size_bytes, v.sha256, v.created_at,
    v.published_at, v.first_read_at, v.accepted_at,
    up.id AS uploader_id, up.firstname AS uploader_firstname, up.lastname AS uploader_lastname,
    up.avatar_url AS uploader_avatar_url,
    pb.id AS publisher_id, pb.firstname AS publisher_firstname, pb.lastname AS publisher_lastname,
    pb.avatar_url AS publisher_avatar_url
FROM project_document_versions v
LEFT JOIN users up ON up.id = v.uploaded_by AND up.deleted_at IS NULL
LEFT JOIN users pb ON pb.id = v.published_by AND pb.deleted_at IS NULL
WHERE v.document_id = sqlc.arg('document_id')
ORDER BY v.created_at DESC, v.id
LIMIT 50;

-- name: ListDocumentAcknowledgements :many
-- Les accuses des versions d'un document, dans l'ordre ou ils ont ete donnes.
SELECT a.id, a.document_version_id, a.decision, a.at, a.actor_name, a.actor_email, a.client_name,
       a.statement, a.content_sha256, a.ip, a.user_agent
FROM acknowledgements a
JOIN project_document_versions v ON v.id = a.document_version_id
WHERE v.document_id = sqlc.arg('document_id')
ORDER BY a.at, a.id
LIMIT 200;

-- name: ListDocumentNotificationRecipients :many
-- Qui prevenir quand le client accepte un document : les administrateurs,
-- l'equipe du projet et la personne qui a publie la version.
SELECT DISTINCT u.id
FROM users u
JOIN project_document_versions v ON v.id = sqlc.arg('version_id')::uuid
JOIN project_documents d ON d.id = v.document_id
LEFT JOIN project_members pm ON pm.project_id = d.project_id AND pm.user_id = u.id
WHERE u.deleted_at IS NULL
  AND u.disabled_at IS NULL
  AND u.role <> 'client'
  AND u.id <> sqlc.arg('actor_id')
  AND (u.role = 'admin' OR pm.user_id IS NOT NULL OR u.id = v.published_by);

-- Portail.
--
-- Comme toutes les requetes du portail, chacune part de l'appelant : son
-- compte, son role client, son client. Un brouillon, un document supprime ou
-- un projet interne n'existent pas pour lui.

-- name: PortalListProjectDocuments :many
-- Les documents publies d'un projet, deja verifie comme etant celui de
-- l'appelant.
SELECT
    d.id,
    d.kind,
    d.title,
    d.expects,
    v.id            AS version_id,
    v.numero        AS version_numero,
    v.filename      AS version_filename,
    v.size_bytes    AS version_size_bytes,
    v.sha256        AS version_sha256,
    v.published_at  AS version_published_at,
    v.first_read_at AS version_first_read_at,
    v.accepted_at   AS version_accepted_at
FROM project_documents d
JOIN project_document_versions v ON v.id = d.current_version_id
WHERE d.project_id = sqlc.arg('project_id') AND d.deleted_at IS NULL
ORDER BY v.published_at DESC, d.id
LIMIT 100;

-- name: PortalGetDocument :one
-- Un document publie d'un projet du client de l'appelant.
SELECT
    d.id, d.kind, d.title, d.expects, d.current_version_id,
    p.id AS project_id, p.name AS project_name,
    c.name AS client_name
FROM users u
JOIN projects p ON p.client_id = u.client_id AND p.deleted_at IS NULL AND NOT p.is_internal
JOIN clients c ON c.id = p.client_id
JOIN project_documents d ON d.project_id = p.id AND d.deleted_at IS NULL AND d.current_version_id IS NOT NULL
WHERE u.id = sqlc.arg('user_id')
  AND d.id = sqlc.arg('document_id')
  AND u.role = 'client'
  AND u.deleted_at IS NULL
  AND u.disabled_at IS NULL;

-- name: PortalListDocumentVersions :many
-- Les versions publiees d'un document, la courante en tete.
SELECT v.id, v.numero, v.filename, v.size_bytes, v.sha256, v.published_at, v.first_read_at, v.accepted_at
FROM project_document_versions v
WHERE v.document_id = sqlc.arg('document_id') AND v.published_at IS NOT NULL
ORDER BY v.numero DESC
LIMIT 50;

-- name: PortalListDocumentAcknowledgements :many
-- Qui, chez le client, a accuse quoi sur les versions d'un document.
SELECT a.document_version_id, a.decision, a.at, a.actor_name, a.user_id
FROM acknowledgements a
JOIN project_document_versions v ON v.id = a.document_version_id
WHERE v.document_id = sqlc.arg('document_id')
ORDER BY a.at, a.id
LIMIT 200;

-- name: PortalGetDocumentVersion :one
-- Une version publiee d'un document du client de l'appelant.
SELECT
    v.id, v.document_id, v.numero, v.filename, v.content_type, v.size_bytes, v.storage_key, v.sha256,
    v.published_at,
    d.project_id, d.kind, d.title, d.expects, d.current_version_id,
    c.id AS client_id, c.name AS client_name
FROM users u
JOIN projects p ON p.client_id = u.client_id AND p.deleted_at IS NULL AND NOT p.is_internal
JOIN clients c ON c.id = p.client_id
JOIN project_documents d ON d.project_id = p.id AND d.deleted_at IS NULL
JOIN project_document_versions v ON v.document_id = d.id AND v.published_at IS NOT NULL
WHERE u.id = sqlc.arg('user_id')
  AND v.id = sqlc.arg('version_id')
  AND u.role = 'client'
  AND u.deleted_at IS NULL
  AND u.disabled_at IS NULL;

-- name: LockDocumentForAck :one
-- Verrou du document le temps de l'accuse : une nouvelle version publiee au
-- meme moment attend, et l'accuse porte sur ce qui etait courant.
SELECT d.id, d.current_version_id
FROM project_documents d
WHERE d.id = sqlc.arg('id') AND d.deleted_at IS NULL
FOR UPDATE;

-- name: GetAcknowledgingUser :one
-- L'identite figee dans l'accuse : telle qu'elle est au moment du geste.
SELECT u.email::text AS email, btrim(u.firstname || ' ' || u.lastname)::text AS name
FROM users u
WHERE u.id = sqlc.arg('id') AND u.deleted_at IS NULL;

-- name: InsertAcknowledgement :one
-- Rien quand l'accuse existe deja : un second clic rend le premier.
INSERT INTO acknowledgements (
    project_id, document_version_id, decision, content_sha256, statement,
    user_id, actor_email, actor_name, client_id, client_name, ip, user_agent
) VALUES (
    sqlc.arg('project_id'), sqlc.arg('document_version_id'), sqlc.arg('decision'), sqlc.arg('content_sha256'),
    sqlc.arg('statement'), sqlc.arg('user_id'), sqlc.arg('actor_email'), sqlc.arg('actor_name'),
    sqlc.arg('client_id'), sqlc.arg('client_name'), sqlc.arg('ip'), sqlc.arg('user_agent')
)
ON CONFLICT (document_version_id, user_id, decision) WHERE document_version_id IS NOT NULL DO NOTHING
RETURNING id, at;

-- Dossier de preuve.

-- name: ListEvidenceVersions :many
-- Les versions publiees d'un projet, avec leur document : ce que le dossier
-- de preuve archive.
SELECT
    v.id, v.numero, v.filename, v.size_bytes, v.storage_key, v.sha256, v.published_at,
    d.id AS document_id, d.kind, d.title, d.expects
FROM project_document_versions v
JOIN project_documents d ON d.id = v.document_id
WHERE d.project_id = sqlc.arg('project_id') AND v.published_at IS NOT NULL
ORDER BY d.created_at, d.id, v.numero
LIMIT 1000;

-- name: ListEvidenceAcknowledgements :many
SELECT a.id, a.at, a.document_version_id, a.acceptance_report_id, a.amendment_id, a.decision, a.content_sha256, a.statement, a.input,
       a.actor_email, a.actor_name, a.client_name, a.ip, a.user_agent
FROM acknowledgements a
WHERE a.project_id = sqlc.arg('project_id')
ORDER BY a.at, a.id
LIMIT 10000;

-- Conservation.

-- name: PurgeAcknowledgementIdentities :execrows
-- Au-dela de la duree de conservation, l'accuse garde ce qu'il prouve
-- (empreinte, date, decision) et perd ce qui identifie la personne. A lancer
-- dans une transaction qui declare piilot.evidence_purge.
UPDATE acknowledgements
SET actor_email = '', actor_name = '', ip = '', user_agent = '', user_id = NULL
WHERE at < sqlc.arg('cutoff') AND (actor_email <> '' OR user_id IS NOT NULL);

-- name: LatestClientEvidence :one
-- La derniere preuve d'un client, accuse, PV repute accepte ou exemplaire
-- signe : la plus recente fixe la fin de la conservation. Aucune ligne quand il n'y en a pas.
SELECT e.at::timestamptz AS at
FROM (
    SELECT a.at
    FROM acknowledgements a
    JOIN projects p ON p.id = a.project_id
    WHERE p.client_id = sqlc.arg('client_id')
    UNION ALL
    SELECT r.decided_at
    FROM acceptance_reports r
    JOIN projects p ON p.id = r.project_id
    WHERE p.client_id = sqlc.arg('client_id') AND r.outcome = 'tacite'
    UNION ALL
    -- 1.7.2 : un exemplaire signe hors plateforme, a la date de son depot.
    SELECT s.created_at
    FROM signed_copies s
    JOIN projects p ON p.id = s.project_id
    WHERE p.client_id = sqlc.arg('client_id')
) e
ORDER BY e.at DESC
LIMIT 1;

-- name: EraseDeleteClientAcknowledgements :execrows
-- Avant les projets : les accuses n'ont pas de cascade. A lancer dans une
-- transaction qui declare piilot.evidence_purge.
DELETE FROM acknowledgements
WHERE project_id IN (SELECT p.id FROM projects p WHERE p.client_id = sqlc.arg('client_id')::uuid);

-- name: SetEvidencePurge :exec
-- Declare, pour la seule transaction en cours, que les gardes des preuves
-- peuvent laisser passer une suppression ou une anonymisation.
SELECT set_config('piilot.evidence_purge', 'on', true);
