package claude

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/plugiit/piilot-app/api/internal/middleware"
	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// Aucun secret ne sort vers Claude : ni en lecture, ni dans la reponse d'une
// ecriture. Les drapeaux qui disent seulement qu'un secret est renseigne
// restent lisibles.
func TestAucunSecretNeSortVersClaude(t *testing.T) {
	const secret = "s3cr3t-du-webhook"
	_, session := stack(t, caller(usecase.ScopeRead, usecase.ScopeSettings), func(app *fiber.App, guard *middleware.Guard) {
		app.Get("/api/v1/admin/integrations/git", guard.Authenticated, func(c fiber.Ctx) error {
			return c.JSON(fiber.Map{"webhook_url": "https://piilot.example.test/api/v1/hooks/git", "secret": secret, "from_env": false})
		})
		app.Get("/api/v1/admin/modules/uptime", guard.Authenticated, func(c fiber.Ctx) error {
			return c.JSON(fiber.Map{
				"enabled": true, "api_key_set": true, "webhook_url": "https://piilot.example.test/hooks/uptime/kuma?token=" + secret,
				"status": fiber.Map{"nested": []any{fiber.Map{"token": secret}}},
			})
		})
		app.Post("/api/v1/admin/integrations/git/rotate", guard.Authenticated, func(c fiber.Ctx) error {
			return c.JSON(fiber.Map{"secret": secret, "from_env": false})
		})
		app.Post("/api/v1/admin/accounts/invitations", guard.Authenticated, func(c fiber.Ctx) error {
			return c.Status(http.StatusCreated).JSON(fiber.Map{"id": uuid.NewString(), "link": "https://piilot.example.test/invitation/" + secret, "emailed": false})
		})
	})

	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"get_git_settings", nil},
		{"get_uptime_settings", nil},
		{"rotate_git_webhook_secret", map[string]any{"confirm": true}},
		{"invite_account", map[string]any{"email": "nouvelle@agence.example.test", "role": "team", "confirm": true}},
	} {
		res := callTool(t, session, c.tool, c.args)
		if res.IsError {
			t.Fatalf("%s : %s", c.tool, errorText(res))
		}
		raw, _ := json.Marshal(res.StructuredContent)
		if strings.Contains(string(raw), secret) || strings.Contains(errorText(res), secret) {
			t.Fatalf("%s laisse passer un secret : %s", c.tool, raw)
		}
		if c.tool == "get_uptime_settings" && !strings.Contains(string(raw), `"api_key_set":true`) {
			t.Fatalf("le drapeau api_key_set doit rester lisible : %s", raw)
		}
	}
}

// Le connecteur ne touche ni au compte qui l'a connecte, ni a son role, ni ne
// l'efface : refus avant la route, quel que soit ce que l'API ferait.
func TestClaudeNeTouchePasAuCompteQuiLAConnecte(t *testing.T) {
	who := caller(usecase.ScopeRead, usecase.ScopeSettings)
	var got seen
	_, session := stack(t, who, func(app *fiber.App, guard *middleware.Guard) {
		record := func(c fiber.Ctx) error {
			got.record(c)
			return c.JSON(fiber.Map{"ok": true, "id": c.Params("id")})
		}
		app.Patch("/api/v1/admin/accounts/:id", guard.Authenticated, record)
		app.Post("/api/v1/admin/accounts/:id/disable", guard.Authenticated, record)
		app.Post("/api/v1/admin/accounts/:id/password-reset", guard.Authenticated, record)
		app.Put("/api/v1/admin/roles/:id/permissions", guard.Authenticated, record)
		app.Post("/api/v1/admin/rgpd/erasures", guard.Authenticated, record)
	})
	self := who.UserID.String()

	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"set_account_role", map[string]any{"account_id": self, "role": "admin", "confirm": true}},
		{"disable_account", map[string]any{"account_id": self, "confirm": true}},
		{"send_password_reset", map[string]any{"account_id": self, "confirm": true}},
		{"set_role_permissions", map[string]any{"role_code": who.Role, "permissions": []any{"users.write"}, "confirm": true}},
		{"request_rgpd_erasure", map[string]any{"subject_type": "user", "subject_id": self, "confirm": true}},
		// Le meme compte sous d'autres ecritures, que la route accepterait.
		{"request_rgpd_erasure", map[string]any{"subject_type": "user", "subject_id": strings.ToUpper(self), "confirm": true}},
		{"request_rgpd_erasure", map[string]any{"subject_type": "user", "subject_id": "{" + self + "}", "confirm": true}},
		{"request_rgpd_erasure", map[string]any{"subject_type": "user", "subject_id": " urn:uuid:" + self + " ", "confirm": true}},
		{"disable_account", map[string]any{"account_id": strings.ToUpper(self), "confirm": true}},
		{"set_role_permissions", map[string]any{"role_code": "../admin", "permissions": []any{}, "confirm": true}},
		{"set_role_permissions", map[string]any{"role_code": strings.ToUpper(who.Role), "permissions": []any{}, "confirm": true}},
	} {
		if res := callTool(t, session, c.tool, c.args); !res.IsError {
			t.Fatalf("%s accepte sur le compte connecte : %v", c.tool, c.args)
		}
	}
	if got.calls != 0 {
		t.Fatalf("%d appel(s) atteignent la route", got.calls)
	}

	other := uuid.NewString()
	if res := callTool(t, session, "disable_account", map[string]any{"account_id": other, "confirm": true}); res.IsError || got.param != other {
		t.Fatalf("un autre compte doit passer : %s", errorText(res))
	}
	if res := callTool(t, session, "set_role_permissions", map[string]any{"role_code": "client", "permissions": []any{"projects.read"}, "confirm": true}); res.IsError || got.param != "client" {
		t.Fatalf("un autre role doit passer : %s", errorText(res))
	}
}

// Un essai d'import passe sans confirm ; un import reel l'exige.
func TestUnImportReelEstConfirme(t *testing.T) {
	var got seen
	_, session := stack(t, caller(usecase.ScopeRead, usecase.ScopeSettings), func(app *fiber.App, guard *middleware.Guard) {
		app.Post("/api/v1/admin/imports/:id/run", guard.Authenticated, func(c fiber.Ctx) error {
			got.record(c)
			return c.JSON(fiber.Map{"id": c.Params("id")})
		})
	})
	id := uuid.NewString()
	mapping := map[string]any{"name": "Nom"}
	if res := callTool(t, session, "run_import", map[string]any{"import_id": id, "mapping": mapping, "dry_run": true}); res.IsError {
		t.Fatalf("essai refuse : %s", errorText(res))
	}
	if res := callTool(t, session, "run_import", map[string]any{"import_id": id, "mapping": mapping}); !res.IsError || got.calls != 1 {
		t.Fatalf("import reel sans confirm accepte : %s", errorText(res))
	}
	if res := callTool(t, session, "run_import", map[string]any{"import_id": id, "mapping": mapping, "confirm": true}); res.IsError || got.calls != 2 {
		t.Fatalf("import reel confirme refuse : %s", errorText(res))
	}
}

// Deux identifiants dans le chemin, dans l'ordre du motif.
func TestUnCheminADeuxIdentifiants(t *testing.T) {
	var path string
	_, session := stack(t, caller(usecase.ScopeRead, usecase.ScopeSettings), func(app *fiber.App, guard *middleware.Guard) {
		app.Delete("/api/v1/admin/projects/:id/site-sources/domains/:domainId", guard.Authenticated, func(c fiber.Ctx) error {
			path = strings.Clone(c.Path())
			return c.SendStatus(http.StatusNoContent)
		})
	})
	project, domain := uuid.NewString(), uuid.NewString()
	if res := callTool(t, session, "delete_site_domain", map[string]any{"project_id": project, "domain_id": domain}); res.IsError {
		t.Fatalf("suppression refusee : %s", errorText(res))
	}
	if path != "/api/v1/admin/projects/"+project+"/site-sources/domains/"+domain {
		t.Fatalf("chemin : %q", path)
	}
}

// L'administration ne se lit pas avec la seule case « Lire » : l'annuaire
// des comptes, le RGPD, les modules demandent les reglages ; les e-mails a
// trier, l'ecriture.
func TestLesLecturesDAdministrationDemandentLeurPortee(t *testing.T) {
	s, _ := newTestServer(stubAuth{caller: caller(usecase.ScopeRead)})
	app := gateApp(s)
	headers := map[string]string{"Authorization": "Bearer " + goodToken}
	for tool, need := range map[string]string{
		"list_accounts": usecase.ScopeSettings, "list_invitations": usecase.ScopeSettings, "list_rgpd_erasures": usecase.ScopeSettings,
		"get_uptime_settings": usecase.ScopeSettings, "list_imports": usecase.ScopeSettings,
		"list_inbound_emails": usecase.ScopeWrite, "get_inbound_email": usecase.ScopeWrite,
	} {
		if s.scopes[tool] != need {
			t.Fatalf("%s : portee %q, attendu %q", tool, s.scopes[tool], need)
		}
		res := post(t, app, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`"}}`, headers)
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("%s lu en lecture seule : %d", tool, res.StatusCode)
		}
	}
}
