-- Exemplaires signes hors plateforme (1.7.2) : deposes par l'admin a cote de
-- l'original, en ajout seul. Conception : docs/documents-de-projet.md, § 1.7.

-- name: InsertSignedCopy :one
-- Les controles de la cible (projet, empreinte, etat) sont refaits par le
-- declencheur signed_copies_check.
INSERT INTO signed_copies (
    project_id, document_version_id, acceptance_report_id, amendment_id, original_sha256,
    decision, input, signed_on, channel, note,
    filename, content_type, size_bytes, storage_key, sha256,
    uploaded_by, uploader_email, uploader_name, replaces_id, replace_reason
) VALUES (
    sqlc.arg('project_id'), sqlc.narg('document_version_id'), sqlc.narg('acceptance_report_id'),
    sqlc.narg('amendment_id'), sqlc.arg('original_sha256'),
    sqlc.narg('decision'), sqlc.arg('input'), sqlc.arg('signed_on'), sqlc.arg('channel'), sqlc.arg('note'),
    sqlc.arg('filename'), 'application/pdf', sqlc.arg('size_bytes'), sqlc.arg('storage_key'), sqlc.arg('sha256'),
    sqlc.arg('uploaded_by'), sqlc.arg('uploader_email'), sqlc.arg('uploader_name'),
    sqlc.narg('replaces_id'), sqlc.arg('replace_reason')
)
RETURNING id, created_at;

-- name: ListSignedCopies :many
-- La chaine des exemplaires d'une cible : les versions d'un document, un PV
-- ou un avenant (un seul des trois arguments est donne). Chaque ligne dit si
-- elle a ete remplacee, quand et pourquoi.
SELECT
    s.id, s.created_at, s.document_version_id, s.acceptance_report_id, s.amendment_id,
    s.decision, s.input, s.signed_on, s.channel, s.note,
    s.filename, s.size_bytes, s.sha256, s.uploaded_by, s.uploader_email, s.uploader_name,
    s.replaces_id, s.replace_reason, s.file_erased_at,
    n.created_at AS replaced_at, n.replace_reason AS replaced_reason
FROM signed_copies s
LEFT JOIN project_document_versions v ON v.id = s.document_version_id
LEFT JOIN signed_copies n ON n.replaces_id = s.id
WHERE v.document_id = sqlc.narg('document_id')::uuid
   OR s.acceptance_report_id = sqlc.narg('report_id')::uuid
   OR s.amendment_id = sqlc.narg('amendment_id')::uuid
ORDER BY s.created_at, s.id
LIMIT 200;

-- name: GetSignedCopy :one
-- Un exemplaire et ce qu'il faut savoir de sa cible pour le servir ou le
-- remplacer : le type du document (montants caches sans budgets.read), s'il
-- a deja ete remplace, et si son fichier a ete efface.
SELECT
    s.id, s.project_id, s.document_version_id, s.acceptance_report_id, s.amendment_id,
    s.original_sha256, s.signed_on, s.channel, s.filename, s.size_bytes, s.storage_key, s.sha256,
    s.file_erased_at,
    d.id AS document_id, d.kind AS document_kind,
    EXISTS (SELECT 1 FROM signed_copies n WHERE n.replaces_id = s.id) AS replaced
FROM signed_copies s
JOIN projects p ON p.id = s.project_id AND p.deleted_at IS NULL
LEFT JOIN project_document_versions v ON v.id = s.document_version_id
LEFT JOIN project_documents d ON d.id = v.document_id
WHERE s.id = sqlc.arg('id');

-- name: PortalGetSignedCopy :one
-- Un exemplaire en vigueur (non remplace) d'un projet du client de
-- l'appelant, sur une version publiee, un PV ou un avenant emis. Un fichier
-- remplace a pu etre depose par erreur : le client ne le voit jamais.
SELECT s.id, s.filename, s.size_bytes, s.storage_key
FROM users u
JOIN projects p ON p.client_id = u.client_id AND p.deleted_at IS NULL AND NOT p.is_internal
JOIN signed_copies s ON s.project_id = p.id
LEFT JOIN project_document_versions v ON v.id = s.document_version_id
LEFT JOIN project_documents d ON d.id = v.document_id
LEFT JOIN acceptance_reports r ON r.id = s.acceptance_report_id
LEFT JOIN project_amendments m ON m.id = s.amendment_id
WHERE u.id = sqlc.arg('user_id')
  AND s.id = sqlc.arg('id')
  AND u.role = 'client'
  AND u.deleted_at IS NULL
  AND u.disabled_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM signed_copies n WHERE n.replaces_id = s.id)
  AND s.file_erased_at IS NULL
  AND ((v.published_at IS NOT NULL AND d.deleted_at IS NULL)
    OR (r.issued_at IS NOT NULL AND r.deleted_at IS NULL)
    OR (m.issued_at IS NOT NULL AND m.deleted_at IS NULL));

-- name: ListEvidenceSignedCopies :many
-- Dossier de preuve : tous les exemplaires d'un projet, remplaces compris
-- (un fichier efface y reste comme ligne, sans fichier).
SELECT
    s.id, s.created_at, s.document_version_id, s.acceptance_report_id, s.amendment_id, s.original_sha256,
    s.decision, s.input, s.signed_on, s.channel, s.note, s.filename, s.size_bytes, s.storage_key, s.sha256,
    s.uploader_email, s.uploader_name, s.replaces_id, s.replace_reason, s.file_erased_at
FROM signed_copies s
WHERE s.project_id = sqlc.arg('project_id')
ORDER BY s.created_at, s.id
LIMIT 1000;

-- name: EraseSignedCopyFile :one
-- Le fichier remplace etait la piece d'un autre client : la ligne garde ses
-- dates, ses empreintes et le motif de son remplacement, et perd son nom de
-- fichier et sa note. La garde ne l'admet qu'une fois, dans la transaction du
-- remplacement ; le fichier quitte le disque apres sa validation.
UPDATE signed_copies
SET file_erased_at = now(), filename = '', note = ''
WHERE id = sqlc.arg('id') AND file_erased_at IS NULL
RETURNING storage_key;

-- name: ListErasedSignedCopyKeys :many
-- Les fichiers d'un autre client effaces au remplacement : la purge
-- quotidienne les retire encore du disque, sans effet s'ils sont partis. Un
-- echec du disque, ou un arret entre la validation du remplacement et
-- l'effacement, les y aurait laisses.
SELECT storage_key
FROM signed_copies
WHERE file_erased_at IS NOT NULL
ORDER BY file_erased_at DESC
LIMIT 1000;

-- name: PurgeSignedCopyUploaders :execrows
-- Au-dela de la duree de conservation, l'exemplaire garde ce qu'il prouve
-- (fichier, empreintes, dates, decision) et perd l'identite du salarie qui
-- l'a depose, comme un accuse perd celle du client. A lancer dans une
-- transaction qui declare piilot.evidence_purge.
UPDATE signed_copies
SET uploader_email = '', uploader_name = '', uploaded_by = NULL
WHERE created_at < sqlc.arg('cutoff') AND (uploader_email <> '' OR uploaded_by IS NOT NULL);

-- name: EraseDeleteClientSignedCopies :execrows
-- Avant les projets : les exemplaires n'ont pas de cascade. A lancer dans une
-- transaction qui declare piilot.evidence_purge. Une seule instruction : la
-- cle replaces_id, sans action, ne se verifie qu'a sa fin.
DELETE FROM signed_copies
WHERE project_id IN (SELECT p.id FROM projects p WHERE p.client_id = sqlc.arg('client_id')::uuid);

-- name: RgpdClientReplacedSignedCopyKeys :many
-- Effacement : les fichiers des exemplaires remplaces, que l'export ne
-- contient pas (RgpdClientFiles) mais que l'effacement retire aussi. Un
-- fichier deja efface y reste : le retirer encore est sans effet, et
-- rattrape un effacement du disque qui aurait echoue.
SELECT s.storage_key
FROM signed_copies s
WHERE s.project_id IN (SELECT p.id FROM projects p WHERE p.client_id = sqlc.arg('client_id')::uuid)
  AND EXISTS (SELECT 1 FROM signed_copies n WHERE n.replaces_id = s.id)
LIMIT 10000;
