-- 1.7, documents de projet, lot 4 : l'avenant. Conception :
-- docs/documents-de-projet.md, § 1.4.
--
-- Un avenant part d'un ticket « evolution » : la demande du client et son
-- fil. L'equipe le redige, l'admin le chiffre et l'emet ; le client l'accepte
-- ou le refuse sur le portail ; l'admin reporte ensuite, en un clic, les
-- heures et les jours sur le projet. Le montant et les heures sont des donnees
-- de budget (D1) : budgets.read.

CREATE TABLE project_amendments (
    id             uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    project_id     uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    -- Le ticket d'ou il part. Un ticket ne se supprime que logiquement : la
    -- cascade ne joue qu'avec son projet, et la garde la refuse pour un
    -- avenant emis hors effacement declare.
    ticket_id      uuid NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    -- Attribue a l'emission : « avenant n° 2 » du projet.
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
    -- Contenu exact presente au client (JSON canonique) et son empreinte.
    content        bytea,
    content_sha256 bytea,
    issued_at      timestamptz,
    issued_by      uuid REFERENCES users (id) ON DELETE SET NULL,
    -- accepte ou refuse : la reponse du client, posee par son accuse.
    outcome        text,
    decided_at     timestamptz,
    -- Retire avant toute reponse : il ne vaut plus.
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
    CONSTRAINT project_amendments_sha256_check CHECK (content_sha256 IS NULL OR octet_length(content_sha256) = 32),
    -- On ne reporte qu'un avenant accepte.
    CONSTRAINT project_amendments_applied_check CHECK (applied_at IS NULL OR outcome = 'accepte'),
    CONSTRAINT project_amendments_outcome_check CHECK (outcome IN ('accepte', 'refuse')),
    CONSTRAINT project_amendments_issued_check CHECK (
        (issued_at IS NULL) = (numero IS NULL)
        AND (issued_at IS NULL) = (content_sha256 IS NULL)
        AND (issued_at IS NULL) = (content IS NULL)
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

-- Emis, il ne change plus : seuls bougent la reponse du client, le retrait et
-- le report. Une reponse, un retrait, un report ne se reecrivent pas.
CREATE FUNCTION project_amendments_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF OLD.issued_at IS NULL OR current_setting('piilot.evidence_purge', true) = 'on' THEN
            RETURN OLD;
        END IF;
        RAISE EXCEPTION 'un avenant emis ne se supprime pas';
    END IF;

    IF OLD.issued_at IS NULL THEN
        RETURN NEW;
    END IF;

    IF ROW(NEW.id, NEW.project_id, NEW.ticket_id, NEW.numero, NEW.title, NEW.scope, NEW.amount_cents,
           NEW.delay_days, NEW.hours_added, NEW.content, NEW.content_sha256, NEW.issued_at, NEW.replaces_id,
           NEW.created_at, NEW.deleted_at)
       IS DISTINCT FROM
       ROW(OLD.id, OLD.project_id, OLD.ticket_id, OLD.numero, OLD.title, OLD.scope, OLD.amount_cents,
           OLD.delay_days, OLD.hours_added, OLD.content, OLD.content_sha256, OLD.issued_at, OLD.replaces_id,
           OLD.created_at, OLD.deleted_at) THEN
        RAISE EXCEPTION 'un avenant emis ne se modifie pas';
    END IF;

    IF (OLD.outcome IS NOT NULL AND NEW.outcome IS DISTINCT FROM OLD.outcome)
       OR (OLD.decided_at IS NOT NULL AND NEW.decided_at IS DISTINCT FROM OLD.decided_at)
       OR (OLD.withdrawn_at IS NOT NULL AND NEW.withdrawn_at IS DISTINCT FROM OLD.withdrawn_at)
       OR (OLD.applied_at IS NOT NULL AND NEW.applied_at IS DISTINCT FROM OLD.applied_at) THEN
        RAISE EXCEPTION 'la reponse, le retrait ou le report d''un avenant ne se reecrivent pas';
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER project_amendments_guard
BEFORE UPDATE OR DELETE ON project_amendments
FOR EACH ROW EXECUTE FUNCTION project_amendments_guard();

-- Les accuses portent aussi la reponse du client a un avenant.
ALTER TABLE acknowledgements
    ADD COLUMN amendment_id uuid REFERENCES project_amendments (id);

ALTER TABLE acknowledgements DROP CONSTRAINT acknowledgements_owner;
ALTER TABLE acknowledgements
    ADD CONSTRAINT acknowledgements_owner
        CHECK (num_nonnulls(document_version_id, acceptance_report_id, amendment_id) = 1);
ALTER TABLE acknowledgements DROP CONSTRAINT acknowledgements_decision_check;
ALTER TABLE acknowledgements
    ADD CONSTRAINT acknowledgements_decision_check CHECK (
        (document_version_id  IS NOT NULL AND decision IN ('lu', 'accepte'))
     OR (acceptance_report_id IS NOT NULL AND decision IN ('sans_reserves', 'avec_reserves', 'refus'))
     OR (amendment_id         IS NOT NULL AND decision IN ('accepte', 'refuse')));

-- Un avenant : une seule reponse, la premiere.
CREATE UNIQUE INDEX acknowledgements_amendment_unique
    ON acknowledgements (amendment_id) WHERE amendment_id IS NOT NULL;

CREATE OR REPLACE FUNCTION acknowledgements_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF current_setting('piilot.evidence_purge', true) = 'on' THEN
        RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
    END IF;

    IF TG_OP = 'UPDATE'
       AND ROW(NEW.id, NEW.at, NEW.project_id, NEW.document_version_id, NEW.acceptance_report_id, NEW.amendment_id,
               NEW.decision, NEW.content_sha256, NEW.statement, NEW.input, NEW.actor_email, NEW.actor_name,
               NEW.client_name, NEW.ip, NEW.user_agent)
           IS NOT DISTINCT FROM
           ROW(OLD.id, OLD.at, OLD.project_id, OLD.document_version_id, OLD.acceptance_report_id, OLD.amendment_id,
               OLD.decision, OLD.content_sha256, OLD.statement, OLD.input, OLD.actor_email, OLD.actor_name,
               OLD.client_name, OLD.ip, OLD.user_agent)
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

    IF NEW.acceptance_report_id IS NOT NULL AND NOT EXISTS (
        SELECT 1
        FROM acceptance_reports r
        WHERE r.id = NEW.acceptance_report_id
          AND r.issued_at IS NOT NULL
          AND r.outcome IS NULL
          AND r.content_sha256 = NEW.content_sha256
          AND r.project_id = NEW.project_id
    ) THEN
        RAISE EXCEPTION 'une decision porte sur un PV emis et en attente, de son projet, avec son empreinte';
    END IF;

    -- Un avenant emis, ni retire ni tranche, de ce projet, avec l'empreinte
    -- de son contenu.
    IF NEW.amendment_id IS NOT NULL AND NOT EXISTS (
        SELECT 1
        FROM project_amendments m
        WHERE m.id = NEW.amendment_id
          AND m.issued_at IS NOT NULL
          AND m.outcome IS NULL
          AND m.withdrawn_at IS NULL
          AND m.content_sha256 = NEW.content_sha256
          AND m.project_id = NEW.project_id
    ) THEN
        RAISE EXCEPTION 'une reponse porte sur un avenant emis et en attente, de son projet, avec son empreinte';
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

    IF NEW.acceptance_report_id IS NOT NULL THEN
        UPDATE acceptance_reports
        SET outcome = NEW.decision, decided_at = NEW.at, updated_at = now()
        WHERE id = NEW.acceptance_report_id AND outcome IS NULL;
    END IF;

    -- La reponse du client est l'issue de l'avenant.
    IF NEW.amendment_id IS NOT NULL THEN
        UPDATE project_amendments
        SET outcome = NEW.decision, decided_at = NEW.at, updated_at = now()
        WHERE id = NEW.amendment_id AND outcome IS NULL;
    END IF;

    RETURN NEW;
END;
$$;

-- Ce qui attend le client : documents, PV et avenants sans reponse.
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
    ) + (
        SELECT count(*)
        FROM acceptance_reports r
        WHERE r.project_id = target AND r.issued_at IS NOT NULL AND r.outcome IS NULL
    ) + (
        SELECT count(*)
        FROM project_amendments m
        WHERE m.project_id = target AND m.issued_at IS NOT NULL AND m.outcome IS NULL AND m.withdrawn_at IS NULL
    )
    WHERE p.id = target
    RETURNING p.client_id INTO owner;

    IF owner IS NOT NULL THEN
        PERFORM refresh_client_portal_actions(owner);
    END IF;
END;
$$;

CREATE FUNCTION project_amendments_touch_project() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM refresh_project_client_actions(OLD.project_id);
        RETURN OLD;
    END IF;
    PERFORM refresh_project_client_actions(NEW.project_id);
    RETURN NEW;
END;
$$;

CREATE TRIGGER project_amendments_project
AFTER INSERT OR UPDATE OF issued_at, outcome, withdrawn_at, deleted_at OR DELETE ON project_amendments
FOR EACH ROW EXECUTE FUNCTION project_amendments_touch_project();

-- Un projet qui porte un avenant emis ne change pas de client.
CREATE OR REPLACE FUNCTION projects_keep_evidence_client() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.client_id IS DISTINCT FROM OLD.client_id AND (
        EXISTS (SELECT 1 FROM project_documents d WHERE d.project_id = OLD.id AND d.current_version_id IS NOT NULL)
        OR EXISTS (SELECT 1 FROM acceptance_reports r WHERE r.project_id = OLD.id AND r.issued_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM project_amendments m WHERE m.project_id = OLD.id AND m.issued_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM acknowledgements a WHERE a.project_id = OLD.id)
    ) THEN
        RAISE EXCEPTION USING
            ERRCODE = 'PI410',
            MESSAGE = 'un projet qui porte des documents publies ne change pas de client';
    END IF;

    RETURN NEW;
END;
$$;

-- Notifications : le client a repondu a un avenant.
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
        'document_accepted',
        'acceptance_decided',
        'acceptance_tacit',
        'acceptance_closed',
        'amendment_decided'
    ));
