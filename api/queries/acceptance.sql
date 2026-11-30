-- PV de recette : redige dans Piilot, emis au client, tranche sur le portail.
-- Voir docs/documents-de-projet.md, § 1.3.
--
-- L'etat d'un PV n'est pas une colonne : brouillon tant que issued_at est nul,
-- en attente tant que outcome est nul, clos quand closed_at est pose. L'issue,
-- la garantie, la cloture et les reserves levees sont tenues par declencheur.

-- Reglages.

-- name: GetDocumentSettings :one
SELECT reminder_days, tacit_after_days, warranty_months, updated_at
FROM document_settings
WHERE id = 1;

-- name: UpdateDocumentSettings :one
UPDATE document_settings
SET reminder_days    = sqlc.arg('reminder_days')::integer[],
    tacit_after_days = sqlc.arg('tacit_after_days'),
    warranty_months  = sqlc.arg('warranty_months'),
    updated_at       = now()
WHERE id = 1
RETURNING reminder_days, tacit_after_days, warranty_months, updated_at;

-- Brouillon.

-- name: LastUnreplacedRefusedReport :one
-- Le dernier PV refuse du projet qu'aucun autre ne remplace encore : le
-- prochain brouillon le remplace.
SELECT r.id
FROM acceptance_reports r
WHERE r.project_id = sqlc.arg('project_id') AND r.outcome = 'refus'
  AND NOT EXISTS (
      SELECT 1 FROM acceptance_reports n WHERE n.replaces_id = r.id AND n.deleted_at IS NULL
  )
ORDER BY r.decided_at DESC
LIMIT 1;

-- name: CreateAcceptanceReport :one
-- Les conditions sont reprises des reglages : elles se modifient au
-- brouillon et se figent a l'emission.
INSERT INTO acceptance_reports (project_id, title, reminder_days, tacit_after_days, warranty_months, replaces_id, created_by)
SELECT sqlc.arg('project_id')::uuid, sqlc.arg('title')::text, s.reminder_days, s.tacit_after_days, s.warranty_months,
       sqlc.narg('replaces_id')::uuid, sqlc.narg('created_by')::uuid
FROM document_settings s
WHERE s.id = 1
RETURNING id;

-- name: GetAcceptanceReport :one
-- Un PV, son projet et son client.
SELECT sqlc.embed(r), p.name AS project_name, p.is_internal, c.id AS client_id, c.name AS client_name
FROM acceptance_reports r
JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
JOIN clients c ON c.id = p.client_id
WHERE r.id = sqlc.arg('id') AND r.deleted_at IS NULL;

-- name: LockAcceptanceReport :one
-- Verrou du PV le temps d'un geste : emission, decision, relance et recette
-- tacite ne se croisent pas.
SELECT *
FROM acceptance_reports
WHERE id = sqlc.arg('id') AND deleted_at IS NULL
FOR UPDATE;

-- name: UpdateAcceptanceReportDraft :execrows
UPDATE acceptance_reports
SET title            = sqlc.arg('title'),
    notes            = sqlc.arg('notes'),
    reminder_days    = sqlc.arg('reminder_days')::integer[],
    tacit_after_days = sqlc.arg('tacit_after_days'),
    warranty_months  = sqlc.arg('warranty_months'),
    updated_at       = now()
WHERE id = sqlc.arg('id') AND issued_at IS NULL AND deleted_at IS NULL;

-- name: SoftDeleteAcceptanceReport :execrows
-- Seulement un brouillon : un PV emis, la garde le refuserait.
UPDATE acceptance_reports
SET deleted_at = now(), updated_at = now()
WHERE id = sqlc.arg('id') AND issued_at IS NULL AND deleted_at IS NULL;

-- name: DeleteAcceptanceReportItems :exec
DELETE FROM acceptance_report_items WHERE report_id = sqlc.arg('report_id');

-- name: InsertAcceptanceReportItem :exec
INSERT INTO acceptance_report_items (report_id, deliverable_id, deliverable_version_id, position)
VALUES (sqlc.arg('report_id'), sqlc.arg('deliverable_id'), sqlc.arg('deliverable_version_id'), sqlc.arg('position'));

-- name: ListAcceptanceItemDecisions :many
-- La decision actuelle de chaque version recettee, dans le circuit des
-- livrables : un PV emis lit ses livrables dans son contenu fige, et leur etat
-- du jour ici.
SELECT i.deliverable_version_id, v.decision
FROM acceptance_report_items i
JOIN deliverable_versions v ON v.id = i.deliverable_version_id
WHERE i.report_id = sqlc.arg('report_id');

-- name: ListAcceptanceReportItems :many
-- Les livrables recettes, la version retenue et son support : fichier ou
-- lien. current_version_id dit si une version plus recente est arrivee.
SELECT
    i.deliverable_id,
    i.deliverable_version_id,
    i.position,
    d.title,
    d.current_version_id,
    v.numero,
    v.url,
    v.submitted_at,
    v.decision,
    a.id         AS attachment_id,
    a.filename   AS attachment_filename,
    a.size_bytes AS attachment_size_bytes,
    a.storage_key AS attachment_storage_key
FROM acceptance_report_items i
JOIN deliverables d ON d.id = i.deliverable_id
JOIN deliverable_versions v ON v.id = i.deliverable_version_id
LEFT JOIN attachments a ON a.id = v.attachment_id
WHERE i.report_id = sqlc.arg('report_id')
ORDER BY i.position, d.title, d.id;

-- name: ListAcceptanceCandidates :many
-- Les livrables du projet qui ont une version : ce qu'un brouillon peut
-- recetter, avec leur version courante.
SELECT d.id, d.title, v.id AS version_id, v.numero, v.decision, v.submitted_at
FROM deliverables d
JOIN deliverable_versions v ON v.id = d.current_version_id
WHERE d.project_id = sqlc.arg('project_id') AND d.deleted_at IS NULL
ORDER BY d.created_at, d.id
LIMIT 200;

-- Emission.

-- name: NextAcceptanceReportNumero :one
-- A appeler sous le verrou du PV ; deux emissions sur un meme projet butent
-- de toute facon sur l'index « un seul PV en attente ».
SELECT (coalesce(max(numero), 0) + 1)::integer AS numero
FROM acceptance_reports
WHERE project_id = sqlc.arg('project_id');

-- name: IssueAcceptanceReport :execrows
UPDATE acceptance_reports
SET numero         = sqlc.arg('numero')::integer,
    content        = sqlc.arg('content'),
    content_sha256 = sqlc.arg('content_sha256'),
    issued_at      = sqlc.arg('issued_at')::timestamptz,
    issued_by      = sqlc.narg('issued_by'),
    tacit_due_at   = sqlc.arg('tacit_due_at')::timestamptz,
    updated_at     = now()
WHERE id = sqlc.arg('id') AND issued_at IS NULL AND deleted_at IS NULL;

-- name: InsertAcceptanceReminder :exec
-- Un envoi au client : le rang 0 a l'emission, puis une ligne par relance.
INSERT INTO acceptance_report_reminders (report_id, rank, sent_at, recipients, recipient_count)
VALUES (
    sqlc.arg('report_id'), sqlc.arg('rank'), sqlc.arg('sent_at'), sqlc.arg('recipients')::text[],
    sqlc.arg('recipient_count')
);

-- name: MarkAcceptanceReminderSent :exec
UPDATE acceptance_reports
SET reminders_sent = sqlc.arg('rank'), last_reminded_at = sqlc.arg('sent_at')::timestamptz, updated_at = now()
WHERE id = sqlc.arg('id');

-- Lecture.

-- name: ListAcceptanceReminders :many
SELECT rank, sent_at, recipients, recipient_count
FROM acceptance_report_reminders
WHERE report_id = sqlc.arg('report_id')
ORDER BY rank;

-- name: ListAcceptanceReservations :many
-- Les reserves d'un PV (ou les points d'un refus) et l'etat de leur ticket.
SELECT
    s.id, s.deliverable_id, s.description, s.lifted_at, s.lifted_how, s.created_at,
    d.title   AS deliverable_title,
    t.id      AS ticket_id,
    t.numero  AS ticket_numero,
    t.subject AS ticket_subject,
    t.status  AS ticket_status
FROM acceptance_reservations s
LEFT JOIN deliverables d ON d.id = s.deliverable_id
LEFT JOIN tickets t ON t.id = s.ticket_id AND t.deleted_at IS NULL
WHERE s.report_id = sqlc.arg('report_id')
ORDER BY s.created_at, s.id
LIMIT 100;

-- name: GetAcceptanceDecision :one
-- La decision du client : l'accuse du PV. Aucune ligne tant qu'il n'a pas
-- repondu, et pour un PV tacite.
SELECT a.id, a.at, a.decision, a.content_sha256, a.statement, a.input, a.user_id,
       a.actor_name, a.actor_email, a.client_name, a.ip, a.user_agent
FROM acknowledgements a
WHERE a.acceptance_report_id = sqlc.arg('report_id');

-- name: ListProjectAcceptanceReports :many
-- Les vingt derniers PV d'un projet, brouillons compris : l'onglet Documents.
SELECT r.id, r.numero, r.title, r.issued_at, r.tacit_due_at, r.outcome, r.decided_at,
       r.reservations_open, r.closed_at, r.warranty_ends_on, r.created_at
FROM acceptance_reports r
WHERE r.project_id = sqlc.arg('project_id') AND r.deleted_at IS NULL
ORDER BY r.created_at DESC, r.id
LIMIT 20;

-- name: ListAcceptanceNotificationRecipients :many
-- Qui prevenir d'une issue : les administrateurs, l'equipe du projet et qui a
-- emis le PV. L'auteur du geste est ecarte par l'envoi lui-meme.
SELECT DISTINCT u.id
FROM users u
JOIN acceptance_reports r ON r.id = sqlc.arg('report_id')::uuid
LEFT JOIN project_members pm ON pm.project_id = r.project_id AND pm.user_id = u.id
WHERE u.deleted_at IS NULL
  AND u.disabled_at IS NULL
  AND u.role <> 'client'
  AND (u.role = 'admin' OR pm.user_id IS NOT NULL OR u.id = r.issued_by);

-- Decision du client.

-- name: InsertReportAcknowledgement :one
-- Rien quand la decision existe deja : la premiere fait foi.
INSERT INTO acknowledgements (
    project_id, acceptance_report_id, decision, content_sha256, statement, input,
    user_id, actor_email, actor_name, client_id, client_name, ip, user_agent
) VALUES (
    sqlc.arg('project_id'), sqlc.arg('acceptance_report_id'), sqlc.arg('decision'), sqlc.arg('content_sha256'),
    sqlc.arg('statement'), sqlc.arg('input'), sqlc.arg('user_id'), sqlc.arg('actor_email'), sqlc.arg('actor_name'),
    sqlc.arg('client_id'), sqlc.arg('client_name'), sqlc.arg('ip'), sqlc.arg('user_agent')
)
ON CONFLICT (acceptance_report_id) WHERE acceptance_report_id IS NOT NULL DO NOTHING
RETURNING id, at;

-- name: InsertAcceptanceReservation :one
-- L'heure de l'horloge, pas celle de la transaction : les reserves d'une
-- meme reponse gardent l'ordre dans lequel le client les a ecrites.
INSERT INTO acceptance_reservations (report_id, deliverable_id, description, ticket_id, created_at)
VALUES (sqlc.arg('report_id'), sqlc.narg('deliverable_id'), sqlc.arg('description'), sqlc.narg('ticket_id'), clock_timestamp())
RETURNING id;

-- Portail.
--
-- Chaque requete part de l'appelant : son compte, son role client, son
-- client. Un brouillon ou un projet interne n'existent pas pour lui.

-- name: PortalGetAcceptanceReport :one
SELECT sqlc.embed(r), p.name AS project_name, c.id AS client_id, c.name AS client_name
FROM users u
JOIN projects p ON p.client_id = u.client_id AND p.deleted_at IS NULL AND NOT p.is_internal
JOIN clients c ON c.id = p.client_id
JOIN acceptance_reports r ON r.project_id = p.id AND r.issued_at IS NOT NULL AND r.deleted_at IS NULL
WHERE u.id = sqlc.arg('user_id')
  AND r.id = sqlc.arg('report_id')
  AND u.role = 'client'
  AND u.deleted_at IS NULL
  AND u.disabled_at IS NULL;

-- name: PortalListProjectAcceptanceReports :many
-- Les PV emis d'un projet, deja verifie comme etant celui de l'appelant.
SELECT r.id, r.numero, r.title, r.issued_at, r.tacit_due_at, r.outcome, r.decided_at,
       r.reservations_open, r.closed_at
FROM acceptance_reports r
WHERE r.project_id = sqlc.arg('project_id') AND r.issued_at IS NOT NULL AND r.deleted_at IS NULL
ORDER BY r.issued_at DESC, r.id
LIMIT 20;

-- name: PortalPendingAcceptanceReports :many
-- Les PV qui attendent la reponse du client : des actions requises.
SELECT r.id, r.numero, r.title, r.issued_at, p.id AS project_id, p.name AS project_name
FROM acceptance_reports r
JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL AND NOT p.is_internal
WHERE p.client_id = sqlc.arg('client_id') AND r.issued_at IS NOT NULL AND r.outcome IS NULL
ORDER BY r.issued_at, r.id
LIMIT 20;

-- Tache de fond.

-- name: ListDueAcceptanceReports :many
-- Les PV en attente dont une relance, ou la recette tacite, est due a cet
-- instant. Les durees sont en heures, comme dans le code : un jour vaut 24 h,
-- changement d'heure ou non. Une relance ne suit pas la precedente de moins
-- de 24 h, meme quand la tache a pris du retard.
SELECT r.id
FROM acceptance_reports r
WHERE r.issued_at IS NOT NULL
  AND r.outcome IS NULL
  AND (
      (r.reminders_sent < cardinality(r.reminder_days)
       AND r.issued_at + make_interval(hours => 24 * r.reminder_days[r.reminders_sent + 1])
           <= sqlc.arg('now')::timestamptz
       AND (r.last_reminded_at IS NULL OR r.last_reminded_at + interval '24 hours' <= sqlc.arg('now')::timestamptz))
      OR (r.reminders_sent >= cardinality(r.reminder_days)
          AND sqlc.arg('now')::timestamptz >= greatest(r.tacit_due_at, r.last_reminded_at + interval '48 hours'))
  )
ORDER BY r.tacit_due_at
LIMIT 100;

-- name: LockPendingAcceptanceReport :one
-- Un PV en attente, verrouille ; rien s'il est pris par une autre instance,
-- ou s'il a recu sa reponse entre-temps.
SELECT *
FROM acceptance_reports
WHERE id = sqlc.arg('id') AND issued_at IS NOT NULL AND outcome IS NULL
FOR UPDATE SKIP LOCKED;

-- name: MarkAcceptanceReportTacit :execrows
-- La date seuil, pas l'heure de passage de la tache : un retard de la tache
-- ne decale pas la garantie.
UPDATE acceptance_reports
SET outcome = 'tacite', decided_at = sqlc.arg('decided_at')::timestamptz, updated_at = now()
WHERE id = sqlc.arg('id') AND issued_at IS NOT NULL AND outcome IS NULL;

-- name: ListUnannouncedAcceptanceClosures :many
-- Les PV clos par la levee de leur derniere reserve, pas encore annonces.
SELECT id
FROM acceptance_reports
WHERE closed_at IS NOT NULL AND closure_notified_at IS NULL
ORDER BY closed_at
LIMIT 100;

-- name: LockUnannouncedAcceptanceClosure :one
SELECT *
FROM acceptance_reports
WHERE id = sqlc.arg('id') AND closed_at IS NOT NULL AND closure_notified_at IS NULL
FOR UPDATE SKIP LOCKED;

-- name: MarkAcceptanceClosureNotified :exec
UPDATE acceptance_reports SET closure_notified_at = now() WHERE id = sqlc.arg('id');

-- Dossier de preuve.

-- name: ListEvidenceAcceptanceReports :many
SELECT r.id, r.numero, r.title, r.content, r.content_sha256, r.issued_at, r.tacit_due_at, r.outcome,
       r.decided_at, r.warranty_ends_on, r.closed_at, r.replaces_id
FROM acceptance_reports r
WHERE r.project_id = sqlc.arg('project_id') AND r.issued_at IS NOT NULL
ORDER BY r.numero
LIMIT 200;

-- name: ListEvidenceAcceptanceReminders :many
SELECT m.report_id, m.rank, m.sent_at, m.recipients, m.recipient_count
FROM acceptance_report_reminders m
JOIN acceptance_reports r ON r.id = m.report_id
WHERE r.project_id = sqlc.arg('project_id')
ORDER BY r.numero, m.rank
LIMIT 2000;

-- name: ListEvidenceAcceptanceReservations :many
SELECT s.report_id, s.id, s.deliverable_id, s.description, s.lifted_at, s.lifted_how, s.created_at,
       t.numero AS ticket_numero
FROM acceptance_reservations s
JOIN acceptance_reports r ON r.id = s.report_id
LEFT JOIN tickets t ON t.id = s.ticket_id
WHERE r.project_id = sqlc.arg('project_id')
ORDER BY r.numero, s.created_at, s.id
LIMIT 2000;

-- Conservation.

-- name: PurgeAcceptanceReminderRecipients :execrows
-- Au-dela de la duree de conservation, une relance garde sa date, son rang et
-- le nombre de destinataires ; leurs adresses partent.
UPDATE acceptance_report_reminders
SET recipients = '{}'
WHERE sent_at < sqlc.arg('cutoff') AND cardinality(recipients) > 0;

-- name: ListDeliverablesValidatedByReport :many
-- Les versions que la cloture d'un PV a validees (000069) : de quoi laisser
-- la meme trace qu'une validation par le client.
SELECT v.id AS version_id, v.numero, v.decided_at, v.decided_by,
       d.id AS deliverable_id, d.title, d.project_id, p.name AS project_name,
       coalesce(u.email, '')::text AS decider_email
FROM deliverable_versions v
JOIN deliverables d ON d.id = v.deliverable_id
JOIN projects p ON p.id = d.project_id
LEFT JOIN users u ON u.id = v.decided_by
WHERE v.decided_by_report = sqlc.arg('report_id')::uuid
ORDER BY d.title, d.id;
