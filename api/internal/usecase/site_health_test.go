package usecase

import (
	"strings"
	"testing"
	"time"
)

func TestCertificateOfDitLEtatEtLEcheance(t *testing.T) {
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	yesterday := now.AddDate(0, 0, -1)

	cases := []struct {
		name    string
		days    *int32
		valid   *bool
		seenAt  time.Time
		state   string
		left    *int
		expires *string
	}{
		{"valide", ptr[int32](77), ptr(true), now, "valid", ptr(77), ptr("2027-02-12")},
		{"quinze jours : encore valide", ptr[int32](15), ptr(true), now, "valid", ptr(15), ptr("2026-12-12")},
		{"quatorze jours : a renouveler", ptr[int32](14), ptr(true), now, "expiring", ptr(14), ptr("2026-12-11")},
		{"releve d'hier : un jour de moins", ptr[int32](15), ptr(true), yesterday, "expiring", ptr(14), ptr("2026-12-11")},
		{"echeance du jour : expire", ptr[int32](0), ptr(true), now, "invalid", ptr(0), ptr("2026-11-27")},
		{"refuse par Kuma malgre l'echeance", ptr[int32](50), ptr(false), now, "invalid", ptr(50), ptr("2027-01-16")},
		{"validite sans echeance", nil, ptr(true), now, "valid", nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := certificateOf(c.days, c.valid, c.seenAt, now)
			if got == nil {
				t.Fatal("certificat nul")
			}
			if got.State != c.state {
				t.Errorf("etat = %s, attendu %s", got.State, c.state)
			}
			if (got.DaysLeft == nil) != (c.left == nil) || (got.DaysLeft != nil && *got.DaysLeft != *c.left) {
				t.Errorf("jours restants = %v, attendu %v", deref(got.DaysLeft), deref(c.left))
			}
			if (got.ExpiresOn == nil) != (c.expires == nil) || (got.ExpiresOn != nil && *got.ExpiresOn != *c.expires) {
				t.Errorf("echeance = %v, attendu %v", deref(got.ExpiresOn), deref(c.expires))
			}
		})
	}

	if got := certificateOf(nil, nil, now, now); got != nil {
		t.Errorf("site sans TLS : %+v, attendu nul", got)
	}
}

func deref[T any](v *T) any {
	if v == nil {
		return nil
	}
	return *v
}

func TestSiteHealthLePlusGraveLEmporte(t *testing.T) {
	valid := &SiteCertificate{State: "valid"}
	expiring := &SiteCertificate{State: "expiring"}

	cases := []struct {
		name      string
		status    int16
		incidents int
		cert      *SiteCertificate
		want      string
	}{
		{"tout va bien", 1, 0, valid, healthOK},
		{"sans TLS", 1, 0, nil, healthOK},
		{"en maintenance, sans incident", 3, 0, valid, healthOK},
		{"certificat a renouveler", 1, 0, expiring, healthCertificate},
		{"un incident ce mois-ci", 1, 1, expiring, healthIncidents},
		{"hors ligne", 0, 1, expiring, healthDown},
	}
	for _, c := range cases {
		if got := siteHealth(c.status, c.incidents, c.cert); got != c.want {
			t.Errorf("%s : %s, attendu %s", c.name, got, c.want)
		}
	}

	if got := worstHealth(worstHealth(healthOK, healthDown), healthCertificate); got != healthDown {
		t.Errorf("pastille de la page : %s, attendu %s", got, healthDown)
	}
}

func TestAgencyMonthSuitLeFuseauDeLAgence(t *testing.T) {
	// 23 h 30 UTC le 30 novembre : deja decembre a Paris.
	start, end := agencyMonth(time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC))
	if got := start.Format("2006-01-02 15:04 MST"); got != "2026-12-01 00:00 CET" {
		t.Errorf("debut du mois = %s", got)
	}
	if !end.Equal(start.AddDate(0, 1, 0)) {
		t.Errorf("fin du mois = %s", end)
	}
}

func TestIncidentAlertDue(t *testing.T) {
	now := time.Date(2026, 11, 27, 15, 0, 0, 0, time.UTC)
	fresh := now.Add(-20 * time.Second)

	cases := []struct {
		name       string
		enabled    bool
		hasProject bool
		createdAt  time.Time
		lastAlert  *time.Time
		want       bool
	}{
		{"premier incident du site", true, true, fresh, nil, true},
		{"derniere alerte il y a deux heures", true, true, fresh, ptr(now.Add(-2 * time.Hour)), true},
		{"derniere alerte il y a dix minutes", true, true, fresh, ptr(now.Add(-10 * time.Minute)), false},
		{"site lie a aucun projet en production", true, false, fresh, nil, false},
		{"module coupe", false, true, fresh, nil, false},
		{"incident trop ancien", true, true, now.Add(-2 * time.Hour), nil, false},
	}
	for _, c := range cases {
		if got := incidentAlertDue(c.enabled, c.hasProject, c.createdAt, c.lastAlert, now); got != c.want {
			t.Errorf("%s : %v, attendu %v", c.name, got, c.want)
		}
	}
}

func TestIncidentAlertTextDitLaPanneEtSaRaison(t *testing.T) {
	started := time.Date(2026, 11, 27, 14, 42, 0, 0, time.UTC) // 15 h 42 a Paris

	subject, open := incidentAlertText("Vitrine", "Refonte", started, nil, "timeout of 48000ms exceeded")
	if subject != "Site hors ligne · Vitrine" {
		t.Errorf("objet = %q", subject)
	}
	if want := "Le site Vitrine du projet Refonte ne répond plus depuis le 27 novembre à 15 h 42. Uptime Kuma indique : timeout of 48000ms exceeded."; open != want {
		t.Errorf("incident ouvert :\n%q\nattendu\n%q", open, want)
	}

	ended := started.Add(5 * time.Minute)
	_, closed := incidentAlertText("Vitrine", "Refonte", started, &ended, "")
	if !strings.Contains(closed, "a été hors ligne le 27 novembre à 15 h 42 ; il répond de nouveau depuis 15 h 47.") || strings.Contains(closed, "Kuma") {
		t.Errorf("incident clos : %q", closed)
	}
}
