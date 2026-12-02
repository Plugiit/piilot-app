package claude

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/plugiit/piilot-app/api/internal/middleware"
	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// Ce qui atteint le client par un detour (un statut visible qui change, un
// projet qui change de client, une saisie rendue visible) passe par un outil
// confirme, jamais par l'outil banal de la meme route.
func TestLesDetoursVersLeClientSontConfirmes(t *testing.T) {
	s, _ := newTestServer(stubAuth{})
	byName := map[string]*mcp.Tool{}
	for _, tool := range listTools(t, s) {
		byName[tool.Name] = tool
	}
	props := func(name string) map[string]any {
		return schemaOf(t, byName[name])["properties"].(map[string]any)
	}
	required := func(name string) []any {
		req, _ := schemaOf(t, byName[name])["required"].([]any)
		return req
	}

	if _, ok := props("add_ticket_note")["status"]; ok {
		t.Fatal("add_ticket_note ne doit pas changer le statut : il peut ecrire au client")
	}
	status := props("set_ticket_status")
	if len(status) != 4 || status["body"] == nil || status["status"] == nil || !slices.Contains(required("set_ticket_status"), any(argConfirm)) {
		t.Fatalf("set_ticket_status : %v", status)
	}

	for _, f := range projectClientFields {
		if _, ok := props("update_project")[f]; ok {
			t.Fatalf("update_project ne doit pas proposer %s", f)
		}
		if _, ok := props("set_project_client")[f]; !ok {
			t.Fatalf("set_project_client doit proposer %s", f)
		}
	}
	if len(props("set_project_client")) != 4 || !slices.Contains(required("set_project_client"), any(argConfirm)) {
		t.Fatalf("set_project_client : %v", props("set_project_client"))
	}

	for _, name := range []string{"update_time_entry", "update_contact", "set_project_team", "set_task_assignees", "upload_project_logo", "create_time_entry"} {
		if a := byName[name].Annotations; a.DestructiveHint == nil || !*a.DestructiveHint {
			t.Fatalf("%s remplace ou publie : il se dit destructif", name)
		}
	}
}

// Une saisie de temps rendue visible du client exige confirm ; une saisie
// interne non, et confirm ne part jamais vers la route.
func TestUneSaisieVisibleDuClientEstConfirmee(t *testing.T) {
	var got seen
	_, session := stack(t, caller(usecase.ScopeRead, usecase.ScopeWrite), func(app *fiber.App, guard *middleware.Guard) {
		app.Post("/api/v1/admin/time-entries", guard.Authenticated, func(c fiber.Ctx) error {
			got.record(c)
			return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": uuid.NewString()})
		})
	})
	entry := map[string]any{"project_id": uuid.NewString(), "spent_on": "2026-12-01", "minutes": 30}
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range entry {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}

	if res := callTool(t, session, "create_time_entry", entry); res.IsError {
		t.Fatalf("saisie interne refusee : %s", errorText(res))
	}
	visible := with(map[string]any{"client_visible": true, "client_note": "Mise à jour des extensions"})
	if res := callTool(t, session, "create_time_entry", visible); !res.IsError || got.calls != 1 {
		t.Fatalf("saisie visible acceptee sans confirm : %s", errorText(res))
	}
	visible[argConfirm] = true
	if res := callTool(t, session, "create_time_entry", visible); res.IsError {
		t.Fatalf("saisie visible confirmee refusee : %s", errorText(res))
	}
	var body map[string]any
	_ = json.Unmarshal(got.body, &body)
	if _, leaked := body[argConfirm]; leaked || body["client_visible"] != true || got.calls != 2 {
		t.Fatalf("corps : %s", got.body)
	}
}
