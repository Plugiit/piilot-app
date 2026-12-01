package claude

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/plugiit/piilot-app/api/internal/middleware"
	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// listTools rend les outils tels que Claude les voit.
func listTools(t *testing.T, s *Server) []*mcp.Tool {
	t.Helper()
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := s.mcp.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	c, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	res, err := c.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res.Tools
}

// schemaOf lit le schema d'entree d'un outil en JSON generique.
func schemaOf(t *testing.T, tool *mcp.Tool) map[string]any {
	t.Helper()
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// hasKey dit si un mot apparait a une profondeur quelconque du schema.
func hasKey(node any, key string) bool {
	switch v := node.(type) {
	case map[string]any:
		for k, child := range v {
			if k == key || hasKey(child, key) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, func(c any) bool { return hasKey(c, key) })
	}
	return false
}

// Les annotations sont ce par quoi Claude decide de demander l'accord : une
// suppression, un envoi au client, un reglage sensible ne passent jamais pour
// une lecture ni pour une modification banale.
func TestLesAnnotationsDisentCeQueFaitChaqueOutil(t *testing.T) {
	s, _ := newTestServer(stubAuth{})
	tools := listTools(t, s)
	writes := 0
	for _, tool := range tools {
		scope := s.scopes[tool.Name]
		a := tool.Annotations
		if a == nil || a.DestructiveHint == nil && !a.ReadOnlyHint {
			t.Fatalf("%s : annotations incompletes", tool.Name)
		}
		if scope == usecase.ScopeRead && !a.ReadOnlyHint {
			t.Fatalf("%s : une lecture doit se dire en lecture seule", tool.Name)
		}
		// Une lecture peut exiger plus que « Lire » (l'annuaire des comptes,
		// les e-mails a trier) ; elle reste une lecture.
		if a.ReadOnlyHint {
			if scope == "" {
				t.Fatalf("%s : portee manquante", tool.Name)
			}
			continue
		}
		writes++
		if scope != usecase.ScopeWrite && scope != usecase.ScopeSettings {
			t.Fatalf("%s : portee %q", tool.Name, scope)
		}
		if a.ReadOnlyHint || a.OpenWorldHint == nil {
			t.Fatalf("%s : annotations d'ecriture attendues : %+v", tool.Name, a)
		}
		schema := schemaOf(t, tool)
		if schema["additionalProperties"] != false {
			t.Fatalf("%s : une cle inconnue doit etre refusee", tool.Name)
		}
		if hasKey(schema, "default") {
			t.Fatalf("%s : un defaut changerait une cle absente en valeur", tool.Name)
		}
		if strings.HasPrefix(tool.Name, "delete_") && (!*a.DestructiveHint || !strings.Contains(tool.Description, "Irréversible")) {
			t.Fatalf("%s : une suppression se dit irreversible", tool.Name)
		}
		props, _ := schema["properties"].(map[string]any)
		_, confirm := props[argConfirm]
		if confirm && (!*a.DestructiveHint || !strings.Contains(tool.Description, "confirm à true")) {
			t.Fatalf("%s : un geste confirme se dit tel", tool.Name)
		}
		if strings.Contains(tool.Description, "Écrit au client") && (!confirm || !*a.OpenWorldHint) {
			t.Fatalf("%s : un envoi au client exige confirm et sort de l'agence", tool.Name)
		}
	}
	if writes == 0 {
		t.Fatal("aucun outil d'ecriture")
	}
}

// Un null du contrat (nullable) doit passer la validation du SDK : c'est ainsi
// qu'on efface une echeance ou remet un ticket a prendre.
func TestLesSchemasAdmettentNullCommeLeContrat(t *testing.T) {
	s, _ := newTestServer(stubAuth{})
	byName := map[string]*mcp.Tool{}
	for _, tool := range listTools(t, s) {
		byName[tool.Name] = tool
	}
	note := schemaOf(t, byName["add_ticket_note"])
	props := note["properties"].(map[string]any)
	if _, ok := props["is_internal"]; ok {
		t.Fatal("add_ticket_note ne doit pas proposer is_internal : la note est toujours interne")
	}
	priority := props["priority"].(map[string]any)
	if !slices.Contains(priority["type"].([]any), any("null")) || !slices.Contains(priority["enum"].([]any), nil) {
		t.Fatalf("priorite nullable mal traduite : %#v", priority)
	}
	task := schemaOf(t, byName["update_task"])
	due := task["properties"].(map[string]any)["due_on"].(map[string]any)
	if !slices.Contains(due["type"].([]any), any("null")) {
		t.Fatalf("due_on doit admettre null : %#v", due)
	}
	if req := task["required"].([]any); !slices.Equal(req, []any{"task_id"}) {
		t.Fatalf("une mise a jour partielle n'exige que l'identifiant : %v", req)
	}
}

// seen : ce qu'une route de test a recu.
type seen struct {
	mu          sync.Mutex
	method      string
	path        string
	param       string
	body        []byte
	contentType string
	tool        string
	viewer      string
	calls       int
}

func (r *seen) record(c fiber.Ctx) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	r.method, r.path, r.param = c.Method(), strings.Clone(c.Path()), strings.Clone(c.Params("id"))
	r.body = slices.Clone(c.Body())
	r.contentType = strings.Clone(c.Get(fiber.HeaderContentType))
	r.tool, _, _, _ = Origin(c)
	if id, ok := middleware.UserIDFrom(c); ok {
		r.viewer = id.String()
	}
}

// stack : un client MCP branche sur le serveur, la barriere et des routes
// de test montees derriere la vraie garde de session.
func stack(t *testing.T, who usecase.OAuthCaller, mount func(app *fiber.App, guard *middleware.Guard)) (*Server, *mcp.ClientSession) {
	t.Helper()
	s, signer := newTestServer(stubAuth{caller: who})
	app := fiber.New()
	guard := middleware.NewGuard(signer, stubPermissions{role: "team"})
	mount(app, guard)
	app.Post("/mcp", s.Gate, s.Handle())
	s.SetRouter(app.Handler())

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	t.Cleanup(func() { _ = app.Shutdown() })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   "http://" + ln.Addr().String() + "/mcp",
		HTTPClient: &http.Client{Transport: bearerTransport{goodToken}, Timeout: 5 * time.Second},
	}, nil)
	if err != nil {
		t.Fatalf("connexion : %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return s, session
}

func callTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s : %v", name, err)
	}
	return res
}

func errorText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// Le corps part tel que Claude l'a ecrit : une cle absente reste absente, une
// cle a null reste a null, l'identifiant va dans le chemin et pas dans le
// corps. La route voit le compte et l'outil.
func TestUnOutilDEcritureEnvoieLeCorpsTelQuel(t *testing.T) {
	who := caller(usecase.ScopeRead, usecase.ScopeWrite)
	var got seen
	_, session := stack(t, who, func(app *fiber.App, guard *middleware.Guard) {
		app.Patch("/api/v1/admin/tasks/:id", guard.Authenticated, guard.RequirePermission("tasks.write"), func(c fiber.Ctx) error {
			got.record(c)
			return c.JSON(fiber.Map{"id": c.Params("id")})
		})
	})

	task := uuid.New()
	res := callTool(t, session, "update_task", map[string]any{"task_id": task.String(), "title": "Relire la maquette", "due_on": nil})
	if res.IsError {
		t.Fatalf("appel refuse : %s", errorText(res))
	}
	var body map[string]any
	if err := json.Unmarshal(got.body, &body); err != nil {
		t.Fatal(err)
	}
	if len(body) != 2 || body["title"] != "Relire la maquette" {
		t.Fatalf("corps : %s", got.body)
	}
	if v, present := body["due_on"]; !present || v != nil {
		t.Fatalf("due_on a null doit arriver a null : %s", got.body)
	}
	if got.param != task.String() || got.viewer != who.UserID.String() || got.tool != "update_task" {
		t.Fatalf("route : %q %q %q", got.param, got.viewer, got.tool)
	}

	// Une cle que le contrat ne connait pas est refusee avant la route.
	before := got.calls
	res = callTool(t, session, "update_task", map[string]any{"task_id": task.String(), "statut": "done"})
	if !res.IsError || got.calls != before {
		t.Fatalf("cle inconnue acceptee : %s", errorText(res))
	}
}

// Une note interne l'est toujours : le champ n'est pas propose, et la valeur
// est posee par l'outil.
func TestUneNoteDeTicketResteInterne(t *testing.T) {
	var got seen
	_, session := stack(t, caller(usecase.ScopeRead, usecase.ScopeWrite), func(app *fiber.App, guard *middleware.Guard) {
		app.Post("/api/v1/admin/tickets/:id/messages", guard.Authenticated, func(c fiber.Ctx) error {
			got.record(c)
			return c.JSON(fiber.Map{"ok": true})
		})
	})
	ticket := uuid.NewString()
	if res := callTool(t, session, "add_ticket_note", map[string]any{"ticket_id": ticket, "body": "Vu avec le client", "is_internal": false}); !res.IsError {
		t.Fatal("is_internal ne doit pas etre accepte")
	}
	if res := callTool(t, session, "add_ticket_note", map[string]any{"ticket_id": ticket, "body": "Vu avec le client"}); res.IsError {
		t.Fatalf("note refusee : %s", errorText(res))
	}
	var body map[string]any
	_ = json.Unmarshal(got.body, &body)
	if body["is_internal"] != true || body["body"] != "Vu avec le client" {
		t.Fatalf("corps : %s", got.body)
	}
}

// Un fichier part en multipart, sous « file », avec son nom ; texte brut ou
// base64, jamais les deux.
func TestUnFichierPartEnMultipart(t *testing.T) {
	var got seen
	var fileName, fileContent string
	_, session := stack(t, caller(usecase.ScopeRead, usecase.ScopeWrite), func(app *fiber.App, guard *middleware.Guard) {
		app.Post("/api/v1/admin/tasks/:id/files", guard.Authenticated, func(c fiber.Ctx) error {
			got.record(c)
			header, err := c.FormFile("file")
			if err != nil {
				return err
			}
			f, err := header.Open()
			if err != nil {
				return err
			}
			defer func() { _ = f.Close() }()
			content, _ := io.ReadAll(f)
			fileName, fileContent = header.Filename, string(content)
			return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": uuid.NewString()})
		})
	})
	task := uuid.NewString()

	res := callTool(t, session, "upload_task_file", map[string]any{"task_id": task, "file_name": "notes.md", "file_text": "# Recette\n"})
	if res.IsError || fileName != "notes.md" || fileContent != "# Recette\n" || !strings.HasPrefix(got.contentType, "multipart/form-data") {
		t.Fatalf("texte : %s %q %q %q", errorText(res), fileName, fileContent, got.contentType)
	}
	res = callTool(t, session, "upload_task_file", map[string]any{
		"task_id": task, "file_name": "logo.png", "file_base64": base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G'}),
	})
	if res.IsError || fileName != "logo.png" || fileContent != "\x89PNG" {
		t.Fatalf("base64 : %s %q", errorText(res), fileContent)
	}

	before := got.calls
	for _, args := range []map[string]any{
		{"task_id": task, "file_name": "a.txt"},
		{"task_id": task, "file_name": "a.txt", "file_text": "x", "file_base64": "eA=="},
		{"task_id": task, "file_name": "a.txt", "file_base64": "pas du base64 !"},
	} {
		if res := callTool(t, session, "upload_task_file", args); !res.IsError {
			t.Fatalf("fichier mal forme accepte : %v", args)
		}
	}
	if got.calls != before {
		t.Fatal("un fichier mal forme ne doit pas atteindre la route")
	}
}

// La route de modification d'un client remplace toute la fiche : l'outil la
// relit et ne change que ce que Claude envoie.
func TestModifierUnClientGardeLeReste(t *testing.T) {
	manager := uuid.NewString()
	var got seen
	_, session := stack(t, caller(usecase.ScopeRead, usecase.ScopeWrite), func(app *fiber.App, guard *middleware.Guard) {
		app.Get("/api/v1/admin/crm/clients/:id", guard.Authenticated, func(c fiber.Ctx) error {
			return c.JSON(fiber.Map{
				"id": c.Params("id"), "name": "Atelier Martin", "status": "actif", "website": "https://atelier.example",
				"phone": "01 02 03 04 05", "address": "1 rue Exemple", "postal_code": "59000", "city": "Lille",
				"country": "FR", "siret": "", "vat_number": "", "kind": "professionnel", "legal_name": "Atelier Martin SARL",
				"legal_form": "SARL", "account_manager": fiber.Map{"id": manager}, "contacts": []any{},
			})
		})
		app.Patch("/api/v1/admin/crm/clients/:id", guard.Authenticated, func(c fiber.Ctx) error {
			got.record(c)
			return c.JSON(fiber.Map{"id": c.Params("id")})
		})
	})
	res := callTool(t, session, "update_client", map[string]any{"client_id": uuid.NewString(), "phone": "06 00 00 00 00"})
	if res.IsError {
		t.Fatalf("modification refusee : %s", errorText(res))
	}
	var body map[string]any
	_ = json.Unmarshal(got.body, &body)
	if body["phone"] != "06 00 00 00 00" || body["name"] != "Atelier Martin" || body["city"] != "Lille" ||
		body["account_manager_id"] != manager || body["legal_form"] != "SARL" {
		t.Fatalf("fiche incomplete : %s", got.body)
	}
	if _, leaked := body["contacts"]; leaked {
		t.Fatalf("seuls les champs de la fiche repartent : %s", got.body)
	}
}

// Un outil qui ecrit au client exige confirm a true : sans lui, la route
// n'est jamais appelee ; avec lui, confirm ne part pas dans le corps.
func TestUnEnvoiAuClientExigeUneConfirmation(t *testing.T) {
	var got seen
	s, session := stack(t, caller(usecase.ScopeRead, usecase.ScopeWrite), func(app *fiber.App, guard *middleware.Guard) {
		app.Post("/api/v1/admin/reports/:id/send", guard.Authenticated, func(c fiber.Ctx) error {
			got.record(c)
			return c.JSON(fiber.Map{"id": c.Params("id")})
		})
	})
	addWrite(s, writeTool{
		name: "test_send_report", title: "Envoyer", lead: "Envoie le rapport.", scope: usecase.ScopeWrite,
		route: admin(http.MethodPost, "/reports/{id}/send"), ids: []pathID{{name: "report_id", of: "du rapport"}}, effect: toClient,
	})
	report := uuid.NewString()

	for _, args := range []map[string]any{{"report_id": report}, {"report_id": report, "confirm": false}} {
		if res := callTool(t, session, "test_send_report", args); !res.IsError {
			t.Fatalf("envoi sans confirmation accepte : %v", args)
		}
	}
	if got.calls != 0 {
		t.Fatal("la route ne doit pas etre appelee sans confirmation")
	}
	if res := callTool(t, session, "test_send_report", map[string]any{"report_id": report, "confirm": true}); res.IsError {
		t.Fatalf("envoi confirme refuse : %s", errorText(res))
	}
	if got.calls != 1 || got.param != report || strings.Contains(string(got.body), "confirm") {
		t.Fatalf("route : %d appel(s), %q, %s", got.calls, got.param, got.body)
	}
}

// Une connexion qui a l'ecriture mais pas les reglages ne recoit, sur un
// outil de reglage, qu'un defi qui garde ce qu'elle a et ajoute le reste.
func TestUnePorteeManquanteGardeCeQueLaConnexionDetient(t *testing.T) {
	s, _ := newTestServer(stubAuth{caller: caller(usecase.ScopeRead, usecase.ScopeWrite)})
	s.scopes["test_settings"] = usecase.ScopeSettings
	res := post(t, gateApp(s), `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"test_settings"}}`,
		map[string]string{"Authorization": "Bearer " + goodToken})
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("statut %d, attendu 403", res.StatusCode)
	}
	if challenge := res.Header.Get("WWW-Authenticate"); !strings.Contains(challenge, `scope="piilot:read piilot:write piilot:settings"`) {
		t.Fatalf("defi : %q", challenge)
	}
	// Un outil d'ecriture passe avec la meme connexion.
	res = post(t, gateApp(s), `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_task"}}`,
		map[string]string{"Authorization": "Bearer " + goodToken})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("ecriture refusee : %d", res.StatusCode)
	}

	if got := stepUpScopes([]string{usecase.ScopeRead, usecase.ScopeSettings}, usecase.ScopeWrite); got != "piilot:read piilot:write piilot:settings" {
		t.Fatalf("stepUpScopes = %q", got)
	}
	if got := stepUpScopes([]string{usecase.ScopeRead}, usecase.ScopeWrite); got != "piilot:read piilot:write" {
		t.Fatalf("stepUpScopes = %q", got)
	}
}

// Le refus d'une route (permission, validation) remonte a Claude tel que
// l'interface l'aurait recu, en erreur d'outil.
func TestLeRefusDUneRouteRemonteEnErreurDOutil(t *testing.T) {
	_, session := stack(t, caller(usecase.ScopeRead, usecase.ScopeWrite), func(app *fiber.App, guard *middleware.Guard) {
		app.Post("/api/v1/admin/projects/:id/milestones", guard.Authenticated, func(c fiber.Ctx) error {
			return c.Status(http.StatusForbidden).JSON(fiber.Map{"code": "FORBIDDEN", "message": "Permission insuffisante"})
		})
	})
	res := callTool(t, session, "create_milestone", map[string]any{"project_id": uuid.NewString(), "title": "Recette"})
	if !res.IsError || !strings.Contains(errorText(res), "Permission insuffisante (FORBIDDEN)") {
		t.Fatalf("refus attendu : %s", errorText(res))
	}
}

// La reponse publique a un ticket est un envoi au client : confirm exige, et
// la valeur is_internal est posee par l'outil, jamais par Claude.
func TestUneReponseAuClientEstConfirmeeEtPublique(t *testing.T) {
	var got seen
	_, session := stack(t, caller(usecase.ScopeRead, usecase.ScopeWrite), func(app *fiber.App, guard *middleware.Guard) {
		app.Post("/api/v1/admin/tickets/:id/messages", guard.Authenticated, func(c fiber.Ctx) error {
			got.record(c)
			return c.JSON(fiber.Map{"ok": true})
		})
	})
	ticket := uuid.NewString()
	for _, args := range []map[string]any{
		{"ticket_id": ticket, "body": "Bonjour, c'est en ligne."},
		{"ticket_id": ticket, "body": "Bonjour, c'est en ligne.", "confirm": true, "is_internal": true},
	} {
		if res := callTool(t, session, "reply_to_ticket", args); !res.IsError {
			t.Fatalf("reponse acceptee : %v", args)
		}
	}
	if got.calls != 0 {
		t.Fatal("la route ne doit pas etre appelee")
	}
	if res := callTool(t, session, "reply_to_ticket", map[string]any{"ticket_id": ticket, "body": "Bonjour, c'est en ligne.", "confirm": true}); res.IsError {
		t.Fatalf("reponse refusee : %s", errorText(res))
	}
	var body map[string]any
	_ = json.Unmarshal(got.body, &body)
	if body["is_internal"] != false || len(body) != 2 {
		t.Fatalf("corps : %s", got.body)
	}
}

// closedRoutes : ce que l'arbitrage laisse hors du connecteur. Mettre a jour
// Piilot ou un site client touche la production : c'est un geste fait dans
// l'interface, pas confie a Claude. Le jeton de sauvegarde d'un site ne se
// montre qu'une fois : tire par Claude, il serait masque et donc perdu.
// Les fichiers (exports RGPD, CSV, pieces jointes) ne sont pas du JSON :
// aucun outil ne les telecharge.
var closedRoutes = []route{
	admin(http.MethodPost, "/system/update"),
	admin(http.MethodPost, "/system/update/check"),
	admin(http.MethodPost, "/projects/{id}/site-updates/runs"),
	admin(http.MethodPost, "/projects/{id}/site-sources/backup-token"),
	admin(http.MethodGet, "/rgpd/exports/{id}/download"),
	admin(http.MethodGet, "/exports/{entity}"),
	route{http.MethodPatch, "/api/v1/auth/me"},
	route{http.MethodPost, "/api/v1/auth/me/password"},
}

func TestCertainesRoutesRestentFermees(t *testing.T) {
	s, _ := newTestServer(stubAuth{})
	for _, r := range closedRoutes {
		if s.routes[r] {
			t.Fatalf("%s %s ne doit etre ouverte a aucun outil", r.method, r.pattern)
		}
	}
}
