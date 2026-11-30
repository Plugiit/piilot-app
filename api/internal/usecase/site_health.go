package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/repository/db"
	"github.com/plugiit/piilot-app/api/internal/zone"
)

// La sante d'un site, telle que le portail la montre au client : son etat, sa
// disponibilite, son certificat et les incidents du mois, resumes par une
// pastille. Et, cote agence, l'alerte de l'equipe a l'ouverture d'un incident.
// Tout se lit dans les tables du module : aucun appel a Kuma ici.

const (
	// certExpiringDays : Let's Encrypt renouvelle a trente jours de
	// l'echeance. A quatorze, le renouvellement a echoue : il faut s'en
	// occuper avant que le client ne le voie dans son navigateur.
	certExpiringDays = 14
	// incidentAlertCooldown : un site qui tombe plusieurs fois dans l'heure
	// ne previent qu'une fois ; les incidents suivants restent listes.
	incidentAlertCooldown = time.Hour
	// incidentAlertFreshness : passe ce delai, un incident n'alerte plus. Il
	// ne joue que si la tache d'alerte a echoue plus d'une heure : annoncer
	// alors une panne ancienne, peut-etre finie, ferait plus de bruit que de
	// bien. L'incident est marque sans bruit, et reste liste.
	incidentAlertFreshness = time.Hour
	portalIncidentPageSize = 20
	// maxPortalIncidentPage borne la page demandee : son decalage tient dans
	// un int32, et personne ne lit mille pages d'incidents d'un mois.
	maxPortalIncidentPage = 1000
)

// Les valeurs de la pastille, de la plus douce a la plus grave.
const (
	healthOK          = "ok"
	healthCertificate = "certificate"
	healthIncidents   = "incidents"
	healthDown        = "down"
)

var healthRank = map[string]int{healthOK: 0, healthCertificate: 1, healthIncidents: 2, healthDown: 3}

// SiteCertificate est le certificat TLS d'un site, tel que Kuma le releve.
type SiteCertificate struct {
	// valid, expiring (quatorze jours ou moins) ou invalid (expire, ou
	// refuse par Kuma).
	State string `json:"state"`
	// Nuls quand Kuma donne la validite sans l'echeance.
	DaysLeft *int `json:"days_left"`
	// Deduite des jours restants a la derniere releve : Kuma ne donne pas la
	// date, elle est juste a un jour pres.
	ExpiresOn *string `json:"expires_on"`
}

// certificateOf lit le certificat d'un site ; nul pour un site sans TLS.
func certificateOf(days *int32, valid *bool, seenAt, now time.Time) *SiteCertificate {
	if days == nil && valid == nil {
		return nil
	}
	cert := &SiteCertificate{State: "valid"}
	if days != nil {
		expires := agencyToday(seenAt).AddDate(0, 0, int(*days))
		left := int(expires.Sub(agencyToday(now)).Hours() / 24)
		on := expires.Format(dateLayout)
		cert.DaysLeft, cert.ExpiresOn = &left, &on
		switch {
		case left <= 0:
			cert.State = "invalid"
		case left <= certExpiringDays:
			cert.State = "expiring"
		}
	}
	if valid != nil && !*valid {
		cert.State = "invalid"
	}
	return cert
}

// siteHealth est la pastille d'un site : le plus grave l'emporte. Un site en
// attente ou en maintenance n'est pas en panne : son etat le dit a cote.
func siteHealth(status int16, monthIncidents int, cert *SiteCertificate) string {
	switch {
	case status == 0:
		return healthDown
	case monthIncidents > 0:
		return healthIncidents
	case cert != nil && cert.State != "valid":
		return healthCertificate
	default:
		return healthOK
	}
}

func worstHealth(a, b string) string {
	if healthRank[b] > healthRank[a] {
		return b
	}
	return a
}

// agencyMonth rend le debut du mois de l'agence qui contient now, et celui du
// mois suivant.
func agencyMonth(now time.Time) (time.Time, time.Time) {
	local := now.In(zone.Location())
	start := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, zone.Location())
	return start, start.AddDate(0, 1, 0)
}

// monthIncidentCounts rend le nombre d'incidents du mois par site.
func (s *UptimeService) monthIncidentCounts(ctx context.Context, ids []uuid.UUID, since, until time.Time) (map[uuid.UUID]int, error) {
	out := map[uuid.UUID]int{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.CountPortalMonthIncidents(ctx, db.CountPortalMonthIncidentsParams{MonitorIds: ids, Since: since, Until: until})
	if err != nil {
		return nil, fmt.Errorf("incidents du mois : %w", err)
	}
	for _, r := range rows {
		out[r.MonitorID] = int(r.Incidents)
	}
	return out, nil
}

// --- Page « Sante du site » -------------------------------------------------------

// PortalSiteHealth est la page « Sante du site » d'un projet.
type PortalSiteHealth struct {
	ProjectID   uuid.UUID `json:"project_id"`
	ProjectName string    `json:"project_name"`
	// Premier jour du mois des incidents.
	Month string `json:"month"`
	// La pastille de la page : celle du site le plus mal en point.
	Health    string             `json:"health"`
	Sites     []PortalHealthSite `json:"sites"`
	Incidents PortalIncidentPage `json:"incidents"`
}

// PortalHealthSite est un site de production du projet.
type PortalHealthSite struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	URL    string    `json:"url"`
	Status string    `json:"status"`
	Health string    `json:"health"`
	// Nulle tant qu'aucun controle n'a abouti sur la periode.
	Uptime30d      *float64         `json:"uptime_30d"`
	Days           []UptimeDay      `json:"days"`
	Certificate    *SiteCertificate `json:"certificate"`
	MonthIncidents int              `json:"month_incidents"`
}

// PortalIncident est une panne, dite au client.
type PortalIncident struct {
	ID        uuid.UUID  `json:"id"`
	Site      string     `json:"site"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
	// Nulle tant que la panne dure.
	DurationSeconds *int32 `json:"duration_seconds"`
	// Le libelle clair de la panne. La raison brute de Kuma reste a l'equipe.
	Reason string `json:"reason"`
}

// PortalIncidentPage est une page des incidents du mois.
type PortalIncidentPage struct {
	Items    []PortalIncident `json:"items"`
	Total    int              `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
}

// PortalSiteHealth rend la page d'un projet du client. 404 pour le projet
// d'un autre client, et pour un projet sans site de production surveille :
// il n'y a rien a montrer.
func (s *UptimeService) PortalSiteHealth(ctx context.Context, userID, projectID uuid.UUID, page int) (PortalSiteHealth, error) {
	clientID, err := s.q.PortalClientOf(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && clientID == nil) {
		return PortalSiteHealth{}, domain.ErrNotFound
	}
	if err != nil {
		return PortalSiteHealth{}, fmt.Errorf("lecture du compte : %w", err)
	}
	rows, err := s.q.PortalHealthSites(ctx, db.PortalHealthSitesParams{ProjectID: projectID, ClientID: *clientID})
	if err != nil {
		return PortalSiteHealth{}, fmt.Errorf("sites du projet : %w", err)
	}
	if len(rows) == 0 {
		return PortalSiteHealth{}, domain.ErrNotFound
	}

	now := time.Now()
	today := agencyToday(now)
	since := today.AddDate(0, 0, -(uptimeWindowDays - 1))
	monthStart, monthEnd := agencyMonth(now)
	page, _ = clampPage(page, portalIncidentPageSize)
	page = min(page, maxPortalIncidentPage)

	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	counts, err := s.monthIncidentCounts(ctx, ids, monthStart, monthEnd)
	if err != nil {
		return PortalSiteHealth{}, err
	}
	days, err := s.q.ListUptimeDaysOf(ctx, db.ListUptimeDaysOfParams{MonitorIds: ids, Since: since})
	if err != nil {
		return PortalSiteHealth{}, fmt.Errorf("frise des sites : %w", err)
	}
	type tally struct{ up, down int32 }
	byDay := map[uuid.UUID]map[string]*float64{}
	window := map[uuid.UUID]*tally{}
	for _, d := range days {
		if byDay[d.MonitorID] == nil {
			byDay[d.MonitorID], window[d.MonitorID] = map[string]*float64{}, &tally{}
		}
		byDay[d.MonitorID][d.Day.Format(dateLayout)] = uptimeRatio(d.ChecksUp, d.ChecksDown)
		window[d.MonitorID].up += d.ChecksUp
		window[d.MonitorID].down += d.ChecksDown
	}

	out := PortalSiteHealth{
		ProjectID: projectID, ProjectName: rows[0].ProjectName, Month: monthStart.Format(dateLayout), Health: healthOK,
		Sites: make([]PortalHealthSite, 0, len(rows)),
	}
	total := 0
	for _, r := range rows {
		cert := certificateOf(r.CertDays, r.CertValid, r.LastSeenAt, now)
		site := PortalHealthSite{
			ID: r.ID, Name: r.Name, URL: r.Url, Status: uptimeStatusName[r.Status],
			Health: siteHealth(r.Status, counts[r.ID], cert), Certificate: cert, MonthIncidents: counts[r.ID],
			Days: make([]UptimeDay, 0, uptimeWindowDays),
		}
		if w := window[r.ID]; w != nil {
			site.Uptime30d = uptimeRatio(w.up, w.down)
		}
		for d := since; !d.After(today); d = d.AddDate(0, 0, 1) {
			key := d.Format(dateLayout)
			site.Days = append(site.Days, UptimeDay{Day: key, Uptime: byDay[r.ID][key]})
		}
		out.Health = worstHealth(out.Health, site.Health)
		total += counts[r.ID]
		out.Sites = append(out.Sites, site)
	}

	out.Incidents = PortalIncidentPage{Items: []PortalIncident{}, Total: total, Page: page, PageSize: portalIncidentPageSize}
	if total > 0 {
		incidents, err := s.q.ListPortalMonthIncidents(ctx, db.ListPortalMonthIncidentsParams{
			MonitorIds: ids, Since: monthStart, Until: monthEnd,
			Lim: portalIncidentPageSize, Off: int32((page - 1) * portalIncidentPageSize),
		})
		if err != nil {
			return PortalSiteHealth{}, fmt.Errorf("incidents du mois : %w", err)
		}
		for _, i := range incidents {
			out.Incidents.Items = append(out.Incidents.Items, PortalIncident{
				ID: i.ID, Site: i.MonitorName, StartedAt: i.StartedAt, EndedAt: i.EndedAt,
				DurationSeconds: i.DurationSeconds, Reason: incidentReason(i.Message),
			})
		}
	}
	return out, nil
}

// --- Alerte de l'equipe -----------------------------------------------------------

// AlertIncidents previent l'equipe des incidents ouverts depuis le dernier
// passage, par la cloche et par e-mail, comme une sauvegarde qui manque. Un
// incident ouvert par le webhook comme deduit de la releve passe par ici.
func (s *UptimeService) AlertIncidents(ctx context.Context) error {
	return s.alertIncidentsAt(ctx, time.Now())
}

func (s *UptimeService) alertIncidentsAt(ctx context.Context, now time.Time) error {
	settings, err := s.q.GetUptimeSettings(ctx)
	if err != nil {
		return fmt.Errorf("lecture du module : %w", err)
	}
	rows, err := s.q.ListUptimeIncidentsToAlert(ctx)
	if err != nil {
		return fmt.Errorf("incidents a signaler : %w", err)
	}

	var errs []error
	for _, r := range rows {
		project, err := s.q.UptimeAlertProject(ctx, r.MonitorID)
		hasProject := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			errs = append(errs, fmt.Errorf("projet du site %s : %w", r.MonitorName, err))
			continue
		}

		err = inTx(ctx, s.pool, s.q, func(q *db.Queries) error {
			// Le site d'abord, puis l'incident : l'ordre du webhook et de la
			// releve, qui ecartent ainsi tout interblocage. La derniere alerte,
			// relue sous ce verrou, tient le palier d'une heure meme entre
			// deux incidents du meme passage ou deux instances.
			last, err := q.LockUptimeMonitorAlert(ctx, r.MonitorID)
			if err != nil {
				return fmt.Errorf("verrou du site : %w", err)
			}
			n, err := q.MarkUptimeIncidentAlerted(ctx, db.MarkUptimeIncidentAlertedParams{ID: r.ID, At: &now})
			if err != nil || n == 0 || !incidentAlertDue(settings.Enabled, hasProject, r.CreatedAt, last, now) {
				return err
			}
			subject, message := incidentAlertText(r.MonitorName, project.Name, r.StartedAt, r.EndedAt, r.Message)
			if err := sendSiteAlert(ctx, q, s.canSend, s.hookBase, siteAlert{
				Kind: "site_incident_opened", ProjectID: project.ID, Page: "disponibilite", Subject: subject, Message: message,
				Payload: map[string]any{
					"project_name": project.Name, "site_name": r.MonitorName, "started_at": r.StartedAt,
					"ended_at": r.EndedAt, "message": r.Message,
				},
			}); err != nil {
				return err
			}
			return q.MarkUptimeMonitorAlerted(ctx, db.MarkUptimeMonitorAlertedParams{ID: r.MonitorID, At: &now})
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("alerte de l'incident de %s : %w", r.MonitorName, err))
		}
	}
	return errors.Join(errs...)
}

// incidentAlertDue dit si un incident merite une alerte. Les autres sont
// marques sans bruit : un site lie a aucun projet en production (Kuma le
// signale deja lui-meme), un incident trop ancien, un site qui vient deja de
// prevenir.
func incidentAlertDue(enabled, hasProject bool, createdAt time.Time, lastAlert *time.Time, now time.Time) bool {
	switch {
	case !enabled || !hasProject:
		return false
	case now.Sub(createdAt) > incidentAlertFreshness:
		return false
	case lastAlert != nil && now.Sub(*lastAlert) < incidentAlertCooldown:
		return false
	default:
		return true
	}
}

// incidentAlertText ecrit l'objet et le corps de l'alerte. Un incident deja
// clos au passage de la tache le dit, plutot que d'annoncer une panne finie.
func incidentAlertText(site, project string, startedAt time.Time, endedAt *time.Time, reason string) (string, string) {
	subject := "Site hors ligne · " + site
	message := fmt.Sprintf("Le site %s du projet %s ne répond plus depuis le %s.", site, project, frenchDateTime(startedAt))
	if endedAt != nil {
		message = fmt.Sprintf("Le site %s du projet %s a été hors ligne le %s ; il répond de nouveau depuis %s.",
			site, project, frenchDateTime(startedAt), frenchClock(*endedAt))
	}
	if reason = strings.TrimSpace(reason); reason != "" {
		message += fmt.Sprintf(" Uptime Kuma indique : %s.", strings.TrimSuffix(reason, "."))
	}
	return subject, message
}

// frenchDateTime ecrit « 27 novembre à 15 h 42 », a l'heure de l'agence.
func frenchDateTime(t time.Time) string {
	t = t.In(zone.Location())
	return fmt.Sprintf("%d %s à %s", t.Day(), frenchMonths[t.Month()-1], frenchClock(t))
}

func frenchClock(t time.Time) string {
	t = t.In(zone.Location())
	return fmt.Sprintf("%d h %02d", t.Hour(), t.Minute())
}
