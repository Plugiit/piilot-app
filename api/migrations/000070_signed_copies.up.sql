-- 1.7.2 : l'exemplaire signe hors plateforme. Conception :
-- docs/documents-de-projet.md, § 1.7.
--
-- Le client a pu signer un devis, un PV ou un avenant sur papier, ou le
-- renvoyer signe par e-mail, plutot que de repondre sur le portail. L'admin
-- depose alors l'exemplaire signe a cote de l'original, et ce depot vaut la
-- decision du client.
--
-- La preuve reste distincte d'un accuse : aucune ligne n'entre dans
-- `acknowledgements`, ni phrase cliquee ni adresse IP du client. La ligne dit
-- « exemplaire signe hors plateforme, depose par X », et porte le fichier
-- signe, son empreinte, la date de signature et le canal de reception.

UPDATE permissions
SET label = 'Régler la recette, déposer les exemplaires signés et exporter le dossier de preuve d''un projet'
WHERE code = 'documents.manage';

CREATE TABLE signed_copies (
    id                   uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    created_at           timestamptz NOT NULL DEFAULT now(),
    project_id           uuid NOT NULL REFERENCES projects (id),
    -- La cible : exactement l'une des trois, comme un accuse. Sans cascade :
    -- l'effacement RGPD les retire d'abord, en le declarant.
    document_version_id  uuid REFERENCES project_document_versions (id),
    acceptance_report_id uuid REFERENCES acceptance_reports (id),
    amendment_id         uuid REFERENCES project_amendments (id),
    -- Empreinte de l'original que l'exemplaire signe, recopiee et verifiee a
    -- l'insertion : la ligne se verifie seule.
    original_sha256      bytea NOT NULL,
    -- L'issue que ce depot a portee : accepte (version, avenant), ou
    -- sans_reserves, avec_reserves, refus (PV). Nulle pour un complement (la
    -- cible avait deja sa decision) et pour un remplacement.
    decision             text,
    -- Reserves et motif d'un PV, saisis par l'admin d'apres l'exemplaire.
    input                jsonb NOT NULL DEFAULT '{}'::jsonb,
    -- Date de signature : elle date la decision (et ouvre la garantie d'un PV).
    signed_on            date NOT NULL,
    channel              text NOT NULL,
    note                 text NOT NULL DEFAULT '',
    -- L'exemplaire signe : un PDF, dont l'empreinte est calculee pendant
    -- l'ecriture sur le disque, jamais recue.
    filename             text NOT NULL,
    content_type         text NOT NULL,
    size_bytes           bigint NOT NULL,
    storage_key          text NOT NULL UNIQUE,
    sha256               bytea NOT NULL,
    -- L'admin qui l'a depose, et ce qui l'identifiait a ce moment.
    uploaded_by          uuid REFERENCES users (id) ON DELETE SET NULL,
    uploader_email       text NOT NULL,
    uploader_name        text NOT NULL,
    -- Remplacement d'un fichier depose par erreur : la ligne remplacee reste,
    -- et la chaine est lineaire (une ligne n'est remplacee qu'une fois).
    replaces_id          uuid UNIQUE REFERENCES signed_copies (id),
    replace_reason       text NOT NULL DEFAULT '',
    -- Le fichier remplace etait la piece d'un autre client : au remplacement,
    -- l'admin l'efface. La ligne reste (dates, empreintes, motif porte par la
    -- ligne qui la remplace) ; le fichier quitte le disque, et son nom et la
    -- note partent avec lui. Nul : le fichier est la.
    file_erased_at       timestamptz,

    CONSTRAINT signed_copies_owner
        CHECK (num_nonnulls(document_version_id, acceptance_report_id, amendment_id) = 1),
    CONSTRAINT signed_copies_decision_check CHECK (
        decision IS NULL
     OR (document_version_id  IS NOT NULL AND decision = 'accepte')
     OR (acceptance_report_id IS NOT NULL AND decision IN ('sans_reserves', 'avec_reserves', 'refus'))
     OR (amendment_id         IS NOT NULL AND decision = 'accepte')),
    CONSTRAINT signed_copies_channel_check
        CHECK (channel IN ('email', 'courrier', 'signature_electronique', 'autre')),
    -- Un remplacement ne decide rien et dit pourquoi.
    CONSTRAINT signed_copies_replace_check CHECK (
        (replaces_id IS NULL AND replace_reason = '')
     OR (replaces_id IS NOT NULL AND decision IS NULL AND char_length(btrim(replace_reason)) >= 10)),
    CONSTRAINT signed_copies_note_check CHECK (char_length(note) <= 2000),
    CONSTRAINT signed_copies_pdf_check CHECK (content_type = 'application/pdf'),
    CONSTRAINT signed_copies_size_check CHECK (size_bytes > 0),
    CONSTRAINT signed_copies_sha256_check CHECK (octet_length(sha256) = 32),
    CONSTRAINT signed_copies_original_check CHECK (octet_length(original_sha256) = 32),
    CONSTRAINT signed_copies_filename_check CHECK (btrim(filename) <> '' OR file_erased_at IS NOT NULL),
    CONSTRAINT signed_copies_erased_check CHECK (file_erased_at IS NULL OR (filename = '' AND note = ''))
);

-- Un seul premier depot par cible ; les suivants la remplacent.
CREATE UNIQUE INDEX signed_copies_version_unique
    ON signed_copies (document_version_id) WHERE document_version_id IS NOT NULL AND replaces_id IS NULL;
CREATE UNIQUE INDEX signed_copies_report_unique
    ON signed_copies (acceptance_report_id) WHERE acceptance_report_id IS NOT NULL AND replaces_id IS NULL;
CREATE UNIQUE INDEX signed_copies_amendment_unique
    ON signed_copies (amendment_id) WHERE amendment_id IS NOT NULL AND replaces_id IS NULL;
-- Les ecrans lisent toute la chaine d'une cible.
CREATE INDEX signed_copies_version_idx
    ON signed_copies (document_version_id, created_at) WHERE document_version_id IS NOT NULL;
CREATE INDEX signed_copies_report_idx
    ON signed_copies (acceptance_report_id, created_at) WHERE acceptance_report_id IS NOT NULL;
CREATE INDEX signed_copies_amendment_idx
    ON signed_copies (amendment_id, created_at) WHERE amendment_id IS NOT NULL;
CREATE INDEX signed_copies_project_idx ON signed_copies (project_id, created_at);
-- La purge quotidienne repasse sur les fichiers effaces.
CREATE INDEX signed_copies_erased_idx ON signed_copies (file_erased_at) WHERE file_erased_at IS NOT NULL;

-- En ajout seul, avec la garde des accuses : seule la cle vers le compte de
-- l'admin se remet a nul quand il disparait. L'effacement RGPD le declare.
--
-- Une exception, le fichier d'un autre client : il s'efface au remplacement
-- (la ligne qui le remplace est de cette transaction), une seule fois, et
-- seuls son nom et la note partent avec lui.
CREATE FUNCTION signed_copies_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF current_setting('piilot.evidence_purge', true) = 'on' THEN
        RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
    END IF;

    IF TG_OP = 'UPDATE'
       AND ROW(NEW.id, NEW.created_at, NEW.project_id, NEW.document_version_id, NEW.acceptance_report_id,
               NEW.amendment_id, NEW.original_sha256, NEW.decision, NEW.input, NEW.signed_on, NEW.channel,
               NEW.content_type, NEW.size_bytes, NEW.storage_key, NEW.sha256, NEW.uploaded_by,
               NEW.uploader_email, NEW.uploader_name, NEW.replaces_id, NEW.replace_reason)
           IS NOT DISTINCT FROM
           ROW(OLD.id, OLD.created_at, OLD.project_id, OLD.document_version_id, OLD.acceptance_report_id,
               OLD.amendment_id, OLD.original_sha256, OLD.decision, OLD.input, OLD.signed_on, OLD.channel,
               OLD.content_type, OLD.size_bytes, OLD.storage_key, OLD.sha256, OLD.uploaded_by,
               OLD.uploader_email, OLD.uploader_name, OLD.replaces_id, OLD.replace_reason)
       AND OLD.file_erased_at IS NULL AND NEW.file_erased_at = now()
       AND NEW.filename = '' AND NEW.note = ''
       AND EXISTS (SELECT 1 FROM signed_copies n WHERE n.replaces_id = OLD.id AND n.created_at = now()) THEN
        RETURN NEW;
    END IF;

    IF TG_OP = 'UPDATE'
       AND ROW(NEW.id, NEW.created_at, NEW.project_id, NEW.document_version_id, NEW.acceptance_report_id,
               NEW.amendment_id, NEW.original_sha256, NEW.decision, NEW.input, NEW.signed_on, NEW.channel,
               NEW.note, NEW.filename, NEW.content_type, NEW.size_bytes, NEW.storage_key, NEW.sha256,
               NEW.uploader_email, NEW.uploader_name, NEW.replaces_id, NEW.replace_reason, NEW.file_erased_at)
           IS NOT DISTINCT FROM
           ROW(OLD.id, OLD.created_at, OLD.project_id, OLD.document_version_id, OLD.acceptance_report_id,
               OLD.amendment_id, OLD.original_sha256, OLD.decision, OLD.input, OLD.signed_on, OLD.channel,
               OLD.note, OLD.filename, OLD.content_type, OLD.size_bytes, OLD.storage_key, OLD.sha256,
               OLD.uploader_email, OLD.uploader_name, OLD.replaces_id, OLD.replace_reason, OLD.file_erased_at)
       AND (NEW.uploaded_by IS NULL OR NEW.uploaded_by = OLD.uploaded_by) THEN
        RETURN NEW;
    END IF;

    RAISE EXCEPTION 'signed_copies est en ajout seul';
END;
$$;

CREATE TRIGGER signed_copies_append_only
BEFORE UPDATE OR DELETE ON signed_copies
FOR EACH ROW EXECUTE FUNCTION signed_copies_guard();

-- L'exemplaire porte sur ce qu'il dit : la cible est de son projet, avec son
-- empreinte, et dans l'etat que son issue suppose. Un depot qui decide vise
-- une cible en attente ; un complement, une cible deja acceptee (un refus ou
-- un retrait reste ce qu'il est) ; un remplacement garde la cible, la date et
-- le canal de ce qu'il remplace.
CREATE FUNCTION signed_copies_check() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    prev signed_copies;
BEGIN
    -- Un fichier ne s'efface qu'au remplacement de sa ligne, jamais a
    -- l'insertion.
    IF NEW.file_erased_at IS NOT NULL THEN
        RAISE EXCEPTION 'un exemplaire signe ne se depose pas deja efface';
    END IF;

    IF NEW.replaces_id IS NOT NULL THEN
        SELECT * INTO prev FROM signed_copies WHERE id = NEW.replaces_id;
        IF NOT FOUND
           OR prev.project_id <> NEW.project_id
           OR prev.document_version_id IS DISTINCT FROM NEW.document_version_id
           OR prev.acceptance_report_id IS DISTINCT FROM NEW.acceptance_report_id
           OR prev.amendment_id IS DISTINCT FROM NEW.amendment_id
           OR prev.original_sha256 <> NEW.original_sha256
           OR prev.signed_on <> NEW.signed_on
           OR prev.channel <> NEW.channel THEN
            RAISE EXCEPTION 'un remplacement garde la cible, la date et le canal de l''exemplaire remplace';
        END IF;
        RETURN NEW;
    END IF;

    IF NEW.document_version_id IS NOT NULL AND NOT EXISTS (
        SELECT 1
        FROM project_document_versions v
        JOIN project_documents d ON d.id = v.document_id
        WHERE v.id = NEW.document_version_id
          AND v.published_at IS NOT NULL
          AND v.sha256 = NEW.original_sha256
          AND d.project_id = NEW.project_id
          AND d.expects = 'acceptation'
          AND CASE WHEN NEW.decision IS NULL THEN v.accepted_at IS NOT NULL
                   ELSE v.accepted_at IS NULL AND d.current_version_id = v.id END
    ) THEN
        RAISE EXCEPTION 'un exemplaire signe porte sur une version publiee a accepter, de son projet, avec son empreinte';
    END IF;

    IF NEW.acceptance_report_id IS NOT NULL AND NOT EXISTS (
        SELECT 1
        FROM acceptance_reports r
        WHERE r.id = NEW.acceptance_report_id
          AND r.issued_at IS NOT NULL
          AND r.content_sha256 = NEW.original_sha256
          AND r.project_id = NEW.project_id
          AND CASE WHEN NEW.decision IS NULL THEN r.outcome IN ('sans_reserves', 'avec_reserves', 'tacite')
                   ELSE r.outcome IS NULL END
    ) THEN
        RAISE EXCEPTION 'un exemplaire signe porte sur un PV emis, de son projet, avec son empreinte';
    END IF;

    IF NEW.amendment_id IS NOT NULL AND NOT EXISTS (
        SELECT 1
        FROM project_amendments m
        WHERE m.id = NEW.amendment_id
          AND m.issued_at IS NOT NULL
          AND m.content_sha256 = NEW.original_sha256
          AND m.project_id = NEW.project_id
          AND CASE WHEN NEW.decision IS NULL THEN m.outcome = 'accepte'
                   ELSE m.outcome IS NULL AND m.withdrawn_at IS NULL END
    ) THEN
        RAISE EXCEPTION 'un exemplaire signe porte sur un avenant emis, de son projet, avec son empreinte';
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER signed_copies_check
BEFORE INSERT ON signed_copies
FOR EACH ROW EXECUTE FUNCTION signed_copies_check();

-- Ce que le depot change ailleurs, comme un accuse : l'acceptation de la
-- version, l'issue du PV ou de l'avenant, a la date de signature (minuit,
-- fuseau de l'application). Le reste suit par les declencheurs en place :
-- blocage d'etape, ce qui attend le client, garantie et cloture du PV,
-- livrables valides (000069).
--
-- Les dates d'une version ne s'ecrivent que depuis un declencheur (garde de
-- 000065, profondeur 2) : celui-ci en est un, au meme niveau que celui des
-- accuses.
CREATE FUNCTION signed_copies_apply() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    decided timestamptz := NEW.signed_on::timestamp AT TIME ZONE app_timezone();
BEGIN
    IF NEW.decision IS NULL THEN
        RETURN NULL;
    END IF;

    -- Une ligne qui porte une decision l'a posee, ou rien ne s'ecrit : la
    -- cible deja decidee entre le controle et ici ferait d'elle l'auteur d'une
    -- decision qui n'est pas la sienne.
    IF NEW.document_version_id IS NOT NULL THEN
        UPDATE project_document_versions
        SET accepted_at = decided
        WHERE id = NEW.document_version_id AND accepted_at IS NULL;
    END IF;

    IF NEW.acceptance_report_id IS NOT NULL THEN
        UPDATE acceptance_reports
        SET outcome = NEW.decision, decided_at = decided, updated_at = now()
        WHERE id = NEW.acceptance_report_id AND outcome IS NULL;
    END IF;

    IF NEW.amendment_id IS NOT NULL THEN
        UPDATE project_amendments
        SET outcome = NEW.decision, decided_at = decided, updated_at = now()
        WHERE id = NEW.amendment_id AND outcome IS NULL AND withdrawn_at IS NULL;
    END IF;

    IF NOT FOUND THEN
        RAISE EXCEPTION 'la piece visee par l''exemplaire signe a deja sa decision';
    END IF;

    RETURN NULL;
END;
$$;

CREATE TRIGGER signed_copies_apply
AFTER INSERT ON signed_copies
FOR EACH ROW EXECUTE FUNCTION signed_copies_apply();
