-- 1.7, documents de projet, lot 2 : le PV de recette. Conception :
-- docs/documents-de-projet.md, § 1.3.
--
-- Le PV est natif : l'agence le redige dans Piilot, l'emet, et le client
-- tranche sur le portail (sans reserves, avec reserves, refus). Chaque reserve
-- devient un ticket ; le PV se clot a la levee de la derniere. Sans reponse
-- apres des relances tracees, il est repute accepte au bout d'un delai
-- reglable (tache de fond). Sa date ouvre la garantie.

-- 1. Reglages de la recette : une seule ligne, ecran Parametres > Documents.
-- Ils sont recopies sur chaque PV a sa creation et figes a son emission :
-- changer les reglages ne reecrit pas ce qui a ete propose a un client.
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

UPDATE permissions SET label = 'Régler la recette et exporter le dossier de preuve d''un projet'
WHERE code = 'documents.manage';

-- 2. Le PV.
--
-- Pas de colonne « statut » : brouillon tant que issued_at est nul, en
-- attente tant que outcome est nul, clos quand closed_at est pose. Les CHECK
-- refusent les combinaisons incoherentes.
CREATE TABLE acceptance_reports (
    id               uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    project_id       uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    -- Attribue a l'emission : « PV n° 2 » du projet.
    numero           integer,
    title            text NOT NULL,
    notes            text NOT NULL DEFAULT '',
    reminder_days    integer[] NOT NULL,
    tacit_after_days integer   NOT NULL,
    warranty_months  integer   NOT NULL,
    -- Contenu exact presente au client (JSON canonique) et son empreinte : les
    -- octets sont gardes, sha256(content) = content_sha256 se reverifie sans
    -- reconstruire le JSON.
    content          bytea,
    content_sha256   bytea,
    issued_at        timestamptz,
    issued_by        uuid REFERENCES users (id) ON DELETE SET NULL,
    tacit_due_at     timestamptz,
    reminders_sent   integer NOT NULL DEFAULT 0,
    last_reminded_at timestamptz,
    -- sans_reserves, avec_reserves, refus (le client) ou tacite (le delai).
    outcome          text,
    -- Date du PV : elle ouvre la garantie.
    decided_at       timestamptz,
    warranty_ends_on date,
    reservations_open integer NOT NULL DEFAULT 0,
    closed_at        timestamptz,
    -- La cloture a ete annoncee (equipe et client) : la tache de fond annonce
    -- celle que la levee de la derniere reserve a posee, par declencheur.
    closure_notified_at timestamptz,
    -- PV qui en remplace un refuse.
    replaces_id      uuid REFERENCES acceptance_reports (id),
    created_by       uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    deleted_at       timestamptz,

    CONSTRAINT acceptance_reports_title_check CHECK (btrim(title) <> ''),
    CONSTRAINT acceptance_reports_terms_check CHECK (
        cardinality(reminder_days) BETWEEN 1 AND 3
        AND tacit_after_days BETWEEN 7 AND 90
        AND warranty_months BETWEEN 0 AND 24),
    CONSTRAINT acceptance_reports_outcome_check
        CHECK (outcome IN ('sans_reserves', 'avec_reserves', 'refus', 'tacite')),
    CONSTRAINT acceptance_reports_issued_check CHECK (
        (issued_at IS NULL) = (numero IS NULL)
        AND (issued_at IS NULL) = (content_sha256 IS NULL)
        AND (issued_at IS NULL) = (content IS NULL)
        AND (issued_at IS NULL) = (tacit_due_at IS NULL)),
    CONSTRAINT acceptance_reports_sha256_check CHECK (content_sha256 IS NULL OR octet_length(content_sha256) = 32),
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
-- Les clotures a annoncer.
CREATE INDEX acceptance_reports_closure_idx
    ON acceptance_reports (closed_at) WHERE closed_at IS NOT NULL AND closure_notified_at IS NULL;

-- Les livrables recettes, et la version precise. Un livrable ne se supprime
-- que logiquement : la cascade ne joue qu'avec son projet, et la garde
-- ci-dessous la refuse pour un PV emis hors effacement declare. Le contenu
-- fige du PV garde, lui, la liste.
CREATE TABLE acceptance_report_items (
    report_id              uuid NOT NULL REFERENCES acceptance_reports (id) ON DELETE CASCADE,
    deliverable_id         uuid NOT NULL REFERENCES deliverables (id) ON DELETE CASCADE,
    deliverable_version_id uuid NOT NULL REFERENCES deliverable_versions (id) ON DELETE CASCADE,
    position               integer NOT NULL DEFAULT 0,
    PRIMARY KEY (report_id, deliverable_id)
);
CREATE INDEX acceptance_report_items_deliverable_idx ON acceptance_report_items (deliverable_id);
CREATE INDEX acceptance_report_items_version_idx ON acceptance_report_items (deliverable_version_id);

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
CREATE INDEX acceptance_reservations_report_idx ON acceptance_reservations (report_id, created_at);
CREATE INDEX acceptance_reservations_open_idx ON acceptance_reservations (report_id) WHERE lifted_at IS NULL;

-- Les envois au client : rang 0 a l'emission, puis une ligne par relance.
CREATE TABLE acceptance_report_reminders (
    id              uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    report_id       uuid NOT NULL REFERENCES acceptance_reports (id) ON DELETE CASCADE,
    rank            integer NOT NULL,
    sent_at         timestamptz NOT NULL DEFAULT now(),
    -- Destinataires figes : l'e-mail sortant peut etre purge, la trace reste.
    -- Vides apres la duree de conservation ; le nombre, lui, reste.
    recipients      text[]  NOT NULL,
    recipient_count integer NOT NULL,
    CONSTRAINT acceptance_report_reminders_rank_unique UNIQUE (report_id, rank),
    CONSTRAINT acceptance_report_reminders_count_check CHECK (recipient_count > 0)
);

-- 3. Gardes du PV.
--
-- Emis, il ne change plus : seuls bougent ce que la tache de fond, la
-- decision du client et la levee des reserves y ecrivent.
CREATE FUNCTION acceptance_reports_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF OLD.issued_at IS NULL OR current_setting('piilot.evidence_purge', true) = 'on' THEN
            RETURN OLD;
        END IF;
        RAISE EXCEPTION 'un PV emis ne se supprime pas';
    END IF;

    IF OLD.issued_at IS NULL THEN
        RETURN NEW;
    END IF;

    IF ROW(NEW.id, NEW.project_id, NEW.numero, NEW.title, NEW.notes, NEW.reminder_days, NEW.tacit_after_days,
           NEW.warranty_months, NEW.content, NEW.content_sha256, NEW.issued_at, NEW.tacit_due_at, NEW.replaces_id,
           NEW.created_at, NEW.deleted_at)
       IS DISTINCT FROM
       ROW(OLD.id, OLD.project_id, OLD.numero, OLD.title, OLD.notes, OLD.reminder_days, OLD.tacit_after_days,
           OLD.warranty_months, OLD.content, OLD.content_sha256, OLD.issued_at, OLD.tacit_due_at, OLD.replaces_id,
           OLD.created_at, OLD.deleted_at) THEN
        RAISE EXCEPTION 'un PV emis ne se modifie pas';
    END IF;

    -- Une issue rendue ne se reecrit pas ; un PV clos ne se rouvre pas.
    IF (OLD.outcome IS NOT NULL AND NEW.outcome IS DISTINCT FROM OLD.outcome)
       OR (OLD.decided_at IS NOT NULL AND NEW.decided_at IS DISTINCT FROM OLD.decided_at)
       OR (OLD.closed_at IS NOT NULL AND NEW.closed_at IS DISTINCT FROM OLD.closed_at) THEN
        RAISE EXCEPTION 'l''issue d''un PV ne se reecrit pas';
    END IF;

    -- L'issue fixe la garantie et, sans reserves, la cloture. Avec reserves,
    -- le PV se clot quand la derniere est levee.
    IF NEW.outcome IS NOT NULL AND OLD.outcome IS NULL THEN
        IF NEW.outcome IN ('sans_reserves', 'avec_reserves', 'tacite') THEN
            NEW.warranty_ends_on := ((NEW.decided_at AT TIME ZONE app_timezone())::date
                                     + make_interval(months => NEW.warranty_months))::date;
        END IF;
        -- Sans reserves ou tacite, la cloture tient dans l'annonce de l'issue.
        IF NEW.outcome IN ('sans_reserves', 'tacite') THEN
            NEW.closed_at := NEW.decided_at;
            NEW.closure_notified_at := NEW.decided_at;
        END IF;
    END IF;

    IF NEW.outcome = 'avec_reserves' AND NEW.closed_at IS NULL
       AND NEW.reservations_open = 0 AND OLD.reservations_open > 0 THEN
        NEW.closed_at := now();
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER acceptance_reports_guard
BEFORE UPDATE OR DELETE ON acceptance_reports
FOR EACH ROW EXECUTE FUNCTION acceptance_reports_guard();

-- Les livrables d'un PV emis ne changent plus.
CREATE FUNCTION acceptance_report_items_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    report uuid := CASE WHEN TG_OP = 'DELETE' THEN OLD.report_id ELSE NEW.report_id END;
BEGIN
    IF current_setting('piilot.evidence_purge', true) = 'on'
       OR NOT EXISTS (SELECT 1 FROM acceptance_reports r WHERE r.id = report AND r.issued_at IS NOT NULL) THEN
        RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
    END IF;
    RAISE EXCEPTION 'les livrables d''un PV emis ne changent plus';
END;
$$;

CREATE TRIGGER acceptance_report_items_guard
BEFORE INSERT OR UPDATE OR DELETE ON acceptance_report_items
FOR EACH ROW EXECUTE FUNCTION acceptance_report_items_guard();

-- 4. Les accuses portent aussi la decision du client sur un PV.
ALTER TABLE acknowledgements
    ADD COLUMN acceptance_report_id uuid REFERENCES acceptance_reports (id);

ALTER TABLE acknowledgements DROP CONSTRAINT acknowledgements_owner;
ALTER TABLE acknowledgements
    ADD CONSTRAINT acknowledgements_owner CHECK (num_nonnulls(document_version_id, acceptance_report_id) = 1);
ALTER TABLE acknowledgements DROP CONSTRAINT acknowledgements_decision_check;
ALTER TABLE acknowledgements
    ADD CONSTRAINT acknowledgements_decision_check CHECK (
        (document_version_id  IS NOT NULL AND decision IN ('lu', 'accepte'))
     OR (acceptance_report_id IS NOT NULL AND decision IN ('sans_reserves', 'avec_reserves', 'refus')));

-- Un PV : une seule decision, la premiere.
CREATE UNIQUE INDEX acknowledgements_report_unique
    ON acknowledgements (acceptance_report_id) WHERE acceptance_report_id IS NOT NULL;

CREATE OR REPLACE FUNCTION acknowledgements_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF current_setting('piilot.evidence_purge', true) = 'on' THEN
        RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
    END IF;

    IF TG_OP = 'UPDATE'
       AND ROW(NEW.id, NEW.at, NEW.project_id, NEW.document_version_id, NEW.acceptance_report_id, NEW.decision,
               NEW.content_sha256, NEW.statement, NEW.input, NEW.actor_email, NEW.actor_name, NEW.client_name,
               NEW.ip, NEW.user_agent)
           IS NOT DISTINCT FROM
           ROW(OLD.id, OLD.at, OLD.project_id, OLD.document_version_id, OLD.acceptance_report_id, OLD.decision,
               OLD.content_sha256, OLD.statement, OLD.input, OLD.actor_email, OLD.actor_name, OLD.client_name,
               OLD.ip, OLD.user_agent)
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

    -- Un PV emis, en attente, de ce projet, avec l'empreinte de son contenu.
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

    -- La decision du client est l'issue du PV, a l'heure de l'accuse.
    IF NEW.acceptance_report_id IS NOT NULL THEN
        UPDATE acceptance_reports
        SET outcome = NEW.decision, decided_at = NEW.at, updated_at = now()
        WHERE id = NEW.acceptance_report_id AND outcome IS NULL;
    END IF;

    RETURN NEW;
END;
$$;

-- 5. Les reserves levees par leurs tickets.
--
-- Un declencheur plutot que l'applicatif : le statut d'un ticket change par
-- plusieurs chemins (fiche, tableau, e-mail, Git). Termine, la reserve est
-- corrigee ; annule ou supprime, elle est levee sans suite. Rouvert avant la
-- cloture du PV, elle redevient ouverte ; un PV clos ne se rouvre pas.
CREATE FUNCTION tickets_lift_reservations() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.deleted_at IS NOT NULL OR NEW.status IN ('done', 'annule') THEN
        UPDATE acceptance_reservations
        SET lifted_at = now(),
            lifted_how = CASE WHEN NEW.status = 'done' AND NEW.deleted_at IS NULL THEN 'corrigee' ELSE 'sans_suite' END
        WHERE ticket_id = NEW.id AND lifted_at IS NULL;
    ELSE
        UPDATE acceptance_reservations s
        SET lifted_at = NULL, lifted_how = NULL
        FROM acceptance_reports r
        WHERE s.ticket_id = NEW.id AND s.lifted_at IS NOT NULL
          AND r.id = s.report_id AND r.closed_at IS NULL;
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER tickets_lift_reservations
AFTER UPDATE OF status, deleted_at ON tickets
FOR EACH ROW EXECUTE FUNCTION tickets_lift_reservations();

-- Le compte des reserves ouvertes, tenu sur le PV.
CREATE FUNCTION refresh_report_reservations(target uuid) RETURNS void LANGUAGE sql AS $$
    UPDATE acceptance_reports r
    SET reservations_open = (
        SELECT count(*) FROM acceptance_reservations s WHERE s.report_id = target AND s.lifted_at IS NULL
    ), updated_at = now()
    WHERE r.id = target;
$$;

CREATE FUNCTION acceptance_reservations_touch_report() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM refresh_report_reservations(OLD.report_id);
        RETURN OLD;
    END IF;
    PERFORM refresh_report_reservations(NEW.report_id);
    RETURN NEW;
END;
$$;

CREATE TRIGGER acceptance_reservations_report
AFTER INSERT OR UPDATE OF lifted_at OR DELETE ON acceptance_reservations
FOR EACH ROW EXECUTE FUNCTION acceptance_reservations_touch_report();

-- 6. La garantie du projet : celle du dernier PV accepte.
ALTER TABLE projects
    ADD COLUMN warranty_starts_on date,
    ADD COLUMN warranty_ends_on   date;

CREATE FUNCTION refresh_project_warranty(target uuid) RETURNS void LANGUAGE sql AS $$
    UPDATE projects p
    SET warranty_starts_on = w.starts_on, warranty_ends_on = w.ends_on
    FROM (
        SELECT
            (SELECT (r.decided_at AT TIME ZONE app_timezone())::date
             FROM acceptance_reports r
             WHERE r.project_id = target AND r.outcome IN ('sans_reserves', 'avec_reserves', 'tacite')
             ORDER BY r.decided_at DESC LIMIT 1) AS starts_on,
            (SELECT r.warranty_ends_on
             FROM acceptance_reports r
             WHERE r.project_id = target AND r.outcome IN ('sans_reserves', 'avec_reserves', 'tacite')
             ORDER BY r.decided_at DESC LIMIT 1) AS ends_on
    ) w
    WHERE p.id = target;
$$;

-- 7. Ce qui attend le client : les documents, et le PV en attente.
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
    )
    WHERE p.id = target
    RETURNING p.client_id INTO owner;

    IF owner IS NOT NULL THEN
        PERFORM refresh_client_portal_actions(owner);
    END IF;
END;
$$;

CREATE FUNCTION acceptance_reports_touch_project() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM refresh_project_client_actions(OLD.project_id);
        PERFORM refresh_project_warranty(OLD.project_id);
        RETURN OLD;
    END IF;
    PERFORM refresh_project_client_actions(NEW.project_id);
    PERFORM refresh_project_warranty(NEW.project_id);
    RETURN NEW;
END;
$$;

CREATE TRIGGER acceptance_reports_project
AFTER INSERT OR UPDATE OF issued_at, outcome, deleted_at OR DELETE ON acceptance_reports
FOR EACH ROW EXECUTE FUNCTION acceptance_reports_touch_project();

-- Un projet qui porte un PV emis ne change pas de client, comme un projet
-- qui porte des documents publies.
CREATE OR REPLACE FUNCTION projects_keep_evidence_client() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.client_id IS DISTINCT FROM OLD.client_id AND (
        EXISTS (SELECT 1 FROM project_documents d WHERE d.project_id = OLD.id AND d.current_version_id IS NOT NULL)
        OR EXISTS (SELECT 1 FROM acceptance_reports r WHERE r.project_id = OLD.id AND r.issued_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM acknowledgements a WHERE a.project_id = OLD.id)
    ) THEN
        RAISE EXCEPTION USING
            ERRCODE = 'PI410',
            MESSAGE = 'un projet qui porte des documents publies ne change pas de client';
    END IF;

    RETURN NEW;
END;
$$;

-- 8. Notifications : un PV tranche par le client, repute accepte, clos.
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
        'acceptance_closed'
    ));
