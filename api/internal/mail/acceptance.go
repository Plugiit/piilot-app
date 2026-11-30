package mail

import (
	"fmt"
	"time"
)

// AcceptanceMail decrit un PV de recette dans un e-mail au client.
type AcceptanceMail struct {
	To          string
	Firstname   string
	ProjectName string
	Title       string
	Numero      int
	URL         string
}

func (m AcceptanceMail) label() string {
	return fmt.Sprintf("le procès-verbal de recette n° %d « %s » du projet %s", m.Numero, m.Title, m.ProjectName)
}

// AcceptanceIssued previent un compte du portail qu'un PV attend sa reponse.
// tacitAt : la date a laquelle, sans reponse, la recette sera reputee
// acceptee.
func AcceptanceIssued(m AcceptanceMail, tacitAt time.Time) (Message, error) {
	lead := fmt.Sprintf("L'agence vous soumet %s. Indiquez si vous acceptez la livraison, sans ou avec réserves, ou si vous la refusez.", m.label())
	footer := fmt.Sprintf("Sans réponse de votre part le %s, après relance, la recette sera réputée acceptée.", dateTime(tacitAt))
	v := view{
		Subject: "Procès-verbal de recette à valider : " + m.Title,
		Title:   "Un procès-verbal de recette vous attend",
		Action:  "Répondre au procès-verbal",
		URL:     m.URL, Firstname: m.Firstname, Lead: lead, Footer: footer,
	}
	text := fmt.Sprintf("Bonjour%s,\n\n%s\n\nRépondez depuis votre espace client :\n\n%s\n\n%s\n", prefixed(m.Firstname), lead, m.URL, footer)

	return compose("acceptance_issued", m.To, v, "acceptance.html", text)
}

// AcceptanceReminder relance un compte du portail sur un PV sans reponse.
func AcceptanceReminder(m AcceptanceMail, rank int, tacitAt time.Time) (Message, error) {
	lead := fmt.Sprintf("Nous attendons toujours votre réponse sur %s.", m.label())
	footer := fmt.Sprintf("Relance n° %d. Sans réponse de votre part le %s, la recette sera réputée acceptée.", rank, dateTime(tacitAt))
	v := view{
		Subject: "Relance : procès-verbal de recette à valider : " + m.Title,
		Title:   "Votre réponse est attendue",
		Action:  "Répondre au procès-verbal",
		URL:     m.URL, Firstname: m.Firstname, Lead: lead, Footer: footer,
	}
	text := fmt.Sprintf("Bonjour%s,\n\n%s\n\nRépondez depuis votre espace client :\n\n%s\n\n%s\n", prefixed(m.Firstname), lead, m.URL, footer)

	return compose("acceptance_reminder", m.To, v, "acceptance.html", text)
}

// AcceptanceTacit informe le client que la recette est reputee acceptee.
// warrantyEnds : fin de la garantie, nulle quand il n'y en a pas.
func AcceptanceTacit(m AcceptanceMail, decidedAt time.Time, warrantyEnds *time.Time) (Message, error) {
	lead := fmt.Sprintf("Faute de réponse après relance, %s est réputé accepté sans réserves à la date du %s.", m.label(), dateTime(decidedAt))
	footer := "La garantie court à partir de cette date."
	if warrantyEnds != nil {
		footer = fmt.Sprintf("La garantie court jusqu'au %s inclus.", day(*warrantyEnds))
	}
	v := view{
		Subject: "Recette réputée acceptée : " + m.Title,
		Title:   "La recette est réputée acceptée",
		Action:  "Voir le procès-verbal",
		URL:     m.URL, Firstname: m.Firstname, Lead: lead, Footer: footer,
	}
	text := fmt.Sprintf("Bonjour%s,\n\n%s\n\n%s\n\n%s\n", prefixed(m.Firstname), lead, footer, m.URL)

	return compose("acceptance_tacit", m.To, v, "acceptance.html", text)
}

// AcceptanceClosed annonce au client que toutes ses reserves sont levees.
func AcceptanceClosed(m AcceptanceMail) (Message, error) {
	lead := fmt.Sprintf("Toutes les réserves de %s sont levées : le procès-verbal est clos.", m.label())
	v := view{
		Subject: "Réserves levées : " + m.Title,
		Title:   "Le procès-verbal est clos",
		Action:  "Voir le procès-verbal",
		URL:     m.URL, Firstname: m.Firstname, Lead: lead,
		Footer: "Chaque réserve a été traitée par une demande, que vous retrouvez dans votre espace client.",
	}
	text := fmt.Sprintf("Bonjour%s,\n\n%s\n\n%s\n", prefixed(m.Firstname), lead, m.URL)

	return compose("acceptance_closed", m.To, v, "acceptance.html", text)
}

// AcceptanceReceipt est le recu de la reponse du client, envoye a la
// personne qui vient de repondre. Comme le recu d'un document, il porte
// l'empreinte complete : le client en garde une copie hors de Piilot.
// decision : sans_reserves, avec_reserves ou refus.
func AcceptanceReceipt(m AcceptanceMail, decision, fingerprint string, at time.Time) (Message, error) {
	gesture := "refusé"
	switch decision {
	case "sans_reserves":
		gesture = "accepté sans réserves"
	case "avec_reserves":
		gesture = "accepté avec réserves"
	}
	lead := fmt.Sprintf("Vous avez %s, le %s, %s.", gesture, dateTime(at), m.label())
	footer := "Cette empreinte identifie le contenu exact du procès-verbal auquel vous avez répondu. Conservez cet e-mail."
	v := view{
		Subject: "Votre réponse : " + m.Title,
		Title:   "Votre réponse est enregistrée",
		Action:  "Voir le procès-verbal",
		URL:     m.URL, Firstname: m.Firstname, Lead: lead, Fingerprint: fingerprint, Footer: footer,
	}
	text := fmt.Sprintf("Bonjour%s,\n\n%s\n\nEmpreinte SHA-256 du procès-verbal :\n%s\n\n%s\n\n%s\n",
		prefixed(m.Firstname), lead, fingerprint, footer, m.URL)

	return compose("acceptance_receipt", m.To, v, "acceptance.html", text)
}

// day ecrit « 9 octobre 2026 ».
func day(t time.Time) string {
	months := []string{"janvier", "février", "mars", "avril", "mai", "juin",
		"juillet", "août", "septembre", "octobre", "novembre", "décembre"}

	return fmt.Sprintf("%d %s %d", t.Day(), months[t.Month()-1], t.Year())
}

// AmendmentIssued previent un compte du portail qu'un avenant chiffre attend
// sa reponse. amount : le montant deja ecrit, « 1 250,00 € HT ».
func AmendmentIssued(m AcceptanceMail, amount string) (Message, error) {
	lead := fmt.Sprintf("L'agence vous soumet l'avenant n° %d « %s » au projet %s, d'un montant de %s.", m.Numero, m.Title, m.ProjectName, amount)
	v := view{
		Subject: "Avenant à valider : " + m.Title,
		Title:   "Un avenant vous attend",
		Action:  "Répondre à l'avenant",
		URL:     m.URL, Firstname: m.Firstname, Lead: lead,
		Footer: "Acceptez-le ou refusez-le depuis votre espace client.",
	}
	text := fmt.Sprintf("Bonjour%s,\n\n%s\n\nRépondez depuis votre espace client :\n\n%s\n", prefixed(m.Firstname), lead, m.URL)

	return compose("amendment_issued", m.To, v, "acceptance.html", text)
}

// AmendmentReceipt est le recu de la reponse du client a un avenant, avec
// l'empreinte de son contenu. decision : accepte ou refuse.
func AmendmentReceipt(m AcceptanceMail, decision, fingerprint string, at time.Time) (Message, error) {
	gesture := ifElse(decision == "accepte", "accepté", "refusé")
	lead := fmt.Sprintf("Vous avez %s, le %s, l'avenant n° %d « %s » au projet %s.", gesture, dateTime(at), m.Numero, m.Title, m.ProjectName)
	footer := "Cette empreinte identifie le contenu exact de l'avenant auquel vous avez répondu. Conservez cet e-mail."
	v := view{
		Subject: "Votre réponse : " + m.Title,
		Title:   "Votre réponse est enregistrée",
		Action:  "Voir l'avenant",
		URL:     m.URL, Firstname: m.Firstname, Lead: lead, Fingerprint: fingerprint, Footer: footer,
	}
	text := fmt.Sprintf("Bonjour%s,\n\n%s\n\nEmpreinte SHA-256 de l'avenant :\n%s\n\n%s\n\n%s\n",
		prefixed(m.Firstname), lead, fingerprint, footer, m.URL)

	return compose("amendment_receipt", m.To, v, "acceptance.html", text)
}
