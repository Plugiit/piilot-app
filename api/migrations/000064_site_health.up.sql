-- Sante du site sur le portail : l'equipe apprend l'ouverture d'un incident
-- par la cloche et par e-mail, comme une sauvegarde qui manque.

-- Un incident se traite une fois : alerte envoyee, ou ecartee (site sans
-- projet en production, palier d'une heure). Ceux qui existent deja le sont
-- d'office : la mise a jour ne doit pas reveiller tout l'historique.
ALTER TABLE uptime_incidents ADD COLUMN alerted_at timestamptz;
UPDATE uptime_incidents SET alerted_at = created_at;
CREATE INDEX uptime_incidents_to_alert ON uptime_incidents (created_at) WHERE alerted_at IS NULL;

-- La derniere alerte envoyee pour le site : un site qui tombe trois fois dans
-- l'heure ne previent qu'une fois.
ALTER TABLE uptime_monitors ADD COLUMN last_alert_at timestamptz;

-- Les incidents du mois d'un site, lus par leur fin : l'index par debut ne
-- borne que par le haut, et relirait tout l'historique du site a chaque
-- affichage du portail. Un incident en cours finit a l'infini.
CREATE INDEX uptime_incidents_month ON uptime_incidents (monitor_id, (coalesce(ended_at, 'infinity'::timestamptz)));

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
        'site_incident_opened'
    ));
