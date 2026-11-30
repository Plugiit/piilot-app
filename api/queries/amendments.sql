-- Avenants : partis d'un ticket evolution, chiffres, emis, tranches par le
-- client, reportes sur le projet. Voir docs/documents-de-projet.md, § 1.4.
--
-- Le montant et les heures sont des donnees de budget (D1) : les requetes les
-- rendent, l'usecase les retire pour qui n'a pas budgets.read.

-- name: GetTicketForAmendment :one
SELECT t.id, t.numero, t.subject, t.description, t.tracker, t.client_visible, t.project_id, p.name AS project_name, p.is_internal
FROM tickets t
JOIN projects p ON p.id = t.project_id AND p.deleted_at IS NULL
WHERE t.id = sqlc.arg('id') AND t.deleted_at IS NULL;

-- name: LastReplaceableAmendment :one
-- Le dernier avenant retire ou refuse du ticket qu'aucun autre ne remplace
-- encore : le prochain brouillon le remplace.
SELECT m.id
FROM project_amendments m
WHERE m.ticket_id = sqlc.arg('ticket_id') AND (m.withdrawn_at IS NOT NULL OR m.outcome = 'refuse')
  AND NOT EXISTS (
      SELECT 1 FROM project_amendments n WHERE n.replaces_id = m.id AND n.deleted_at IS NULL
  )
ORDER BY m.created_at DESC
LIMIT 1;

-- name: CreateAmendment :one
INSERT INTO project_amendments (project_id, ticket_id, title, scope, replaces_id, created_by)
VALUES (sqlc.arg('project_id'), sqlc.arg('ticket_id'), sqlc.arg('title'), sqlc.arg('scope'),
        sqlc.narg('replaces_id'), sqlc.narg('created_by'))
RETURNING id;

-- name: GetAmendment :one
-- Un avenant, son projet, son client et son ticket.
SELECT sqlc.embed(m), p.name AS project_name, p.is_internal, p.hours_sold, p.due_on,
       c.id AS client_id, c.name AS client_name,
       t.numero AS ticket_numero, t.subject AS ticket_subject, t.client_visible AS ticket_client_visible
FROM project_amendments m
JOIN projects p ON p.id = m.project_id AND p.deleted_at IS NULL
JOIN clients c ON c.id = p.client_id
JOIN tickets t ON t.id = m.ticket_id
WHERE m.id = sqlc.arg('id') AND m.deleted_at IS NULL;

-- name: LockAmendment :one
SELECT *
FROM project_amendments
WHERE id = sqlc.arg('id') AND deleted_at IS NULL
FOR UPDATE;

-- name: UpdateAmendmentDraft :execrows
UPDATE project_amendments
SET title        = sqlc.arg('title'),
    scope        = sqlc.arg('scope'),
    amount_cents = sqlc.narg('amount_cents'),
    delay_days   = sqlc.arg('delay_days'),
    hours_added  = sqlc.narg('hours_added'),
    updated_at   = now()
WHERE id = sqlc.arg('id') AND issued_at IS NULL AND deleted_at IS NULL;

-- name: SoftDeleteAmendment :execrows
UPDATE project_amendments
SET deleted_at = now(), updated_at = now()
WHERE id = sqlc.arg('id') AND issued_at IS NULL AND deleted_at IS NULL;

-- name: NextAmendmentNumero :one
SELECT (coalesce(max(numero), 0) + 1)::integer AS numero
FROM project_amendments
WHERE project_id = sqlc.arg('project_id');

-- name: IssueAmendment :execrows
UPDATE project_amendments
SET numero         = sqlc.arg('numero')::integer,
    content        = sqlc.arg('content'),
    content_sha256 = sqlc.arg('content_sha256'),
    issued_at      = sqlc.arg('issued_at')::timestamptz,
    issued_by      = sqlc.narg('issued_by'),
    updated_at     = now()
WHERE id = sqlc.arg('id') AND issued_at IS NULL AND deleted_at IS NULL AND amount_cents IS NOT NULL;

-- name: WithdrawAmendment :execrows
UPDATE project_amendments
SET withdrawn_at = now(), updated_at = now()
WHERE id = sqlc.arg('id') AND issued_at IS NOT NULL AND outcome IS NULL AND withdrawn_at IS NULL;

-- name: MarkAmendmentApplied :execrows
UPDATE project_amendments
SET applied_at = now(), applied_by = sqlc.narg('applied_by'), updated_at = now()
WHERE id = sqlc.arg('id') AND outcome = 'accepte' AND applied_at IS NULL;

-- name: ApplyAmendmentToProject :one
-- Le report : les heures vendues s'ajoutent, l'echeance recule des jours de
-- l'avenant quand le projet en a une.
UPDATE projects
SET hours_sold = hours_sold + coalesce(sqlc.narg('hours_added')::numeric, 0),
    due_on     = CASE WHEN due_on IS NULL THEN NULL ELSE due_on + sqlc.arg('delay_days')::integer END,
    updated_at = now()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL
RETURNING hours_sold, due_on;

-- name: GetAmendmentDecision :one
SELECT a.id, a.at, a.decision, a.content_sha256, a.statement, a.input, a.user_id,
       a.actor_name, a.actor_email, a.client_name, a.ip, a.user_agent
FROM acknowledgements a
WHERE a.amendment_id = sqlc.arg('amendment_id');

-- name: ListProjectAmendments :many
-- Les vingt derniers avenants d'un projet, brouillons compris : l'onglet
-- Documents.
SELECT m.id, m.numero, m.title, m.amount_cents, m.issued_at, m.outcome, m.decided_at, m.withdrawn_at,
       m.applied_at, m.created_at, t.id AS ticket_id, t.numero AS ticket_numero
FROM project_amendments m
JOIN tickets t ON t.id = m.ticket_id
WHERE m.project_id = sqlc.arg('project_id') AND m.deleted_at IS NULL
ORDER BY m.created_at DESC, m.id
LIMIT 20;

-- name: ListTicketAmendments :many
-- Les avenants partis d'un ticket, pour sa fiche.
SELECT m.id, m.numero, m.title, m.amount_cents, m.issued_at, m.outcome, m.decided_at, m.withdrawn_at,
       m.applied_at, m.created_at
FROM project_amendments m
WHERE m.ticket_id = sqlc.arg('ticket_id') AND m.deleted_at IS NULL
ORDER BY m.created_at DESC, m.id
LIMIT 20;

-- name: ListAmendmentNotificationRecipients :many
-- Qui prevenir d'une reponse : les administrateurs, l'equipe du projet et qui
-- a emis l'avenant.
SELECT DISTINCT u.id
FROM users u
JOIN project_amendments m ON m.id = sqlc.arg('amendment_id')::uuid
LEFT JOIN project_members pm ON pm.project_id = m.project_id AND pm.user_id = u.id
WHERE u.deleted_at IS NULL
  AND u.disabled_at IS NULL
  AND u.role <> 'client'
  AND (u.role = 'admin' OR pm.user_id IS NOT NULL OR u.id = m.issued_by);

-- name: InsertAmendmentAcknowledgement :one
-- Rien quand la reponse existe deja : la premiere fait foi.
INSERT INTO acknowledgements (
    project_id, amendment_id, decision, content_sha256, statement, input,
    user_id, actor_email, actor_name, client_id, client_name, ip, user_agent
) VALUES (
    sqlc.arg('project_id'), sqlc.arg('amendment_id'), sqlc.arg('decision'), sqlc.arg('content_sha256'),
    sqlc.arg('statement'), sqlc.arg('input'), sqlc.arg('user_id'), sqlc.arg('actor_email'), sqlc.arg('actor_name'),
    sqlc.arg('client_id'), sqlc.arg('client_name'), sqlc.arg('ip'), sqlc.arg('user_agent')
)
ON CONFLICT (amendment_id) WHERE amendment_id IS NOT NULL DO NOTHING
RETURNING id, at;

-- Portail. Chaque requete part de l'appelant ; un brouillon ou un projet
-- interne n'existent pas pour lui.

-- name: PortalGetAmendment :one
SELECT sqlc.embed(m), p.name AS project_name, c.id AS client_id, c.name AS client_name,
       t.numero AS ticket_numero, t.subject AS ticket_subject, t.client_visible AS ticket_visible
FROM users u
JOIN projects p ON p.client_id = u.client_id AND p.deleted_at IS NULL AND NOT p.is_internal
JOIN clients c ON c.id = p.client_id
JOIN project_amendments m ON m.project_id = p.id AND m.issued_at IS NOT NULL AND m.deleted_at IS NULL
JOIN tickets t ON t.id = m.ticket_id
WHERE u.id = sqlc.arg('user_id')
  AND m.id = sqlc.arg('amendment_id')
  AND u.role = 'client'
  AND u.deleted_at IS NULL
  AND u.disabled_at IS NULL;

-- name: PortalListTicketAmendments :many
-- Les avenants emis d'un ticket deja verifie comme etant de l'appelant.
SELECT m.id, m.numero, m.title, m.amount_cents, m.issued_at, m.outcome, m.decided_at, m.withdrawn_at
FROM project_amendments m
WHERE m.ticket_id = sqlc.arg('ticket_id') AND m.issued_at IS NOT NULL AND m.deleted_at IS NULL
ORDER BY m.issued_at DESC, m.id
LIMIT 20;

-- name: PortalListProjectAmendments :many
SELECT m.id, m.numero, m.title, m.amount_cents, m.issued_at, m.outcome, m.decided_at, m.withdrawn_at
FROM project_amendments m
WHERE m.project_id = sqlc.arg('project_id') AND m.issued_at IS NOT NULL AND m.deleted_at IS NULL
ORDER BY m.issued_at DESC, m.id
LIMIT 20;

-- name: PortalPendingAmendments :many
-- Les avenants qui attendent la reponse du client : des actions requises.
SELECT m.id, m.numero, m.title, m.issued_at, p.id AS project_id, p.name AS project_name
FROM project_amendments m
JOIN projects p ON p.id = m.project_id AND p.deleted_at IS NULL AND NOT p.is_internal
WHERE p.client_id = sqlc.arg('client_id') AND m.issued_at IS NOT NULL AND m.outcome IS NULL AND m.withdrawn_at IS NULL
ORDER BY m.issued_at, m.id
LIMIT 20;

-- name: ListEvidenceAmendments :many
-- Les avenants emis d'un projet, pour le dossier de preuve.
SELECT m.id, m.numero, m.title, m.content, m.content_sha256, m.issued_at, m.outcome, m.decided_at,
       m.withdrawn_at, m.applied_at, m.replaces_id
FROM project_amendments m
WHERE m.project_id = sqlc.arg('project_id') AND m.issued_at IS NOT NULL
ORDER BY m.numero
LIMIT 200;
