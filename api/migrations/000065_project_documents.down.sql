DELETE FROM notifications WHERE kind = 'document_accepted';
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications
    ADD CONSTRAINT notifications_kind_check CHECK (kind IN (
        'task_created',
        'task_status_changed',
        'task_assigned',
        'task_unassigned',
        'task_commented',
        'task_due_changed',
        'project_created',
        'ticket_created',
        'ticket_assigned',
        'ticket_replied',
        'ticket_status_changed',
        'deliverable_validated',
        'deliverable_feedback',
        'update_available',
        'backup_stale',
        'inbound_email_held',
        'report_attention',
        'site_backup_stale',
        'domain_expiring',
        'domain_check_failed',
        'site_update_failed',
        'site_incident_opened'
    ));

ALTER TABLE rgpd_erasures DROP COLUMN evidence_override_reason;

DROP TRIGGER projects_portal_actions ON projects;
DROP FUNCTION projects_touch_portal_actions();
DROP TRIGGER projects_keep_evidence_client ON projects;
DROP FUNCTION projects_keep_evidence_client();

-- DROP TABLE ne passe pas par les declencheurs de ligne : les gardes ne
-- s'en melent pas.
DROP TABLE acknowledgements;
ALTER TABLE project_documents DROP CONSTRAINT project_documents_current_version_fkey;
DROP TABLE project_document_versions;
DROP TABLE project_documents;

DROP FUNCTION acknowledgements_guard();
DROP FUNCTION acknowledgements_check();
DROP FUNCTION acknowledgements_apply();
DROP FUNCTION project_document_versions_guard();
DROP FUNCTION project_documents_guard();
DROP FUNCTION project_documents_touch_client_actions();
DROP FUNCTION project_document_versions_touch_client_actions();
DROP FUNCTION refresh_project_client_actions(uuid);
DROP FUNCTION refresh_client_portal_actions(uuid);

ALTER TABLE clients DROP COLUMN portal_actions_pending;
ALTER TABLE projects DROP COLUMN client_actions_pending;

DELETE FROM permissions
WHERE code IN ('documents.read', 'documents.write', 'documents.acknowledge', 'documents.manage');
