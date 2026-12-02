//go:build integration

// Parcours complet du connecteur contre une vraie base : consentement OAuth,
// jeton, barriere de /mcp, outil, rappel de la vraie route REST derriere la
// vraie garde (permissions relues en base) et le vrai journal d'audit.
package claude_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/plugiit/piilot-app/api/internal/claude"
	"github.com/plugiit/piilot-app/api/internal/config"
	"github.com/plugiit/piilot-app/api/internal/handler"
	"github.com/plugiit/piilot-app/api/internal/middleware"
	"github.com/plugiit/piilot-app/api/internal/repository"
	"github.com/plugiit/piilot-app/api/internal/security"
	"github.com/plugiit/piilot-app/api/internal/storage"
	"github.com/plugiit/piilot-app/api/internal/usecase"
)

const (
	issuer     = "https://auth.example.test"
	claudeAI   = "https://claude.ai/oauth/mcp-oauth-client-metadata"
	claudeBack = "https://claude.ai/api/mcp/auth_callback"
	maxFile    = 25 << 20
)

type openLimiter struct{}

func (openLimiter) Allow(context.Context, string, int, time.Duration) (bool, time.Duration, error) {
	return true, 0, nil
}

// env : l'application montee comme en production, pour les routes que ces
// tests touchent.
type env struct {
	pool  *pgxpool.Pool
	oauth *usecase.OAuthService
	addr  string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("TEST_DATABASE_URL est obligatoire : ces tests exigent une vraie base")
	}
	ctx := context.Background()
	pool, err := repository.NewPool(ctx, dsn, repository.DefaultPoolConfig())
	if err != nil {
		t.Fatalf("ouverture du pool : %v", err)
	}
	t.Cleanup(pool.Close)
	files, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	signer := security.NewTokenSigner([]byte("secret-de-test-suffisamment-long-32"), "piilot-api")
	auth := usecase.NewAuthService(pool, signer, 15*time.Minute, time.Hour, files, 2<<20)
	oauth := usecase.NewOAuthService(pool, usecase.NewOAuthConfig(issuer))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := claude.New(claude.Config{
		Resource: oauth.Config().Resource, ResourceMetadata: issuer + "/.well-known/oauth-protected-resource/mcp",
		Origins: []string{issuer}, Version: "test", Auth: oauth, Signer: signer, Limiter: openLimiter{}, Log: log,
	})

	// Le meme traducteur d'erreurs qu'en production : un refus de la garde
	// rend son 403, pas un 500.
	app := fiber.New(fiber.Config{ErrorHandler: middleware.ErrorHandler(log)})
	handler.Register(app, handler.Deps{
		Guard:       middleware.NewGuard(signer, auth),
		Audit:       handler.NewAudit(usecase.NewAuditService(pool, time.Hour), log),
		Projects:    handler.NewProjects(usecase.NewProjectService(pool, files, maxFile)),
		Tasks:       handler.NewTasks(usecase.NewTaskService(pool, files, maxFile, nil)),
		Clients:     handler.NewClients(usecase.NewClientService(pool)),
		Documents:   handler.NewDocuments(usecase.NewDocumentService(pool, files, maxFile, nil, time.Hour)),
		Services:    handler.NewServices(usecase.NewServiceService(pool)),
		SidebarApps: handler.NewSidebarApps(usecase.NewSidebarAppService(pool, files)),
		Tickets:     handler.NewTickets(usecase.NewTicketService(pool, nil)),
		Amendments:  handler.NewAmendments(usecase.NewAmendmentService(pool, nil)),
		GitSync:     handler.NewGitSync(usecase.NewGitSyncService(pool, []byte("secret-de-test-suffisamment-long-32"), log)),
		Coolify:     handler.NewCoolify(usecase.NewCoolifyService(pool, config.CoolifyEnv{}, []byte("secret-de-test-suffisamment-long-32"), log)),
		Claude:      server,
	})
	server.SetRouter(app.Handler())

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	t.Cleanup(func() { _ = app.Shutdown() })
	return &env{pool: pool, oauth: oauth, addr: ln.Addr().String()}
}

// user insere un compte jetable, de l'equipe : make test-integration lance
// les paquets en parallele sur la meme base, et ceux de usecase notifient et
// comptent les admins actifs. Un admin jetable ici les ferait echouer au
// hasard.
func (e *env) user(t *testing.T, role string) uuid.UUID {
	t.Helper()
	if role == "admin" {
		t.Fatal("pas de compte admin dans ces tests : ils tournent en parallele de ceux de usecase")
	}
	var id uuid.UUID
	err := e.pool.QueryRow(context.Background(),
		`INSERT INTO users (email, password_hash, firstname, lastname, role)
		 VALUES ($1, 'x', 'Test', 'Claude', $2) RETURNING id`,
		"claude-"+uuid.NewString()+"@piilot.test", role,
	).Scan(&id)
	if err != nil {
		t.Fatalf("compte de test : %v", err)
	}
	t.Cleanup(func() { _, _ = e.pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, id) })
	return id
}

// connect fait tout le parcours OAuth et ouvre une session MCP avec les
// portees accordees.
func (e *env) connect(t *testing.T, userID uuid.UUID, scopes ...string) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	buf := make([]byte, 48)
	_, _ = rand.Read(buf)
	verifier := base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))

	next, browser, err := e.oauth.Authorize(ctx, usecase.AuthorizeParams{
		ResponseType: "code", ClientID: claudeAI, RedirectURI: claudeBack, State: "s",
		CodeChallenge: base64.RawURLEncoding.EncodeToString(sum[:]), CodeChallengeMethod: "S256",
		Scope: strings.Join(usecase.OfferedScopes, " "), Resource: issuer + "/mcp",
	})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(next)
	requestID, _ := uuid.Parse(u.Query().Get("demande"))
	back, err := e.oauth.Decide(ctx, requestID, userID, browser, usecase.OAuthDecision{Approve: true, Scopes: scopes}, "203.0.113.7", "test")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := url.Parse(back)
	tokens, err := e.oauth.Token(ctx, usecase.TokenParams{
		GrantType: "authorization_code", ClientID: claudeAI, Code: b.Query().Get("code"), RedirectURI: claudeBack,
		CodeVerifier: verifier, Resource: issuer + "/mcp",
	})
	if err != nil {
		t.Fatal(err)
	}

	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	t.Cleanup(cancel)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(cctx, &mcp.StreamableClientTransport{
		Endpoint:   "http://" + e.addr + "/mcp",
		HTTPClient: &http.Client{Transport: bearer(tokens.AccessToken), Timeout: 5 * time.Second},
	}, nil)
	if err != nil {
		t.Fatalf("connexion MCP : %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func call(t *testing.T, s *mcp.ClientSession, name string, args map[string]any) (map[string]any, string) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return nil, err.Error()
	}
	if res.IsError {
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return nil, b.String()
	}
	out, _ := res.StructuredContent.(map[string]any)
	if data, ok := out["donnees"].(map[string]any); ok {
		return data, ""
	}
	return out, ""
}

func TestClaudeEcritAuNomDuCompteEtLeJournalLeDit(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	memberID := e.user(t, "team")

	// Lecture seule : l'ecriture est refusee par la barriere, rien n'est cree.
	readOnly := e.connect(t, memberID, usecase.ScopeRead)
	if _, failure := call(t, readOnly, "create_project", map[string]any{"name": "Refuse", "client_name": "Personne"}); failure == "" {
		t.Fatal("une connexion en lecture seule ne doit pas creer de projet")
	}
	var refused int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM projects WHERE name = 'Refuse' AND created_at > now() - interval '1 minute'`).Scan(&refused)
	if refused != 0 {
		t.Fatal("projet cree malgre la portee")
	}

	// Ecriture : projet, tache, document, au nom du compte.
	writer := e.connect(t, memberID, usecase.ScopeRead, usecase.ScopeWrite)
	clientName := "Client Claude " + uuid.NewString()[:8]
	project, failure := call(t, writer, "create_project", map[string]any{"name": "Refonte via Claude", "client_name": clientName})
	if failure != "" {
		t.Fatalf("creation du projet : %s", failure)
	}
	projectID, err := uuid.Parse(project["id"].(string))
	if err != nil {
		t.Fatalf("projet : %#v", project)
	}
	var clientID uuid.UUID
	if err := e.pool.QueryRow(ctx, `SELECT client_id FROM projects WHERE id = $1`, projectID).Scan(&clientID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM clients WHERE id = $1`, clientID)
	})

	task, failure := call(t, writer, "create_task", map[string]any{"project_id": projectID.String(), "title": "Maquette", "due_on": "2026-12-24"})
	if failure != "" {
		t.Fatalf("creation de la tache : %s", failure)
	}
	if _, failure := call(t, writer, "update_task", map[string]any{"task_id": task["id"], "due_on": nil}); failure != "" {
		t.Fatalf("modification de la tache : %s", failure)
	}
	var due *time.Time
	var creator uuid.UUID
	if err := e.pool.QueryRow(ctx, `SELECT due_on, created_by FROM tasks WHERE id = $1`, task["id"]).Scan(&due, &creator); err != nil {
		t.Fatal(err)
	}
	if due != nil || creator != memberID {
		t.Fatalf("tache : echeance %v, auteur %v", due, creator)
	}

	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n"))
	if _, failure := call(t, writer, "create_project_document", map[string]any{
		"project_id": projectID.String(), "kind": "cahier_des_charges", "title": "Cahier des charges",
		"file_name": "cdc.pdf", "file_base64": pdf,
	}); failure != "" {
		t.Fatalf("depot du document : %s", failure)
	}

	// Le journal : chaque ecriture de Claude, avec l'agent du connecteur ; une
	// route deja journalisee garde son action et nomme l'outil.
	rows, err := e.pool.Query(ctx, `
		SELECT action, target_id, user_agent, coalesce(details->>'claude_tool', '')
		FROM audit_log WHERE actor_id = $1 ORDER BY at`, memberID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var action, target, agent, tool string
		if err := rows.Scan(&action, &target, &agent, &tool); err != nil {
			t.Fatal(err)
		}
		if action == "claude.connected" {
			continue
		}
		if agent != "Piilot MCP (Claude)" {
			t.Fatalf("%s : agent %q", action, agent)
		}
		key := target
		if action != "claude.tool_write" {
			key = tool
		}
		got[key] = action
	}
	for tool, action := range map[string]string{
		"create_project": "claude.tool_write", "create_task": "claude.tool_write", "update_task": "claude.tool_write",
		"create_project_document": "document.created",
	} {
		if got[tool] != action {
			t.Fatalf("journal : %s attendu pour %s, lu %v", action, tool, got)
		}
	}

	// Le compte de l'equipe a l'ecriture, mais pas pipeline.read : la route
	// refuse, comme elle le refuserait a l'interface, et rien ne change.
	teamID := e.user(t, "team")
	team := e.connect(t, teamID, usecase.ScopeRead, usecase.ScopeWrite)
	_, failure = call(t, team, "set_client_status", map[string]any{"client_id": clientID.String(), "status": "perdu"})
	if !strings.Contains(failure, "FORBIDDEN") {
		t.Fatalf("refus de permission attendu, lu %q", failure)
	}
	var status string
	if err := e.pool.QueryRow(ctx, `SELECT status FROM clients WHERE id = $1`, clientID).Scan(&status); err != nil || status == "perdu" {
		t.Fatalf("statut change malgre le refus : %q %v", status, err)
	}
	var teamWrites int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE actor_id = $1 AND action <> 'claude.connected'`, teamID).Scan(&teamWrites)
	if teamWrites != 0 {
		t.Fatalf("un refus ne s'ecrit pas comme une modification : %d lignes", teamWrites)
	}
}

// Les reglages demandent leur propre portee, que l'ecriture ne donne pas ; et
// la portee ne donne rien que le role refuse.
func TestLesReglagesExigentLeurPorteeEtLeRole(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	memberID := e.user(t, "team")
	name := "Service Claude " + uuid.NewString()[:8]
	t.Cleanup(func() { _, _ = e.pool.Exec(context.Background(), `DELETE FROM services WHERE name = $1`, name) })

	writer := e.connect(t, memberID, usecase.ScopeRead, usecase.ScopeWrite)
	if _, failure := call(t, writer, "create_service", map[string]any{"name": name}); failure == "" {
		t.Fatal("l'ecriture ne doit pas ouvrir les reglages")
	}

	settings := e.connect(t, memberID, usecase.ScopeRead, usecase.ScopeSettings)
	service, failure := call(t, settings, "create_service", map[string]any{"name": name, "color": "#3366ff"})
	if failure != "" {
		t.Fatalf("creation du service : %s", failure)
	}
	if _, failure := call(t, settings, "delete_service", map[string]any{"service_id": service["id"]}); failure != "" {
		t.Fatalf("suppression du service : %s", failure)
	}
	var created, deleted int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE actor_id = $1 AND action = 'claude.tool_write' AND target_id = 'create_service'`, memberID).Scan(&created)
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE actor_id = $1 AND action = 'service.deleted' AND details->>'claude_tool' = 'delete_service' AND target_id = $2`, memberID, service["id"]).Scan(&deleted)
	if created != 1 || deleted != 1 {
		t.Fatalf("journal : creation %d, suppression %d", created, deleted)
	}

	// L'equipe n'a pas users.write : la barre laterale lui reste fermee,
	// portee des reglages ou non.
	teamID := e.user(t, "team")
	team := e.connect(t, teamID, usecase.ScopeRead, usecase.ScopeSettings)
	if _, failure := call(t, team, "create_sidebar_app", map[string]any{"name": "Outil", "url": "https://outil.example.test"}); !strings.Contains(failure, "FORBIDDEN") {
		t.Fatalf("refus de permission attendu, lu %q", failure)
	}
}

// Un envoi au client ne part qu'avec confirm ; une suppression s'inscrit au
// journal sous son action, avec l'outil ; un envoi que le role ne permet pas
// est refuse par la route.
func TestLesEnvoisEtSuppressionsSontConfirmesEtJournalises(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	memberID := e.user(t, "team")
	writer := e.connect(t, memberID, usecase.ScopeRead, usecase.ScopeWrite)

	project, failure := call(t, writer, "create_project", map[string]any{"name": "Envois via Claude", "client_name": "Client Claude " + uuid.NewString()[:8]})
	if failure != "" {
		t.Fatalf("projet : %s", failure)
	}
	projectID := project["id"].(string)
	t.Cleanup(func() {
		var clientID uuid.UUID
		_ = e.pool.QueryRow(context.Background(), `SELECT client_id FROM projects WHERE id = $1`, projectID).Scan(&clientID)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM clients WHERE id = $1`, clientID)
	})

	ticket, failure := call(t, writer, "create_ticket", map[string]any{
		"project_id": projectID, "subject": "Ajouter une page", "tracker": "evolution", "priority": "normal",
	})
	if failure != "" {
		t.Fatalf("ticket : %s", failure)
	}
	if _, failure := call(t, writer, "reply_to_ticket", map[string]any{"ticket_id": ticket["id"], "body": "Bien reçu."}); failure == "" {
		t.Fatal("une reponse au client sans confirm ne doit pas partir")
	}
	if _, failure := call(t, writer, "reply_to_ticket", map[string]any{"ticket_id": ticket["id"], "body": "Bien reçu.", "confirm": true}); failure != "" {
		t.Fatalf("reponse : %s", failure)
	}
	var public, total int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE NOT is_internal), count(*) FROM ticket_messages WHERE ticket_id = $1`, ticket["id"]).Scan(&public, &total)
	if public != 1 || total != 1 {
		t.Fatalf("messages : %d publics sur %d", public, total)
	}

	task, failure := call(t, writer, "create_task", map[string]any{"project_id": projectID, "title": "A supprimer"})
	if failure != "" {
		t.Fatalf("tache : %s", failure)
	}
	if _, failure := call(t, writer, "delete_task", map[string]any{"task_id": task["id"]}); failure != "" {
		t.Fatalf("suppression : %s", failure)
	}
	var deleted, replied int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE actor_id = $1 AND action = 'task.deleted' AND target_id = $2 AND details->>'claude_tool' = 'delete_task'`, memberID, task["id"]).Scan(&deleted)
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE actor_id = $1 AND action = 'claude.tool_write' AND target_id = 'reply_to_ticket'`, memberID).Scan(&replied)
	if deleted != 1 || replied != 1 {
		t.Fatalf("journal : suppression %d, reponse %d", deleted, replied)
	}

	// L'equipe prepare l'avenant, mais l'emettre demande budgets.read, que
	// son role n'a pas : la route refuse, l'avenant reste un brouillon.
	teamID := e.user(t, "team")
	team := e.connect(t, teamID, usecase.ScopeRead, usecase.ScopeWrite)
	amendment, failure := call(t, team, "create_amendment", map[string]any{"ticket_id": ticket["id"]})
	if failure != "" {
		t.Fatalf("avenant : %s", failure)
	}
	if _, failure := call(t, team, "issue_amendment", map[string]any{"amendment_id": amendment["id"], "confirm": true}); !strings.Contains(failure, "FORBIDDEN") {
		t.Fatalf("refus de permission attendu, lu %q", failure)
	}
	var issued *time.Time
	if err := e.pool.QueryRow(ctx, `SELECT issued_at FROM project_amendments WHERE id = $1`, amendment["id"]).Scan(&issued); err != nil || issued != nil {
		t.Fatalf("avenant emis malgre le refus : %v %v", issued, err)
	}
}

// Modules et RGPD : la portee des reglages est exigee, le role decide, et un
// geste permis s'inscrit au journal sous l'action de sa route, avec l'outil.
func TestLesModulesEtLeRGPDSuiventPorteeEtRole(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	memberID := e.user(t, "team")

	writer := e.connect(t, memberID, usecase.ScopeRead, usecase.ScopeWrite)
	project, failure := call(t, writer, "create_project", map[string]any{"name": "Modules via Claude", "client_name": "Client Claude " + uuid.NewString()[:8]})
	if failure != "" {
		t.Fatalf("projet : %s", failure)
	}
	projectID := project["id"].(string)
	t.Cleanup(func() {
		var clientID uuid.UUID
		_ = e.pool.QueryRow(context.Background(), `SELECT client_id FROM projects WHERE id = $1`, projectID).Scan(&clientID)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM clients WHERE id = $1`, clientID)
	})
	link := map[string]any{"project_id": projectID, "applications": []any{}, "confirm": true}
	if _, failure := call(t, writer, "set_project_coolify", link); failure == "" {
		t.Fatal("l'ecriture ne doit pas ouvrir les modules")
	}

	settings := e.connect(t, memberID, usecase.ScopeRead, usecase.ScopeSettings)
	if _, failure := call(t, settings, "set_project_coolify", link); failure != "" {
		t.Fatalf("rattachement Coolify : %s", failure)
	}
	var linked int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE actor_id = $1 AND action = 'project.coolify_applications_updated' AND target_id = $2 AND details->>'claude_tool' = 'set_project_coolify'`, memberID, projectID).Scan(&linked)
	if linked != 1 {
		t.Fatalf("journal : %d rattachement", linked)
	}

	// reports.write et rgpd.manage ne sont qu'aux admins : la route refuse,
	// la portee n'y change rien.
	if _, failure := call(t, settings, "sync_project_git", map[string]any{"project_id": projectID}); !strings.Contains(failure, "FORBIDDEN") {
		t.Fatalf("refus de permission attendu, lu %q", failure)
	}
	if _, failure := call(t, settings, "request_rgpd_export", map[string]any{"subject_type": "user", "subject_id": memberID.String()}); !strings.Contains(failure, "FORBIDDEN") {
		t.Fatalf("refus de permission attendu, lu %q", failure)
	}
	// Le compte connecte ne se touche pas, meme a son propre effacement.
	if _, failure := call(t, settings, "request_rgpd_erasure", map[string]any{"subject_type": "user", "subject_id": memberID.String(), "confirm": true}); !strings.Contains(failure, "connecté") {
		t.Fatalf("refus du connecteur attendu, lu %q", failure)
	}
}
