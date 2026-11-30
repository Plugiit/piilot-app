package mail

import (
	"fmt"
	"time"
)

// DocumentPublished previent un compte du portail qu'un document de projet a
// ete publie. accept : l'agence attend une acceptation, et non une simple
// lecture.
func DocumentPublished(to, firstname, projectName, title string, version int, accept bool, url string) (Message, error) {
	first := version <= 1
	gesture := ifElse(accept, "à accepter", "à consulter")
	v := view{
		Subject:     ifElse(first, "Nouveau document ", "Nouvelle version ") + gesture + " : " + title,
		Title:       ifElse(first, "Un document vous attend", "Une nouvelle version vous attend"),
		Action:      "Voir le document",
		URL:         url,
		Firstname:   firstname,
		ProjectName: projectName,
		Document:    title,
		Version:     version,
		IsFirst:     first,
		Accept:      accept,
	}

	text := fmt.Sprintf("Bonjour%s,\n\n%s pour le projet %s : « %s »%s.\n\n%s :\n\n%s\n",
		prefixed(firstname),
		ifElse(first, "Un nouveau document vous attend", "Une nouvelle version vous attend"),
		projectName, title,
		ifElse(first, "", fmt.Sprintf(", version %d", version)),
		ifElse(accept, "Lisez-le dans votre espace client, puis acceptez-le", "Consultez-le dans votre espace client"),
		url)

	return compose("document_published", to, v, "document_published.html", text)
}

// DocumentReceipt est le recu d'une acceptation, envoye a la personne qui
// vient d'accepter. Il porte l'empreinte complete du fichier : le client en
// garde une copie dans sa propre messagerie, hors de Piilot, et c'est elle que
// la convention de preuve de l'agence peut citer.
func DocumentReceipt(to, firstname, projectName, title string, version int, fingerprint string, at time.Time, url string) (Message, error) {
	v := view{
		Subject:     "Votre acceptation : " + title,
		Title:       "Votre acceptation est enregistrée",
		Action:      "Voir le document",
		URL:         url,
		Expires:     dateTime(at),
		Firstname:   firstname,
		ProjectName: projectName,
		Document:    title,
		Version:     version,
		Fingerprint: fingerprint,
	}

	text := fmt.Sprintf("Bonjour%s,\n\nVous avez accepté le %s le document « %s », version %d, du projet %s.\n\nEmpreinte SHA-256 du fichier accepté :\n%s\n\nCette empreinte identifie le fichier de manière unique : tout fichier qui la reproduit est celui que vous avez accepté. Conservez cet e-mail.\n\n%s\n",
		prefixed(firstname), v.Expires, title, version, projectName, fingerprint, url)

	return compose("document_receipt", to, v, "document_receipt.html", text)
}
