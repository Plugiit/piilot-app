package claude

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/plugiit/piilot-app/api/internal/usecase"
)

// listOver liste les outils comme Claude, a travers la barriere et le SDK,
// avec la connexion que l'authentification du serveur reconnait.
func listOver(t *testing.T, s *Server) *mcp.ListToolsResult {
	t.Helper()
	app := fiber.New()
	app.Post("/mcp", s.Gate, s.Handle())
	s.SetRouter(app.Handler())

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	t.Cleanup(func() { _ = app.Shutdown() })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   "http://" + ln.Addr().String() + "/mcp",
		HTTPClient: &http.Client{Transport: bearerTransport{goodToken}, Timeout: 5 * time.Second},
	}, nil)
	if err != nil {
		t.Fatalf("connexion : %v", err)
	}
	defer session.Close()

	res, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("tools/list : %v", err)
	}
	if res.NextCursor != "" {
		t.Fatalf("la liste doit tenir en une page")
	}
	return res
}

// La liste ne montre que ce que la connexion peut appeler : une connexion en
// lecture ne recoit pas la description des outils d'ecriture.
func TestLaListeSuitLesPortees(t *testing.T) {
	cases := []struct {
		name    string
		scopes  []string
		present []string
		absent  []string
	}{
		{
			"lecture", []string{usecase.ScopeRead},
			[]string{"get_task", "search", "list_projects"},
			[]string{"create_task", "delete_task", "reply_to_ticket", "list_inbound_emails", "create_service", "list_accounts"},
		},
		{
			"lecture et ecriture", []string{usecase.ScopeRead, usecase.ScopeWrite},
			[]string{"get_task", "create_task", "delete_task", "reply_to_ticket", "list_inbound_emails"},
			[]string{"create_service", "list_accounts", "invite_account", "set_github_actions_token"},
		},
		{
			"lecture et reglages", []string{usecase.ScopeRead, usecase.ScopeSettings},
			[]string{"get_task", "create_service", "list_accounts", "invite_account"},
			[]string{"create_task", "reply_to_ticket", "list_inbound_emails"},
		},
		{
			"tout", []string{usecase.ScopeRead, usecase.ScopeWrite, usecase.ScopeSettings},
			[]string{"get_task", "create_task", "reply_to_ticket", "create_service", "list_accounts"},
			nil,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			who := caller(c.scopes...)
			s, _ := newTestServer(stubAuth{caller: who})
			res := listOver(t, s)

			var got, want []string
			for _, tool := range res.Tools {
				got = append(got, tool.Name)
			}
			for name, need := range s.scopes {
				if who.Has(need) {
					want = append(want, name)
				}
			}
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("%d outils listes, %d attendus :\n%v\n%v", len(got), len(want), got, want)
			}
			for _, name := range c.present {
				if !slices.Contains(got, name) {
					t.Errorf("%s absent de la liste", name)
				}
			}
			for _, name := range c.absent {
				if slices.Contains(got, name) {
					t.Errorf("%s ne doit pas etre liste", name)
				}
			}
			if res.CacheScope != "private" {
				t.Errorf("cacheScope %q : la liste depend du compte", res.CacheScope)
			}

			raw, err := json.Marshal(res.Tools)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s : %d outils, %d octets", c.name, len(got), len(raw))
		})
	}
}

// Tout outil declare une portee proposee, et chaque portee proposee ouvre au
// moins un outil : sinon un outil disparaitrait de toutes les listes, ou une
// case de l'ecran de consentement n'ouvrirait rien.
func TestChaqueOutilAUnePorteeProposee(t *testing.T) {
	s, _ := newTestServer(stubAuth{})
	used := map[string]int{}
	for name, need := range s.scopes {
		if !slices.Contains(usecase.OfferedScopes, need) {
			t.Errorf("%s : portee %q non proposee", name, need)
		}
		used[need]++
	}
	for _, scope := range usecase.OfferedScopes {
		if used[scope] == 0 {
			t.Errorf("la portee %s n'ouvre aucun outil", scope)
		}
	}
}
