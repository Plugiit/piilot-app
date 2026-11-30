package usecase

import (
	"strings"
	"testing"
	"time"
)

// Les raisons viennent telles qu'Uptime Kuma les ecrit : erreurs d'axios, de
// Node (getaddrinfo, connect) et de TLS.
func TestIncidentReasonTraduitLaRaisonDeKuma(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"timeout of 48000ms exceeded", reasonNoResponse},
		{"connect ECONNREFUSED 203.0.113.10:443", reasonNoResponse},
		{"connect ETIMEDOUT 203.0.113.10:443", reasonNoResponse},
		{"read ECONNRESET", reasonNoResponse},
		{"socket hang up", reasonNoResponse},
		{"Client network socket disconnected before secure TLS connection was established", reasonNoResponse},
		{"No heartbeat in the time window", reasonNoResponse},
		{"Request failed with status code 502", reasonServerError},
		{"Request failed with status code 503", reasonServerError},
		{"500 - Internal Server Error", reasonServerError},
		{"Request failed with status code 404", reasonNotFound},
		{"Request failed with status code 403", reasonOther},
		{"200 - OK, but keyword is not in [Bienvenue]", reasonOther},
		{"certificate has expired", reasonCertificate},
		{"unable to verify the first certificate", reasonCertificate},
		{"self-signed certificate in certificate chain", reasonCertificate},
		{"Hostname/IP does not match certificate's altnames: Host: www.exemple.test. is not in the cert's altnames: DNS:exemple.test", reasonCertificate},
		{"write EPROTO SSL routines:ssl3_get_record:wrong version number", reasonCertificate},
		{"getaddrinfo ENOTFOUND www.exemple.test", reasonDNS},
		{"getaddrinfo EAI_AGAIN www.exemple.test", reasonDNS},
		{"queryA ENODATA www.exemple.test", reasonDNS},
		{"Something unexpected happened", reasonOther},
		// Une panne deduite de la releve : Kuma n'a rien dit.
		{"", reasonOther},
		{"   ", reasonOther},
	}
	for _, c := range cases {
		if got := incidentReason(c.raw); got != c.want {
			t.Errorf("%q : %q, attendu %q", c.raw, got, c.want)
		}
	}
}

func TestLeRapportGardeLaRaisonBrutePourLEquipeSeulement(t *testing.T) {
	raw := "getaddrinfo ENOTFOUND www.exemple.test"
	data := func() ReportData {
		return ReportData{Availability: &ReportAvailability{Incidents: []ReportIncident{{Site: "Vitrine", Message: raw}}}}
	}

	team := data()
	team.labelIncidents(true)
	if i := team.Availability.Incidents[0]; i.Reason != reasonDNS || i.Message != raw {
		t.Errorf("equipe : %+v", i)
	}

	client := data()
	client.labelIncidents(false)
	if i := client.Availability.Incidents[0]; i.Reason != reasonDNS || i.Message != "" {
		t.Errorf("client : %+v", i)
	}

	// Sans section de disponibilite, rien a faire.
	(&ReportData{}).labelIncidents(false)
}

func TestLeMailDuRapportDitLeLibelleClair(t *testing.T) {
	d := ReportData{Month: "2026-09"}
	d.Availability = &ReportAvailability{
		Sites: []ReportSite{{Name: "Vitrine"}},
		Incidents: []ReportIncident{
			{Site: "Vitrine", StartedAt: time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC), DurationSeconds: ptr[int32](2400), Message: "timeout of 48000ms exceeded"},
			{Site: "Vitrine", StartedAt: time.Date(2026, 9, 20, 8, 0, 0, 0, time.UTC), Message: "Request failed with status code 502"},
		},
	}
	m := reportMailOf(d, "")
	if len(m.Incidents) != 2 {
		t.Fatalf("incidents : %+v", m.Incidents)
	}
	if got := m.Incidents[0].Detail; got != "40 min · Le site ne répondait pas" {
		t.Errorf("incident clos : %q", got)
	}
	if got := m.Incidents[1].Detail; got != "Erreur du serveur" {
		t.Errorf("incident en cours : %q", got)
	}
	for _, i := range m.Incidents {
		if strings.Contains(i.Detail, "48000ms") || strings.Contains(i.Detail, "status code") {
			t.Errorf("raison brute dans l'e-mail : %q", i.Detail)
		}
	}
}
