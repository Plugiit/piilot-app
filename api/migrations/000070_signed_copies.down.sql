-- Retour avant 000070 : les exemplaires signes disparaissent avec leur table.
-- Les decisions qu'ils ont posees (version acceptee, issue d'un PV ou d'un
-- avenant) restent : elles ne se reecrivent pas, et les gardes en place le
-- refuseraient. Les fichiers restent sur le disque, sans ligne qui les cite.

DROP TABLE signed_copies;

DROP FUNCTION signed_copies_apply();
DROP FUNCTION signed_copies_check();
DROP FUNCTION signed_copies_guard();

UPDATE permissions
SET label = 'Régler la recette et exporter le dossier de preuve d''un projet'
WHERE code = 'documents.manage';
