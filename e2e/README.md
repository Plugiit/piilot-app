# Parcours de bout en bout

Les parcours clés de Piilot, joués dans un vrai navigateur (Playwright,
Chromium) contre l'**image de production** : API et front servis par le même
binaire, sur une base vide. La CI les lance sur chaque pull request et chaque
poussée sur `master` (job `e2e` de `.github/workflows/ci.yml`) ; un parcours
cassé la fait échouer.

| Parcours | Fichier |
|---|---|
| Connexion admin et client, mot de passe faux, déconnexion | `tests/connexion.spec.ts` |
| Création d'un projet et de son client ; passage en livré bloqué sans PV, puis dérogation motivée | `tests/projet.spec.ts` |
| Demande du client sur le portail, réponse de l'équipe | `tests/ticket.spec.ts` |
| Livrable validé, livrable renvoyé avec des retours | `tests/livrable.spec.ts` |
| E-mail entrant d'un contact connu, expéditeur inconnu à trier | `tests/email-entrant.spec.ts` |
| Import CSV de clients, de la simulation au rapport | `tests/import-csv.spec.ts` |
| RGPD : export téléchargé, effacement planifié puis annulé | `tests/rgpd.spec.ts` |
| Devis déposé et publié par l'agence, accepté par le client sur le portail | `tests/document.spec.ts` |
| PV de recette émis, accepté avec une réserve, clos quand le ticket de la réserve est terminé, livrable validé par le PV | `tests/recette.spec.ts` |
| Avenant rédigé depuis un ticket d'évolution, chiffré, accepté par le client, reporté sur le projet | `tests/avenant.spec.ts` |
| Devis déjà signé déposé avec son exemplaire, vu par le client à côté de l'original ; PV émis avec son exemplaire signé, clos, livrable validé | `tests/exemplaire-signe.spec.ts` |

## Lancer

Prérequis : Docker, Node 24.

```bash
cd e2e && npm ci && npx playwright install chromium   # une fois
make e2e                                              # depuis la racine
```

`make e2e` construit l'image depuis les sources, monte une pile neuve
(`docker-compose.e2e.yml` : application sur `127.0.0.1:8090`, Postgres et
Redis sans port publié), amorce le compte admin, joue les parcours puis
démonte la pile. Un échec, au démarrage comme pendant un parcours, affiche
les logs du serveur.

Pour itérer sur un parcours, garder la pile debout :

```bash
make e2e-up                                   # pile neuve, une fois
cd e2e && npm test -- tests/ticket.spec.ts
cd e2e && npm test -- --ui                    # mode pas à pas
make e2e-down
```

Un parcours qui échoue laisse sa trace dans `test-results/` :
`npx playwright show-trace <trace.zip>` rejoue chaque étape, avec le DOM, le
réseau et la console. En CI, le rapport et les traces sont dans l'artefact
`parcours-e2e` du job.

Le port se change avec `E2E_PORT` (pile) et `E2E_BASE_URL` (parcours).

## Conventions

- **Un fichier par parcours**, nommé d'après lui. Un parcours suit un usage de
  bout en bout, souvent des deux côtés : l'agence (la page par défaut, en
  admin) et son client (`pageAs(compte.state)`).
- **Les données se préparent par l'API**, avec les fabriques de
  `support/factories.ts`, jamais en SQL : une donnée n'existe que si
  l'application l'a acceptée. Le client HTTP est typé par le contrat OpenAPI
  (`web/src/types/api-generated.ts`) : un changement de contrat qui casse une
  fabrique se voit à `npm run check`.
- **Seul ce que le parcours teste passe par l'écran.** Le reste (le client,
  son projet, son compte) vient des fabriques.
- **Données fictives uniquement** : adresses en `example.test`, noms suffixés
  par `uid()`. Les parcours tournent en parallèle et une pile laissée debout
  garde les données des exécutions précédentes : rien ne doit dépendre d'un
  nom fixe ni d'un compte global.
- **Sélecteurs par rôle, libellé ou texte**, comme un utilisateur lit l'écran
  (`getByRole`, `getByLabel`). Un sélecteur CSS est l'exception, commentée.
- **Aucune nouvelle tentative** (`retries: 0`). Un traitement en tâche de fond
  (e-mail entrant, import, export RGPD) s'attend avec `expect(...).toPass()`
  ou un délai explicite, jamais un `waitForTimeout`.
- Le navigateur n'atteint que l'application : tout appel vers une autre
  origine est coupé (`support/fixtures.ts`).

## Ajouter un parcours

Les parcours documentaires de la 1.7 (acceptation d'un document, PV de
recette, passage d'étape bloqué) s'ajoutent ainsi :

1. Une fabrique par donnée de départ dans `support/factories.ts` (déposer un
   document, ouvrir une recette), sur les routes déclarées dans le contrat
   OpenAPI. Régénérer d'abord les types du front (`cd web && npm run
   api:types`) si la route est neuve.
2. Un fichier `tests/<parcours>.spec.ts` :

   ```ts
   import { createPortalClient } from '../support/factories'
   import { expect, test } from '../support/fixtures'

   test.describe('Documents', () => {
     test('le client accepte le devis depuis le portail', async ({ page, pageAs, api }) => {
       const { project, account } = await createPortalClient(api)
       // … l'agence dépose le devis (page), le client l'accepte (pageAs)…
     })
   })
   ```

3. Rien à toucher en CI : le job joue tout `tests/`.
