package usecase

import (
	"regexp"
	"strings"
)

// Les libelles d'une panne, dits au client. La raison brute d'Uptime Kuma
// (« timeout of 48000ms exceeded », « getaddrinfo ENOTFOUND … ») parle aux
// developpeurs : elle reste a l'equipe, le portail et le rapport mensuel ne
// montrent que ces libelles.
const (
	reasonNoResponse  = "Le site ne répondait pas"
	reasonServerError = "Erreur du serveur"
	reasonNotFound    = "Page introuvable"
	reasonCertificate = "Certificat invalide"
	reasonDNS         = "Adresse introuvable"
	reasonOther       = "Site indisponible"
)

var (
	// « Request failed with status code 502 » (axios), « 502 - Bad Gateway ».
	reasonStatusCode = regexp.MustCompile(`(?i)status code (\d{3})|^(\d{3})\s*-`)
	// Avant le DNS : l'erreur de nom du certificat cite « DNS:exemple.fr ».
	reasonCertificatePattern = regexp.MustCompile(`(?i)certificat|cert_|cert's|self[- ]signed|altname|unable to verify|ssl`)
	reasonDNSPattern         = regexp.MustCompile(`(?i)ENOTFOUND|EAI_AGAIN|EAI_NONAME|ENODATA|getaddrinfo|NXDOMAIN|\bdns\b|queryA`)
	reasonNoResponsePattern  = regexp.MustCompile(`(?i)timeout|timed out|ETIMEDOUT|ECONNABORTED|ECONNREFUSED|ECONNRESET|EHOSTUNREACH|ENETUNREACH|EPIPE|socket hang up|socket disconnected|connection refused|connection reset|no heartbeat`)
)

// incidentReason traduit la raison brute d'une panne en un libelle clair,
// jamais vide. Une panne deduite de la releve n'a pas de raison : elle prend
// le libelle generique, comme une raison que rien ne reconnait.
func incidentReason(raw string) string {
	raw = strings.TrimSpace(raw)
	if m := reasonStatusCode.FindStringSubmatch(raw); m != nil {
		code := m[1] + m[2]
		switch {
		case code == "404":
			return reasonNotFound
		case code[0] == '5':
			return reasonServerError
		}
		return reasonOther
	}
	switch {
	case reasonCertificatePattern.MatchString(raw):
		return reasonCertificate
	case reasonDNSPattern.MatchString(raw):
		return reasonDNS
	case reasonNoResponsePattern.MatchString(raw):
		return reasonNoResponse
	}
	return reasonOther
}

// labelIncidents donne a chaque panne du rapport son libelle clair. Il se
// calcule a la lecture, pas a la generation : les rapports deja envoyes
// l'ont aussi. Hors de l'equipe, la raison brute disparait de la reponse.
func (d *ReportData) labelIncidents(team bool) {
	if d.Availability == nil {
		return
	}
	for i := range d.Availability.Incidents {
		inc := &d.Availability.Incidents[i]
		inc.Reason = incidentReason(inc.Message)
		if !team {
			inc.Message = ""
		}
	}
}
