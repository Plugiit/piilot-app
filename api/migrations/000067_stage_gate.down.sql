DROP TRIGGER projects_stage_gate ON projects;
DROP FUNCTION projects_stage_gate();
DROP FUNCTION project_stage_missing(uuid, boolean, boolean, text);
DROP FUNCTION project_acceptance_granted(uuid);
DROP FUNCTION project_document_accepted(uuid, text);

UPDATE permissions SET label = 'Régler la recette et exporter le dossier de preuve d''un projet'
WHERE code = 'documents.manage';

DROP TABLE project_stage_overrides;
ALTER TABLE projects DROP COLUMN personal_data;
