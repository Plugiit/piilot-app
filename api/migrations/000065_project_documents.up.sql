-- 1.7, documents de projet, lot 1 : les documents deposes et les accuses du
-- client. Conception : docs/documents-de-projet.md.
--
-- Un document est un PDF redige ailleurs (devis, cahier des charges, DPA...).
-- Chaque version publiee est figee par son empreinte SHA-256, et ce que le
-- client en dit (« lu », « accepte ») s'ecrit dans une table en ajout seul qui
-- se suffit a elle-meme : le journal d'audit est purge au bout d'un an, la
-- preuve doit durer plus longtemps.

-- 1. Permissions.
--
-- admin les recoit toutes, comme toujours. documents.acknowledge n'a d'effet
-- que sous /client, derriere la garde du role client : un compte de l'agence
-- ne peut pas accepter a la place du client, meme en se l'attribuant.
INSERT INTO permissions (code, label) VALUES
    ('documents.read',        'Consulter les documents de projet'),
    ('documents.write',       'Déposer et publier les documents de projet'),
    ('documents.acknowledge', 'Accuser réception des documents et les accepter (portail)'),
    ('documents.manage',      'Exporter le dossier de preuve d''un projet');

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r JOIN permissions p ON
       (r.code = 'admin'  AND p.code IN ('documents.read', 'documents.write', 'documents.acknowledge', 'documents.manage'))
    OR (r.code = 'team'   AND p.code IN ('documents.read', 'documents.write'))
    OR (r.code = 'client' AND p.code IN ('documents.read', 'documents.acknowledge'));

-- 2. Documents et versions.
--
-- Le document est l'objet durable (« Devis 2026-014 »), ses versions les
-- fichiers successifs, comme pour les livrables. Ils ne vivent pas dans
-- `attachments` : aucune route de suppression ou de partage des pieces
-- jointes ne doit pouvoir toucher une piece acceptee.
CREATE TABLE project_documents (
    id                 uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    project_id         uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    kind               text NOT NULL,
    title              text NOT NULL,
    -- Ce que l'agence attend du client sur chaque version publiee.
    expects            text NOT NULL,
    -- Derniere version publiee ; nulle tant que rien ne l'a ete. Un document
    -- sans version publiee est un brouillon, que le client ne voit pas.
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
    -- Attribue a la publication : le client voit v1, v2, v3 sans trou, meme
    -- quand un brouillon a ete jete entre deux.
    numero        integer,
    filename      text NOT NULL,
    content_type  text NOT NULL,
    size_bytes    bigint NOT NULL,
    storage_key   text NOT NULL UNIQUE,
    -- Calculee par le serveur pendant l'ecriture sur le disque, jamais recue.
    sha256        bytea NOT NULL,
    uploaded_by   uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    published_at  timestamptz,
    published_by  uuid REFERENCES users (id) ON DELETE SET NULL,
    -- Tenus par declencheur depuis les accuses : les listes les lisent sans
    -- jointure ni comptage.
    first_read_at timestamptz,
    accepted_at   timestamptz,

    CONSTRAINT project_document_versions_numero_unique UNIQUE (document_id, numero),
    CONSTRAINT project_document_versions_numero_check CHECK ((numero IS NULL) = (published_at IS NULL)),
    CONSTRAINT project_document_versions_pdf_check CHECK (content_type = 'application/pdf'),
    CONSTRAINT project_document_versions_size_check CHECK (size_bytes > 0),
    CONSTRAINT project_document_versions_sha256_check CHECK (octet_length(sha256) = 32),
    CONSTRAINT project_document_versions_filename_check CHECK (btrim(filename) <> '')
);

ALTER TABLE project_documents
    ADD CONSTRAINT project_documents_current_version_fkey
    FOREIGN KEY (current_version_id) REFERENCES project_document_versions (id);

CREATE INDEX project_documents_project_idx
    ON project_documents (project_id, created_at DESC) WHERE deleted_at IS NULL;
-- Le controle des etapes (lot 3) cherchera « le devis de ce projet ».
CREATE INDEX project_documents_kind_idx
    ON project_documents (project_id, kind) WHERE deleted_at IS NULL;
CREATE INDEX project_document_versions_document_idx
    ON project_document_versions (document_id, created_at DESC);
-- Un seul brouillon a la fois par document.
CREATE UNIQUE INDEX project_document_versions_one_draft
    ON project_document_versions (document_id) WHERE published_at IS NULL;

-- 3. Accuses du client.
--
-- Une ligne par geste du client, qui recopie tout ce qui fait la preuve :
-- l'empreinte de ce qu'il a eu sous les yeux, la phrase exacte qu'il a
-- validee, son identite figee, l'heure, d'ou. La cible est une version de
-- document ; les PV de recette (lot 2) et les avenants (lot 4) s'y
-- ajouteront, chacun par sa colonne.
--
-- Les cles etrangeres sont sans cascade : effacer un projet qui porte des
-- accuses echoue, sauf si l'effacement RGPD les retire d'abord, en le
-- declarant.
CREATE TABLE acknowledgements (
    id                  uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    at                  timestamptz NOT NULL DEFAULT now(),
    project_id          uuid NOT NULL REFERENCES projects (id),
    document_version_id uuid REFERENCES project_document_versions (id),
    decision            text NOT NULL,
    content_sha256      bytea NOT NULL,
    statement           text NOT NULL,
    -- Ce que le client a saisi : vide pour un document, des reserves pour un
    -- PV, un motif de refus pour un avenant.
    input               jsonb NOT NULL DEFAULT '{}'::jsonb,
    user_id             uuid REFERENCES users (id) ON DELETE SET NULL,
    actor_email         text NOT NULL,
    actor_name          text NOT NULL,
    client_id           uuid REFERENCES clients (id) ON DELETE SET NULL,
    client_name         text NOT NULL,
    ip                  text NOT NULL DEFAULT '',
    user_agent          text NOT NULL DEFAULT '',

    CONSTRAINT acknowledgements_owner CHECK (num_nonnulls(document_version_id) = 1),
    CONSTRAINT acknowledgements_decision_check
        CHECK (document_version_id IS NOT NULL AND decision IN ('lu', 'accepte')),
    CONSTRAINT acknowledgements_sha256_check CHECK (octet_length(content_sha256) = 32),
    CONSTRAINT acknowledgements_statement_check CHECK (btrim(statement) <> '')
);

-- Un « lu » et un « accepte » par compte et par version, pas davantage : un
-- second clic rend le premier accuse.
CREATE UNIQUE INDEX acknowledgements_version_unique
    ON acknowledgements (document_version_id, user_id, decision) WHERE document_version_id IS NOT NULL;
CREATE INDEX acknowledgements_project_idx ON acknowledgements (project_id, at DESC);
CREATE INDEX acknowledgements_user_idx ON acknowledgements (user_id, at DESC);
-- La purge probatoire : les accuses qui portent encore une identite.
CREATE INDEX acknowledgements_identity_idx ON acknowledgements (at) WHERE actor_email <> '';

-- 4. Gardes.
--
-- Une version publiee ne change plus. Seuls bougent les deux horodatages
-- tenus par les accuses, une fois chacun et de nul vers une date, et les cles
-- vers les comptes que la suppression d'un compte remet a nul. Une version
-- publiee ne s'efface que dans une transaction qui le declare : l'effacement
-- RGPD d'un client.
CREATE FUNCTION project_document_versions_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF OLD.published_at IS NULL OR current_setting('piilot.evidence_purge', true) = 'on' THEN
            RETURN OLD;
        END IF;
        RAISE EXCEPTION 'une version publiee ne se supprime pas';
    END IF;

    -- Les deux horodatages ne s'ecrivent que depuis le declencheur des accuses
    -- (profondeur 2) : une date d'acceptation sans accuse serait une fausse
    -- preuve.
    IF (NEW.first_read_at IS DISTINCT FROM OLD.first_read_at OR NEW.accepted_at IS DISTINCT FROM OLD.accepted_at)
       AND pg_trigger_depth() < 2 THEN
        RAISE EXCEPTION 'les dates de lecture et d''acceptation viennent des accuses';
    END IF;

    IF OLD.published_at IS NULL THEN
        RETURN NEW;
    END IF;

    IF ROW(NEW.id, NEW.document_id, NEW.numero, NEW.filename, NEW.content_type, NEW.size_bytes,
           NEW.storage_key, NEW.sha256, NEW.created_at, NEW.published_at)
       IS DISTINCT FROM
       ROW(OLD.id, OLD.document_id, OLD.numero, OLD.filename, OLD.content_type, OLD.size_bytes,
           OLD.storage_key, OLD.sha256, OLD.created_at, OLD.published_at) THEN
        RAISE EXCEPTION 'une version publiee ne se modifie pas';
    END IF;

    IF (OLD.first_read_at IS NOT NULL AND NEW.first_read_at IS DISTINCT FROM OLD.first_read_at)
       OR (OLD.accepted_at IS NOT NULL AND NEW.accepted_at IS DISTINCT FROM OLD.accepted_at)
       OR (NEW.uploaded_by IS NOT NULL AND NEW.uploaded_by IS DISTINCT FROM OLD.uploaded_by)
       OR (NEW.published_by IS NOT NULL AND NEW.published_by IS DISTINCT FROM OLD.published_by) THEN
        RAISE EXCEPTION 'une version publiee ne se modifie pas';
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER project_document_versions_guard
BEFORE UPDATE OR DELETE ON project_document_versions
FOR EACH ROW EXECUTE FUNCTION project_document_versions_guard();

-- Un document publie garde son type, ce qu'il attend et son projet, ne
-- redevient pas brouillon et ne se supprime pas : le client l'a eu sous les
-- yeux.
CREATE FUNCTION project_documents_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    -- La version courante est une version publiee de ce document, et d'aucun
    -- autre : la cle etrangere ne porte que sur l'identifiant.
    IF NEW.current_version_id IS DISTINCT FROM OLD.current_version_id
       AND NEW.current_version_id IS NOT NULL
       AND NOT EXISTS (
           SELECT 1 FROM project_document_versions v
           WHERE v.id = NEW.current_version_id AND v.document_id = NEW.id AND v.published_at IS NOT NULL
       ) THEN
        RAISE EXCEPTION 'la version courante doit etre une version publiee du document';
    END IF;

    IF OLD.current_version_id IS NULL THEN
        RETURN NEW;
    END IF;

    IF NEW.deleted_at IS NOT NULL AND OLD.deleted_at IS NULL THEN
        RAISE EXCEPTION 'un document publie ne se supprime pas';
    END IF;

    IF NEW.current_version_id IS NULL THEN
        RAISE EXCEPTION 'un document publie ne redevient pas brouillon';
    END IF;

    IF NEW.kind <> OLD.kind OR NEW.expects <> OLD.expects OR NEW.project_id <> OLD.project_id THEN
        RAISE EXCEPTION 'un document publie garde son type, son attente et son projet';
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER project_documents_guard
BEFORE UPDATE ON project_documents
FOR EACH ROW EXECUTE FUNCTION project_documents_guard();

-- Un accuse ne se modifie jamais. Deux exceptions : les cles vers le compte et
-- le client remises a nul quand ils disparaissent (les valeurs figees
-- restent), et la purge probatoire ou l'effacement RGPD, qui le declarent.
CREATE FUNCTION acknowledgements_guard() RETURNS trigger LANGUAGE plpgsql AS $$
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

CREATE TRIGGER acknowledgements_append_only
BEFORE UPDATE OR DELETE ON acknowledgements
FOR EACH ROW EXECUTE FUNCTION acknowledgements_guard();

-- Un accuse recopie le projet et l'empreinte de la version qu'il vise : la
-- base verifie qu'ils sont bien les siens, et que la version est publiee.
CREATE FUNCTION acknowledgements_check() RETURNS trigger LANGUAGE plpgsql AS $$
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

CREATE TRIGGER acknowledgements_check
BEFORE INSERT ON acknowledgements
FOR EACH ROW EXECUTE FUNCTION acknowledgements_check();

-- 5. Ce que l'accuse change ailleurs.
--
-- La version garde la date de sa premiere lecture et de son acceptation : les
-- listes et le controle des etapes les lisent sans relire les accuses.
CREATE FUNCTION acknowledgements_apply() RETURNS trigger LANGUAGE plpgsql AS $$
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

CREATE TRIGGER acknowledgements_apply
AFTER INSERT ON acknowledgements
FOR EACH ROW EXECUTE FUNCTION acknowledgements_apply();

-- 6. Ce qui attend le client.
--
-- Par projet : les documents dont la version courante attend encore le geste
-- prevu. Par client : la somme sur ses projets, pour l'accueil du portail.
-- Recomptes a l'ecriture, une poignee de lignes, comme les autres compteurs.
ALTER TABLE projects ADD COLUMN client_actions_pending integer NOT NULL DEFAULT 0;
ALTER TABLE clients ADD COLUMN portal_actions_pending integer NOT NULL DEFAULT 0;

CREATE FUNCTION refresh_client_portal_actions(target uuid) RETURNS void LANGUAGE sql AS $$
    UPDATE clients c
    SET portal_actions_pending = (
        SELECT coalesce(sum(p.client_actions_pending), 0)
        FROM projects p
        WHERE p.client_id = target AND p.deleted_at IS NULL AND NOT p.is_internal
    )
    WHERE c.id = target;
$$;

CREATE FUNCTION refresh_project_client_actions(target uuid) RETURNS void LANGUAGE plpgsql AS $$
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

CREATE FUNCTION project_documents_touch_client_actions() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM refresh_project_client_actions(OLD.project_id);
        RETURN OLD;
    END IF;

    PERFORM refresh_project_client_actions(NEW.project_id);
    RETURN NEW;
END;
$$;

CREATE TRIGGER project_documents_client_actions
AFTER INSERT OR UPDATE OF current_version_id, deleted_at, expects OR DELETE ON project_documents
FOR EACH ROW EXECUTE FUNCTION project_documents_touch_client_actions();

-- Un accuse change la version sans toucher au document : le declencheur
-- precedent ne le verrait pas passer.
CREATE FUNCTION project_document_versions_touch_client_actions() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    target uuid;
BEGIN
    SELECT project_id INTO target FROM project_documents WHERE id = NEW.document_id;
    IF target IS NOT NULL THEN
        PERFORM refresh_project_client_actions(target);
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER project_document_versions_client_actions
AFTER UPDATE OF first_read_at, accepted_at ON project_document_versions
FOR EACH ROW EXECUTE FUNCTION project_document_versions_touch_client_actions();

-- Un projet qui change de client, devient interne ou part : la somme de
-- chaque client concerne se refait.
CREATE FUNCTION projects_touch_portal_actions() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM refresh_client_portal_actions(NEW.client_id);
    IF NEW.client_id <> OLD.client_id THEN
        PERFORM refresh_client_portal_actions(OLD.client_id);
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER projects_portal_actions
AFTER UPDATE OF client_id, is_internal, deleted_at ON projects
FOR EACH ROW EXECUTE FUNCTION projects_touch_portal_actions();

-- Un projet qui porte des documents publies ou des accuses ne change pas de
-- client : le nouveau client lirait les pieces et les accuses de l'ancien, et
-- la conservation des preuves suivrait le mauvais client.
CREATE FUNCTION projects_keep_evidence_client() RETURNS trigger LANGUAGE plpgsql AS $$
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

CREATE TRIGGER projects_keep_evidence_client
BEFORE UPDATE OF client_id ON projects
FOR EACH ROW EXECUTE FUNCTION projects_keep_evidence_client();

-- 7. Effacement RGPD : le motif d'un effacement force malgre la conservation
-- des preuves. Vide quand rien n'etait conserve.
ALTER TABLE rgpd_erasures ADD COLUMN evidence_override_reason text NOT NULL DEFAULT '';

-- 8. Un document accepte previent l'equipe du projet.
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
