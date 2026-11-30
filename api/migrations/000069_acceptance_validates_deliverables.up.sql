-- 1.7.1 : un PV de recette clos valide les livrables qu'il recette.
--
-- Accepte sans reserves, repute accepte, ou clos a la levee de sa derniere
-- reserve : le client a accepte la livraison decrite. Chaque version recettee
-- encore en attente passe donc « validee » dans le circuit des livrables, avec
-- la date de la cloture et le PV pour origine. Une version deja tranchee ne
-- bouge pas : une decision rendue ne se reecrit pas.
--
-- Un declencheur plutot que l'applicatif : la derniere reserve se leve par le
-- statut d'un ticket, qui change par plusieurs chemins (fiche, tableau,
-- e-mail, Git). La trace applicative (notifications, journal) suit, posee par
-- le service des PV.

ALTER TABLE deliverable_versions
    -- Le PV dont la cloture a valide cette version. Nul pour une decision
    -- rendue dans le circuit des livrables.
    ADD COLUMN decided_by_report uuid REFERENCES acceptance_reports (id) ON DELETE SET NULL,
    ADD CONSTRAINT deliverable_versions_report_check
        CHECK (decided_by_report IS NULL OR decision = 'valide');

CREATE INDEX deliverable_versions_report_idx
    ON deliverable_versions (decided_by_report) WHERE decided_by_report IS NOT NULL;

-- Le PV se clot dans un declencheur BEFORE (issue, ou compteur de reserves) :
-- un AFTER UPDATE OF closed_at ne partirait pas, la colonne n'etant pas dans
-- la commande. D'ou un AFTER UPDATE filtre par WHEN.
--
-- L'auteur est le compte du client qui a repondu au PV ; nul pour un PV
-- repute accepte, que personne n'a signe.
CREATE FUNCTION acceptance_reports_validate_deliverables() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE deliverable_versions v
    SET decision = 'valide',
        decided_at = NEW.closed_at,
        decided_by = (SELECT a.user_id FROM acknowledgements a WHERE a.acceptance_report_id = NEW.id),
        decided_by_report = NEW.id
    FROM acceptance_report_items i
    WHERE i.report_id = NEW.id
      AND v.id = i.deliverable_version_id
      AND v.decision = 'en_attente';

    RETURN NULL;
END;
$$;

CREATE TRIGGER acceptance_reports_validate_deliverables
AFTER UPDATE ON acceptance_reports
FOR EACH ROW
WHEN (OLD.closed_at IS NULL AND NEW.closed_at IS NOT NULL)
EXECUTE FUNCTION acceptance_reports_validate_deliverables();
