-- 1.7, documents de projet, lot 3 : les etapes bloquees. Conception :
-- docs/documents-de-projet.md, § 2.
--
-- Un projet client n'entre en production qu'avec son devis et son cahier des
-- charges acceptes, la question des donnees personnelles tranchee (et le DPA
-- accepte s'il y en a) ; il ne passe en livre ou en hebergement qu'avec, en
-- plus, son dernier PV clos. La regle tient ici, en un seul endroit, qu'aucun
-- chemin d'ecriture du statut ne peut oublier : formulaire, import, actions en
-- masse ou connecteur a venir.

-- 1. Le projet traite-t-il des donnees personnelles ? Nul : la question n'a
-- pas ete posee, et l'entree en production l'exige.
ALTER TABLE projects ADD COLUMN personal_data boolean;

-- 2. Les passages faits malgre un manque. Une table en plus du journal
-- d'audit : celui-ci est purge, la derogation reste lisible sur la fiche du
-- projet aussi longtemps que lui.
CREATE TABLE project_stage_overrides (
    id               uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    project_id       uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    -- '' a la creation.
    from_status      text NOT NULL,
    to_status        text NOT NULL,
    -- Ce qui manquait a ce moment-la.
    missing          text[] NOT NULL,
    reason           text NOT NULL,
    created_by       uuid REFERENCES users (id) ON DELETE SET NULL,
    created_by_email text NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT project_stage_overrides_missing_check CHECK (cardinality(missing) > 0),
    CONSTRAINT project_stage_overrides_reason_check CHECK (char_length(btrim(reason)) >= 10)
);
CREATE INDEX project_stage_overrides_project_idx ON project_stage_overrides (project_id, created_at DESC);

UPDATE permissions SET label = 'Régler la recette, passer outre une étape et exporter le dossier de preuve d''un projet'
WHERE code = 'documents.manage';

-- 3. Ce que chaque etape exige.

-- Il existe un document de ce type, non supprime, dont la version courante
-- est acceptee. Une nouvelle version publiee le fait repasser a accepter.
CREATE FUNCTION project_document_accepted(target uuid, wanted text) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1
        FROM project_documents d
        JOIN project_document_versions v ON v.id = d.current_version_id
        WHERE d.project_id = target AND d.kind = wanted AND d.deleted_at IS NULL AND v.accepted_at IS NOT NULL
    );
$$;

-- Le dernier PV emis du projet est clos : sans reserves ou tacite des sa
-- date, avec reserves a la levee de la derniere. En attente, refuse ou avec
-- des reserves ouvertes, il bloque.
CREATE FUNCTION project_acceptance_granted(target uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT coalesce((
        SELECT r.closed_at IS NOT NULL
        FROM acceptance_reports r
        WHERE r.project_id = target AND r.issued_at IS NOT NULL
        ORDER BY r.issued_at DESC
        LIMIT 1
    ), false);
$$;

-- Ce qui manque pour qu'un projet se trouve dans l'etape `stage`. Une seule
-- definition, lue par le declencheur (qui bloque) et par les ecrans (qui
-- affichent la liste). Les arguments sont les valeurs a venir : un passage
-- qui pose en meme temps le statut et la reponse sur les donnees
-- personnelles se juge sur les deux.
CREATE FUNCTION project_stage_missing(target uuid, internal boolean, personal boolean, stage text)
RETURNS text[] LANGUAGE sql STABLE AS $$
    SELECT CASE
        WHEN internal OR stage NOT IN ('production', 'livre', 'hebergement') THEN '{}'::text[]
        ELSE array_remove(ARRAY[
            CASE WHEN NOT project_document_accepted(target, 'devis') THEN 'devis' END,
            CASE WHEN NOT project_document_accepted(target, 'cahier_des_charges') THEN 'cahier_des_charges' END,
            CASE WHEN personal IS NULL THEN 'donnees_personnelles'
                 WHEN personal AND NOT project_document_accepted(target, 'dpa') THEN 'dpa' END,
            CASE WHEN stage IN ('livre', 'hebergement') AND NOT project_acceptance_granted(target) THEN 'pv_recette' END
        ], NULL)
    END;
$$;

-- 4. Le controle. Une derogation se declare pour la seule transaction en
-- cours et pour ce seul projet (piilot.stage_override), apres l'inscription
-- de son motif.
CREATE FUNCTION projects_stage_gate() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    missing text[];
BEGIN
    -- Ni le statut ni le caractere interne n'ont bouge : rien a controler.
    -- Un projet qui redevient client dans une etape gardee est controle comme
    -- une entree dans cette etape : sinon, cocher « interne » le temps de
    -- changer d'etape suffirait a passer.
    IF TG_OP = 'UPDATE' AND NEW.status = OLD.status
       AND NOT (OLD.is_internal AND NOT NEW.is_internal) THEN
        RETURN NEW;
    END IF;

    missing := project_stage_missing(NEW.id, NEW.is_internal, NEW.personal_data, NEW.status);
    IF cardinality(missing) = 0
       OR current_setting('piilot.stage_override', true) = NEW.id::text THEN
        RETURN NEW;
    END IF;

    RAISE EXCEPTION USING
        ERRCODE = 'PI409',
        MESSAGE = 'stage_blocked',
        DETAIL  = array_to_string(missing, ',');
END;
$$;

CREATE TRIGGER projects_stage_gate
BEFORE INSERT OR UPDATE OF status, is_internal ON projects
FOR EACH ROW EXECUTE FUNCTION projects_stage_gate();
