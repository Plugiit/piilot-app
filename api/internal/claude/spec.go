package claude

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/plugiit/piilot-app/api/openapi"
)

// Les outils d'ecriture prennent leur schema d'entree dans le contrat OpenAPI
// embarque, celui que le front lit aussi : un champ ajoute a une route arrive
// chez Claude sans qu'on le recopie, et ne peut pas diverger de ce que la
// route valide.
//
// L'entree d'un outil est un objet : les identifiants du chemin (task_id…),
// puis les champs du corps, tels quels. Les arguments partent vers la route
// sans passer par une structure Go : une cle absente reste absente, une cle a
// null reste a null. C'est ce qui distingue « ne touche pas » de « efface »
// dans les mises a jour partielles.

// apiDoc : le contrat lu une fois.
type apiDoc struct {
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components struct {
		Schemas map[string]any `json:"schemas"`
	} `json:"components"`
}

type apiOperation struct {
	Summary     string `json:"summary"`
	Description string `json:"description"`
	RequestBody *struct {
		Content map[string]struct {
			Schema any `json:"schema"`
		} `json:"content"`
	} `json:"requestBody"`
}

var (
	docOnce sync.Once
	doc     *apiDoc
	errDoc  error
)

func contract() (*apiDoc, error) {
	docOnce.Do(func() {
		var d apiDoc
		if err := json.Unmarshal(openapi.Spec, &d); err != nil {
			errDoc = fmt.Errorf("lecture du contrat OpenAPI : %w", err)
			return
		}
		doc = &d
	})
	return doc, errDoc
}

// bodyKind : comment le corps d'une route voyage.
type bodyKind int

const (
	bodyNone bodyKind = iota
	bodyJSON
	bodyMultipart
)

// routeContract : ce que le contrat dit d'une route.
type routeContract struct {
	summary     string
	description string
	kind        bodyKind
	// schema : le corps, references resolues, en objet JSON Schema.
	schema map[string]any
}

// lookup lit une route dans le contrat.
func lookup(r route) (routeContract, error) {
	d, err := contract()
	if err != nil {
		return routeContract{}, err
	}
	raw, ok := d.Paths[r.pattern][strings.ToLower(r.method)]
	if !ok {
		return routeContract{}, fmt.Errorf("%s %s absente du contrat", r.method, r.pattern)
	}
	var op apiOperation
	if err := json.Unmarshal(raw, &op); err != nil {
		return routeContract{}, fmt.Errorf("%s %s : %w", r.method, r.pattern, err)
	}
	out := routeContract{summary: op.Summary, description: op.Description}
	if op.RequestBody == nil {
		return out, nil
	}
	if len(op.RequestBody.Content) != 1 {
		return routeContract{}, fmt.Errorf("%s %s : un seul type de corps attendu", r.method, r.pattern)
	}
	for ct, content := range op.RequestBody.Content {
		switch ct {
		case "application/json":
			out.kind = bodyJSON
		case "multipart/form-data":
			out.kind = bodyMultipart
		default:
			return routeContract{}, fmt.Errorf("%s %s : corps %s non gere", r.method, r.pattern, ct)
		}
		resolved, err := inline(content.Schema, d.Components.Schemas, 0)
		if err != nil {
			return routeContract{}, fmt.Errorf("%s %s : %w", r.method, r.pattern, err)
		}
		schema, ok := resolved.(map[string]any)
		if !ok || schema["type"] != "object" {
			return routeContract{}, fmt.Errorf("%s %s : le corps n'est pas un objet", r.method, r.pattern)
		}
		out.schema = schema
	}
	return out, nil
}

// maxDepth : au-dela, une reference boucle.
const maxDepth = 24

// dropped : mots du contrat qui n'ont rien a faire dans un schema d'outil.
//
// default surtout : le SDK l'appliquerait a l'entree, et une cle absente d'une
// mise a jour partielle deviendrait une valeur.
var dropped = map[string]bool{
	"default": true, "example": true, "examples": true, "xml": true,
	"externalDocs": true, "discriminator": true,
}

// inline resout les references et ramene les tournures OpenAPI 3.0 au JSON
// Schema que le SDK valide : nullable devient un type qui admet null, sans
// quoi un null legitime serait refuse avant d'atteindre la route.
func inline(node any, schemas map[string]any, depth int) (any, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("reference circulaire")
	}
	switch v := node.(type) {
	case map[string]any:
		if ref, ok := v["$ref"].(string); ok {
			name, found := strings.CutPrefix(ref, "#/components/schemas/")
			target, exists := schemas[name]
			if !found || !exists {
				return nil, fmt.Errorf("reference %s introuvable", ref)
			}
			resolved, err := inline(target, schemas, depth+1)
			if err != nil {
				return nil, err
			}
			// Une description posee a cote de la reference l'emporte.
			if desc, ok := v["description"].(string); ok {
				if m, isMap := resolved.(map[string]any); isMap {
					m = maps.Clone(m)
					m["description"] = desc
					return m, nil
				}
			}
			return resolved, nil
		}
		out := make(map[string]any, len(v))
		for k, child := range v {
			if dropped[k] {
				continue
			}
			resolved, err := inline(child, schemas, depth+1)
			if err != nil {
				return nil, err
			}
			out[k] = resolved
		}
		nullable, _ := out["nullable"].(bool)
		delete(out, "nullable")
		if nullable {
			admitNull(out)
		}
		dropReadOnly(out)
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			resolved, err := inline(child, schemas, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = resolved
		}
		return out, nil
	default:
		return v, nil
	}
}

// admitNull elargit un schema a null.
func admitNull(s map[string]any) {
	switch t := s["type"].(type) {
	case string:
		if t != "null" {
			s["type"] = []any{t, "null"}
		}
	case []any:
		if !slices.Contains(t, any("null")) {
			s["type"] = append(slices.Clone(t), "null")
		}
	}
	if enum, ok := s["enum"].([]any); ok && !slices.Contains(enum, nil) {
		s["enum"] = append(slices.Clone(enum), nil)
	}
	// Une composition (allOf autour d'une reference) n'a pas de type : on
	// l'enveloppe.
	if _, typed := s["type"]; !typed {
		if all, ok := s["allOf"]; ok {
			delete(s, "allOf")
			s["anyOf"] = []any{map[string]any{"allOf": all}, map[string]any{"type": "null"}}
		}
	}
}

// dropReadOnly retire d'un objet les champs que le serveur ecrit seul.
func dropReadOnly(s map[string]any) {
	props, ok := s["properties"].(map[string]any)
	if !ok {
		return
	}
	for name, p := range props {
		if m, ok := p.(map[string]any); ok && m["readOnly"] == true {
			delete(props, name)
			if req, ok := s["required"].([]any); ok {
				s["required"] = slices.DeleteFunc(slices.Clone(req), func(x any) bool { return x == name })
			}
		}
	}
}
