-- Etapes bloquees : ce qui manque a un projet pour entrer dans une etape, et
-- les derogations. La regle vit dans project_stage_missing (migration 67) ;
-- ces requetes la lisent, elles ne la recopient pas.

-- name: StageMissingFor :one
-- Ce qui manquerait au projet dans l'etape `stage`, avec les valeurs a venir
-- du caractere interne et de la reponse sur les donnees personnelles. Vaut
-- aussi pour un projet pas encore cree : il n'a alors aucun document.
SELECT project_stage_missing(
    sqlc.arg('project_id')::uuid, sqlc.arg('internal')::boolean, sqlc.narg('personal')::boolean, sqlc.arg('stage')::text
)::text[] AS missing;

-- name: LockProjectStage :one
-- L'etat d'un projet que le passage va changer, verrouille le temps du geste.
SELECT status, is_internal, personal_data
FROM projects
WHERE id = sqlc.arg('id') AND deleted_at IS NULL
FOR UPDATE;

-- name: SetStageOverride :exec
-- Declare, pour la seule transaction en cours et pour ce seul projet, que le
-- controle des etapes le laisse passer. A appeler apres l'inscription du
-- motif.
SELECT set_config('piilot.stage_override', sqlc.arg('project_id')::text, true);

-- name: InsertStageOverride :exec
INSERT INTO project_stage_overrides (project_id, from_status, to_status, missing, reason, created_by, created_by_email)
SELECT sqlc.arg('project_id')::uuid, sqlc.arg('from_status')::text, sqlc.arg('to_status')::text, sqlc.arg('missing')::text[],
       sqlc.arg('reason')::text, u.id, u.email::text
FROM users u
WHERE u.id = sqlc.arg('created_by')::uuid;

-- name: InsertImportStageOverride :exec
-- La derogation d'un projet importe : son motif nomme l'import, son auteur
-- est qui l'a lance.
INSERT INTO project_stage_overrides (project_id, from_status, to_status, missing, reason, created_by, created_by_email)
SELECT sqlc.arg('project_id')::uuid, '', sqlc.arg('to_status')::text, sqlc.arg('missing')::text[],
       sqlc.arg('reason')::text, u.id, coalesce(u.email::text, '')
FROM imports i
LEFT JOIN users u ON u.id = i.created_by
WHERE i.id = sqlc.arg('import_id')::uuid;

-- name: GetProjectStage :one
-- L'etape d'un projet, pour l'onglet Documents : ce qui manque pour la
-- production et pour la livraison, et la reponse sur les donnees
-- personnelles.
SELECT
    p.status,
    p.is_internal,
    p.personal_data,
    project_stage_missing(p.id, p.is_internal, p.personal_data, 'production')::text[] AS missing_production,
    project_stage_missing(p.id, p.is_internal, p.personal_data, 'livre')::text[]      AS missing_delivery
FROM projects p
WHERE p.id = sqlc.arg('id') AND p.deleted_at IS NULL;

-- name: ListStageOverrides :many
-- Les derogations d'un projet, les plus recentes d'abord.
SELECT id, from_status, to_status, missing, reason, created_by_email, created_at
FROM project_stage_overrides
WHERE project_id = sqlc.arg('project_id')
ORDER BY created_at DESC, id
LIMIT 20;

-- name: ListEvidenceStageOverrides :many
-- Toutes les derogations d'un projet, pour le dossier de preuve.
SELECT id, from_status, to_status, missing, reason, created_by_email, created_at
FROM project_stage_overrides
WHERE project_id = sqlc.arg('project_id')
ORDER BY created_at, id
LIMIT 1000;
