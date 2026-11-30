DROP TRIGGER IF EXISTS acceptance_reports_validate_deliverables ON acceptance_reports;
DROP FUNCTION IF EXISTS acceptance_reports_validate_deliverables();

DROP INDEX IF EXISTS deliverable_versions_report_idx;

ALTER TABLE deliverable_versions
    DROP CONSTRAINT IF EXISTS deliverable_versions_report_check,
    DROP COLUMN IF EXISTS decided_by_report;
