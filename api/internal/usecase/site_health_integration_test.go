//go:build integration

package usecase_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/usecase"
	"github.com/plugiit/piilot-app/api/internal/zone"
)

// incidentAlerts compte les alertes d'incident d'un projet : cloches et
// e-mails.
func incidentAlerts(t *testing.T, pool *pgxpool.Pool, projectID uuid.UUID) (bells, mails int) {
	t.Helper()
	ctx := context.Background()
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE kind = 'site_incident_opened' AND project_id = $1`, projectID).Scan(&bells); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM email_outbox WHERE kind = 'site_alert' AND subject LIKE 'Site hors ligne%'
		AND html_body LIKE '%' || $1 || '/parametres/disponibilite%'`, projectID.String()).Scan(&mails); err != nil {
		t.Fatal(err)
	}
	return bells, mails
}

func pendingIncidentAlerts(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM uptime_incidents WHERE alerted_at IS NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestLEquipeEstAlerteeUneFoisALOuvertureDUnIncident(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	createUser(t, pool, "admin")
	svc, kuma := newUptime(t, pool)
	if err := svc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	sites := monitorsByName(t, svc)
	projectID := newProject(t, pool, 0)
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM notifications WHERE kind = 'site_incident_opened' AND project_id = $1`, projectID)
		_, _ = pool.Exec(bg, `DELETE FROM email_outbox WHERE kind = 'site_alert' AND html_body LIKE '%' || $1 || '%'`, projectID.String())
	})
	if _, err := svc.SetProjectSites(ctx, projectID, []usecase.ProjectSiteInput{
		{MonitorID: sites["Vitrine"].ID, Environment: "prod"},
		{MonitorID: sites["Preprod"].ID, Environment: "preprod"},
	}); err != nil {
		t.Fatal(err)
	}

	// La panne poussee par le webhook : l'alerte part au passage suivant,
	// avec la raison donnee par Kuma.
	settings, err := svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	token := webhookToken(t, settings.WebhookURL)
	down := fmt.Sprintf(`{"heartbeat":{"monitorID":1,"status":0,"time":%q,"msg":"timeout"},"monitor":{"id":1,"name":"Vitrine"}}`,
		time.Now().UTC().Format("2006-01-02 15:04:05.000"))
	if res, err := svc.Webhook(ctx, "kuma", token, []byte(down)); err != nil || res.Outcome != "recorded" {
		t.Fatalf("panne poussee : %+v, %v", res, err)
	}
	if err := svc.AlertIncidents(ctx); err != nil {
		t.Fatal(err)
	}
	bells, mails := incidentAlerts(t, pool, projectID)
	if bells == 0 || mails != bells {
		t.Fatalf("alerte : %d cloches, %d e-mails", bells, mails)
	}
	var body string
	if err := pool.QueryRow(ctx, `SELECT text_body FROM email_outbox WHERE kind = 'site_alert' AND html_body LIKE '%' || $1 || '%' LIMIT 1`, projectID.String()).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if want := "Uptime Kuma indique : timeout."; !strings.Contains(body, want) {
		t.Errorf("e-mail sans la raison : %q", body)
	}

	// Un second passage ne renvoie rien : l'incident est traite.
	if err := svc.AlertIncidents(ctx); err != nil {
		t.Fatal(err)
	}
	if b, _ := incidentAlerts(t, pool, projectID); b != bells {
		t.Errorf("alerte renvoyee : %d cloches, %d attendues", b, bells)
	}

	// Le site revient puis retombe dans l'heure : l'incident est liste, pas
	// annonce une seconde fois. La preproduction ne previent jamais.
	kuma.set("Vitrine", 1)
	if err := svc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	kuma.set("Vitrine", 0)
	kuma.set("Preprod", 0)
	if err := svc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	if n := pendingIncidentAlerts(t, pool); n != 2 {
		t.Fatalf("incidents a traiter : %d, attendu 2", n)
	}
	if err := svc.AlertIncidents(ctx); err != nil {
		t.Fatal(err)
	}
	if b, _ := incidentAlerts(t, pool, projectID); b != bells {
		t.Errorf("palier d'une heure ignore : %d cloches, %d attendues", b, bells)
	}
	if n := pendingIncidentAlerts(t, pool); n != 0 {
		t.Errorf("incidents restes a traiter : %d", n)
	}
}

func TestLeClientVoitLaSanteDeSonSite(t *testing.T) {
	_, pool := newService(t)
	ctx := context.Background()
	svc, _ := newUptime(t, pool)
	if err := svc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	sites := monitorsByName(t, svc)
	client := newPortalClient(t, pool)
	if _, err := svc.SetProjectSites(ctx, client.projectID, []usecase.ProjectSiteInput{
		{MonitorID: sites["Vitrine"].ID, Environment: "prod"},
		{MonitorID: sites["Preprod"].ID, Environment: "preprod"},
	}); err != nil {
		t.Fatal(err)
	}
	vitrine := sites["Vitrine"].ID

	// Rien ce mois-ci, certificat loin de son echeance : tout va bien.
	if _, err := pool.Exec(ctx, `UPDATE uptime_monitors SET cert_days = 80, cert_valid = true WHERE id = $1`, vitrine); err != nil {
		t.Fatal(err)
	}
	health, err := svc.PortalSiteHealth(ctx, client.userID, client.projectID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if health.Health != "ok" || len(health.Sites) != 1 || health.Sites[0].Name != "Vitrine" || len(health.Sites[0].Days) != 30 ||
		health.Sites[0].Certificate == nil || health.Sites[0].Certificate.State != "valid" || health.Incidents.Total != 0 {
		t.Fatalf("tout va bien : %+v", health)
	}

	// Trois incidents : un du mois, un commence le mois precedent et clos
	// dans celui-ci, un du mois precedent seul, qui n'a pas sa place ici.
	loc := zone.Location()
	now := time.Now().In(loc)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	// Postgres garde la microseconde : l'heure relue doit pouvoir s'egaler.
	recent := now.Add(-10 * time.Minute).Truncate(time.Microsecond)
	if recent.Before(monthStart) {
		recent = monthStart.Add(time.Minute)
	}
	for _, span := range [][2]time.Time{
		{recent, recent.Add(4 * time.Minute)},
		{monthStart.Add(-time.Hour), monthStart.Add(time.Hour)},
		{monthStart.AddDate(0, 0, -5), monthStart.AddDate(0, 0, -5).Add(time.Hour)},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO uptime_incidents (monitor_id, started_at, ended_at, message, source, alerted_at)
			VALUES ($1, $2, $3, 'timeout of 48000ms exceeded', 'webhook', now())`, vitrine, span[0], span[1]); err != nil {
			t.Fatal(err)
		}
	}
	// Et le certificat approche de son echeance.
	if _, err := pool.Exec(ctx, `UPDATE uptime_monitors SET cert_days = 9 WHERE id = $1`, vitrine); err != nil {
		t.Fatal(err)
	}
	health, err = svc.PortalSiteHealth(ctx, client.userID, client.projectID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if health.Health != "incidents" || health.Sites[0].MonthIncidents != 2 || health.Incidents.Total != 2 || len(health.Incidents.Items) != 2 ||
		health.Month != monthStart.Format("2006-01-02") || health.ProjectName == "" {
		t.Fatalf("incidents du mois : %+v", health)
	}
	if first := health.Incidents.Items[0]; !first.StartedAt.Equal(recent) || first.Site != "Vitrine" || first.Reason != "Le site ne répondait pas" {
		t.Errorf("le plus recent d'abord : %+v", first)
	}
	// La reponse de l'API, telle que le portail la recoit : le libelle, jamais
	// la raison brute de Kuma.
	body, err := json.Marshal(health)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "48000ms") || strings.Contains(string(body), `"message"`) {
		t.Errorf("raison brute dans la reponse du portail : %s", body)
	}
	if cert := health.Sites[0].Certificate; cert == nil || cert.State != "expiring" || cert.DaysLeft == nil || *cert.DaysLeft != 9 {
		t.Errorf("certificat a renouveler : %+v", cert)
	}

	// La page suivante est vide, le total reste celui du mois.
	if next, err := svc.PortalSiteHealth(ctx, client.userID, client.projectID, 2); err != nil ||
		len(next.Incidents.Items) != 0 || next.Incidents.Total != 2 || next.Incidents.Page != 2 {
		t.Errorf("page 2 : %+v, %v", next.Incidents, err)
	}

	// Le bandeau porte la meme pastille, et la fiche projet ouvre la page.
	band, err := svc.PortalUptime(ctx, client.userID)
	if err != nil || len(band) != 1 || band[0].Health != "incidents" || band[0].MonthIncidents != 2 {
		t.Errorf("bandeau : %+v, %v", band, err)
	}
	portal, _, _ := newPortal(t, pool)
	if detail, err := portal.Project(ctx, client.userID, client.projectID); err != nil || !detail.SiteHealth {
		t.Errorf("drapeau de la fiche projet : %v, %v", detail.SiteHealth, err)
	}

	// Un projet interne n'existe pas pour le portail, meme rattache au client.
	if _, err := pool.Exec(ctx, `UPDATE projects SET is_internal = true WHERE id = $1`, client.projectID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PortalSiteHealth(ctx, client.userID, client.projectID, 1); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("projet interne : %v", err)
	}
	if band, err := svc.PortalUptime(ctx, client.userID); err != nil || len(band) != 0 {
		t.Errorf("projet interne dans le bandeau : %+v, %v", band, err)
	}
	// Redevenir client en production passe le controle des etapes, comme une
	// entree en production.
	gated(t, pool, client.projectID, `UPDATE projects SET is_internal = false WHERE id = $1`, client.projectID)

	// Un autre client ne voit rien ; un projet sans site, rien non plus ; ni
	// personne quand le module est coupe.
	other := newPortalClient(t, pool)
	if _, err := svc.PortalSiteHealth(ctx, other.userID, client.projectID, 1); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("projet d'un autre client : %v", err)
	}
	if _, err := svc.PortalSiteHealth(ctx, other.userID, other.projectID, 1); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("projet sans site : %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE uptime_settings SET enabled = false`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PortalSiteHealth(ctx, client.userID, client.projectID, 1); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("module coupe : %v", err)
	}
}
