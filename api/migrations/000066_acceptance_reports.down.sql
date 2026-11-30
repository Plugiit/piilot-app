DELETE FROM notifications WHERE kind IN ('acceptance_decided', 'acceptance_tacit', 'acceptance_closed');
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
        'site_incident_opened',
        'document_accepted'
    ));

DROP TRIGGER acceptance_reports_project ON acceptance_reports;
DROP FUNCTION acceptance_reports_touch_project();
DROP TRIGGER tickets_lift_reservations ON tickets;
DROP FUNCTION tickets_lift_reservations();

-- Les accuses des PV partent avec eux. DROP TABLE ne passe pas par les
-- declencheurs de ligne ; le DELETE, si : il se declare comme une purge.
SELECT set_config('piilot.evidence_purge', 'on', true);
DELETE FROM acknowledgements WHERE acceptance_report_id IS NOT NULL;
DROP INDEX acknowledgements_report_unique;
ALTER TABLE acknowledgements DROP CONSTRAINT acknowledgements_owner;
ALTER TABLE acknowledgements DROP CONSTRAINT acknowledgements_decision_check;
ALTER TABLE acknowledgements DROP COLUMN acceptance_report_id;
ALTER TABLE acknowledgements
    ADD CONSTRAINT acknowledgements_owner CHECK (num_nonnulls(document_version_id) = 1);
ALTER TABLE acknowledgements
    ADD CONSTRAINT acknowledgements_decision_check
        CHECK (document_version_id IS NOT NULL AND decision IN ('lu', 'accepte'));

CREATE OR REPLACE FUNCTION acknowledgements_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF current_setting('piilot.evidence_purge', true) = 'on' THEN
        RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
    END IF;

    IF TG_OP = 'UPDATE'
       AND ROW(NEW.id, NEW.at, NEW.project_id, NEW.document_version_id, NEW.decision, NEW.content_sha256,
               NEW.statement, NEW.input, NEW.actor_email, NEW.actor_name, NEW.client_name, NEW.ip, NEW.user_agent)
           IS NOT DISTINCT FROM
           ROW(OLD.id, OLD.at, OLD.project_id, OLD.document_version_id, OLD.decision, OLD.content_sha256,
               OLD.statement, OLD.input, OLD.actor_email, OLD.actor_name, OLD.client_name, OLD.ip, OLD.user_agent)
       AND (NEW.user_id IS NULL OR NEW.user_id = OLD.user_id)
       AND (NEW.client_id IS NULL OR NEW.client_id = OLD.client_id) THEN
        RETURN NEW;
    END IF;

    RAISE EXCEPTION 'acknowledgements est en ajout seul';
END;
$$;

CREATE OR REPLACE FUNCTION acknowledgements_check() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.document_version_id IS NOT NULL AND NOT EXISTS (
        SELECT 1
        FROM project_document_versions v
        JOIN project_documents d ON d.id = v.document_id
        WHERE v.id = NEW.document_version_id
          AND v.published_at IS NOT NULL
          AND v.sha256 = NEW.content_sha256
          AND d.project_id = NEW.project_id
    ) THEN
        RAISE EXCEPTION 'un accuse porte sur une version publiee, de son projet, avec son empreinte';
    END IF;

    RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION acknowledgements_apply() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.document_version_id IS NOT NULL THEN
        UPDATE project_document_versions
        SET first_read_at = coalesce(first_read_at, NEW.at),
            accepted_at   = CASE WHEN NEW.decision = 'accepte' THEN coalesce(accepted_at, NEW.at) ELSE accepted_at END
        WHERE id = NEW.document_version_id;
    END IF;

    RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION refresh_project_client_actions(target uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    owner uuid;
BEGIN
    UPDATE projects p
    SET client_actions_pending = (
        SELECT count(*)
        FROM project_documents d
        JOIN project_document_versions v ON v.id = d.current_version_id
        WHERE d.project_id = target
          AND d.deleted_at IS NULL
          AND CASE d.expects WHEN 'acceptation' THEN v.accepted_at IS NULL ELSE v.first_read_at IS NULL END
    )
    WHERE p.id = target
    RETURNING p.client_id INTO owner;

    -- Nul quand le projet part dans la meme transaction : rien a recompter.
    IF owner IS NOT NULL THEN
        PERFORM refresh_client_portal_actions(owner);
    END IF;
END;
$$;

CREATE OR REPLACE FUNCTION projects_keep_evidence_client() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.client_id IS DISTINCT FROM OLD.client_id AND (
        EXISTS (SELECT 1 FROM project_documents d WHERE d.project_id = OLD.id AND d.current_version_id IS NOT NULL)
        OR EXISTS (SELECT 1 FROM acknowledgements a WHERE a.project_id = OLD.id)
    ) THEN
        RAISE EXCEPTION USING
            ERRCODE = 'PI410',
            MESSAGE = 'un projet qui porte des documents publies ne change pas de client';
    END IF;

    RETURN NEW;
END;
$$;

ALTER TABLE projects DROP COLUMN warranty_starts_on, DROP COLUMN warranty_ends_on;
DROP FUNCTION refresh_project_warranty(uuid);

DROP TABLE acceptance_report_reminders;
DROP TABLE acceptance_reservations;
DROP TABLE acceptance_report_items;
DROP TABLE acceptance_reports;
DROP FUNCTION acceptance_reservations_touch_report();
DROP FUNCTION refresh_report_reservations(uuid);
DROP FUNCTION acceptance_report_items_guard();
DROP FUNCTION acceptance_reports_guard();
DROP TABLE document_settings;

UPDATE permissions SET label = 'Exporter le dossier de preuve d''un projet' WHERE code = 'documents.manage';

-- Les compteurs ne comptent plus les PV.
SELECT refresh_project_client_actions(id) FROM projects;
