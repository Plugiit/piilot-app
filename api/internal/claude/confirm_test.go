package claude

import (
	"slices"
	"testing"
)

// mustConfirm : les outils dont un appel atteint le client, ou change ce
// qu'il voit, par un detour qu'on oublierait (un envoi automatique, une page
// du portail qui apparait). Chacun exige confirm.
var mustConfirm = []string{
	"update_report_settings", "set_report_recipients", "set_project_maintenance", "update_maintenance_plan",
	"validate_report", "update_report_editorial", "delete_project", "delete_file",
}

func TestLesDetoursVersLeClientExigentConfirm(t *testing.T) {
	s, _ := newTestServer(stubAuth{})
	byName := map[string]bool{}
	for _, tool := range listTools(t, s) {
		req, _ := schemaOf(t, tool)["required"].([]any)
		byName[tool.Name] = slices.Contains(req, any(argConfirm))
	}
	for _, name := range mustConfirm {
		confirmed, exists := byName[name]
		if !exists || !confirmed {
			t.Fatalf("%s doit exister et exiger confirm", name)
		}
	}
}
