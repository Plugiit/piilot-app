package claude

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Outils d'ecriture.
//
// Chacun est une ligne de table : un nom, ce qu'il fait, la route REST qu'il
// rappelle, la portee qu'il exige et l'effet qu'il a hors de Piilot. Le
// schema d'entree vient du contrat OpenAPI de la route (spec.go) ; le corps
// part tel que Claude l'a ecrit, sans les identifiants du chemin.

// effect : ce qu'un outil fait au-dela d'une modification de Piilot. Il fixe
// les annotations MCP, par lesquelles Claude decide de demander l'accord de
// l'utilisateur, et la mention ajoutee a la description.
type effect uint8

const (
	// changes : modifie Piilot, rien ne sort de l'agence.
	changes effect = iota
	// deletes : supprime, sans retour possible.
	deletes
	// toClient : envoie un e-mail au client, ou publie ou retire quelque
	// chose sur son portail. Toujours confirme.
	toClient
	// sensitive : comptes, roles, permissions, secrets, RGPD.
	sensitive
)

// pathID : un identifiant du chemin, tel que Claude le fournit.
type pathID struct {
	// name : l'argument de l'outil (project_id…).
	name string
	// of : ce qu'il designe, pour la description (« du projet »).
	of string
	// code : un code (celui d'un role) plutot qu'un UUID.
	code bool
}

// codePattern : la forme d'un code de role.
var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// parse lit l'identifiant fourni par Claude et le rend sous la forme qui
// entrera dans le chemin.
func (p pathID) parse(raw string) (string, error) {
	if p.code {
		raw = strings.TrimSpace(raw)
		if !codePattern.MatchString(raw) {
			return "", fmt.Errorf("%s : code invalide", p.name)
		}
		return raw, nil
	}
	id, err := parseID(p.name, raw)
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// schema : la propriete d'entree de l'identifiant.
func (p pathID) schema() map[string]any {
	if p.code {
		return map[string]any{"type": "string", "pattern": codePattern.String(), "description": "Code " + p.of + "."}
	}
	return map[string]any{"type": "string", "format": "uuid", "description": "Identifiant (UUID) " + p.of + "."}
}

// writeTool : un outil d'ecriture.
type writeTool struct {
	name  string
	title string
	// lead : ce que fait l'outil, en une ou deux phrases. La mention de
	// l'effet et la description du contrat s'y ajoutent.
	lead   string
	route  route
	scope  string
	ids    []pathID
	effect effect
	// external : la route joint un service tiers (Uptime Kuma, Coolify…).
	external bool
	// fixed : valeurs du corps imposees par l'outil, absentes du schema.
	fixed map[string]any
	// hide : champs du corps que l'outil ne propose pas.
	hide []string
	// only : les seuls champs du corps que l'outil propose ; vide, tous.
	// Deux outils sur une meme route separent un geste banal d'un geste
	// qui touche au client.
	only []string
	// replaces : la route remplace une fiche, une liste ou un fichier en
	// entier, un champ omis s'efface. Signale a Claude comme destructif.
	replaces bool
	// confirmIf : exige confirm=true pour cet appel-la seulement, quand le
	// corps rend quelque chose visible du client.
	confirmIf func(body map[string]any) bool
	// optional : champs requis par la route mais que l'outil complete
	// lui-meme (prepare).
	optional []string
	// check : refuse un appel avant la route.
	check func(sess *session, ids []string, body map[string]any) error
	// prepare : complete le corps avant l'appel, par d'autres routes
	// ouvertes aux outils (lire la fiche qu'une mise a jour remplace).
	prepare func(ctx context.Context, s *Server, sess *session, ids []string, body map[string]any) error
	// reads : routes de lecture que prepare rappelle.
	reads []route
	// confirm : exige confirm=true meme hors envoi au client (qui reçoit
	// les e-mails du client, par exemple).
	confirm bool
}

// registerWriteTools declare les outils d'ecriture, famille par famille.
func registerWriteTools(s *Server) {
	registerProjectTools(s)
	registerSettingsTools(s)
	registerClientTools(s)
	registerAdminTools(s)
}

// confirmed : les outils dont l'appel exige confirm=true. Tout envoi au
// client l'exige.
func (t writeTool) confirmed() bool { return t.effect == toClient || t.confirm }

// Champs propres aux outils, ajoutes au schema de la route.
const (
	argConfirm    = "confirm"
	argFileName   = "file_name"
	argFileBase64 = "file_base64"
	argFileText   = "file_text"
)

var (
	errConfirm    = errors.New("action non confirmée : décrivez-la à l'utilisateur, attendez son accord explicite, puis rappelez l'outil avec confirm à true")
	errFile       = errors.New("fichier : donnez file_name, et soit file_base64 (contenu encodé en base64), soit file_text (texte brut en UTF-8)")
	errFileBase64 = errors.New("fichier : contenu base64 illisible")
)

// effectNote : la mention ajoutee a la description, selon l'effet.
func (t writeTool) effectNote() string {
	switch t.effect {
	case deletes:
		if t.confirm {
			return "Irréversible, et visible du client : la suppression ne se défait pas. Attendez l'accord explicite de l'utilisateur, puis appelez avec confirm à true."
		}
		return "Irréversible : la suppression ne se défait pas. Demandez l'accord de l'utilisateur avant l'appel."
	case toClient:
		return "Écrit au client. Décrivez à l'utilisateur ce qui va partir et à qui, attendez son accord explicite, puis appelez avec confirm à true."
	case sensitive:
		if t.confirm {
			return "Geste sensible. Décrivez-le à l'utilisateur, attendez son accord explicite, puis appelez avec confirm à true."
		}
		return "Geste sensible. Demandez l'accord de l'utilisateur avant l'appel."
	default:
		return ""
	}
}

// addWrite declare un outil d'ecriture. Une incoherence avec le contrat
// (route absente, champ du corps qui porte le nom d'un identifiant) est une
// faute de programmation : elle arrete le demarrage, et les tests la voient.
func addWrite(s *Server, t writeTool) {
	if t.scope == "" {
		panic(fmt.Sprintf("outil %s : portee manquante", t.name))
	}
	if t.confirmIf != nil && t.confirmed() {
		panic(fmt.Sprintf("outil %s : confirmation toujours et sous condition a la fois", t.name))
	}
	if t.confirm && t.effect != sensitive && t.effect != deletes {
		panic(fmt.Sprintf("outil %s : confirm hors geste sensible ou suppression, l'effet doit le dire", t.name))
	}
	if _, dup := s.scopes[t.name]; dup {
		panic(fmt.Sprintf("outil %s declare deux fois", t.name))
	}
	rc, err := lookup(t.route)
	if err != nil {
		panic(fmt.Sprintf("outil %s : %v", t.name, err))
	}
	input, err := t.inputSchema(rc)
	if err != nil {
		panic(fmt.Sprintf("outil %s : %v", t.name, err))
	}

	s.scopes[t.name] = t.scope
	s.open(t.route)
	s.open(t.reads...)

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name: t.name, Title: t.title, Description: t.description(rc), InputSchema: input,
		Annotations: &mcp.ToolAnnotations{
			Title:           t.title,
			ReadOnlyHint:    false,
			DestructiveHint: ptr(t.effect != changes || t.replaces || t.confirmIf != nil),
			IdempotentHint:  t.route.method != http.MethodPost,
			OpenWorldHint:   ptr(t.effect == toClient || t.external),
		},
	}, wrap(s, t.name, func(ctx context.Context, sess *session, in map[string]any) (any, error) {
		return s.runWrite(ctx, sess, t, rc.kind, in)
	}))
}

// description : ce que fait l'outil, son effet, puis le contrat de la route.
func (t writeTool) description(rc routeContract) string {
	parts := []string{t.lead}
	if note := t.effectNote(); note != "" {
		parts = append(parts, note)
	}
	if d := strings.TrimSpace(rc.description); d != "" {
		parts = append(parts, d)
	}
	return strings.Join(parts, "\n\n")
}

// inputSchema compose l'entree de l'outil : identifiants, champs du corps,
// fichier et confirmation. Rien d'autre n'est admis : une cle inconnue est
// refusee avant la route plutot qu'ignoree en silence.
func (t writeTool) inputSchema(rc routeContract) (*jsonschema.Schema, error) {
	props := map[string]any{}
	required := []any{}
	for _, p := range t.ids {
		props[p.name] = p.schema()
		required = append(required, p.name)
	}

	skip := func(name string) bool {
		_, isFixed := t.fixed[name]
		outside := len(t.only) > 0 && !slices.Contains(t.only, name)
		return isFixed || outside || slices.Contains(t.hide, name)
	}
	if rc.schema != nil {
		body, _ := rc.schema["properties"].(map[string]any)
		for name, p := range body {
			if skip(name) || (rc.kind == bodyMultipart && isBinary(p)) {
				continue
			}
			if _, clash := props[name]; clash {
				return nil, fmt.Errorf("le champ %s du corps porte le nom d'un identifiant", name)
			}
			props[name] = p
		}
		req, _ := rc.schema["required"].([]any)
		for _, r := range req {
			name, _ := r.(string)
			if skip(name) || slices.Contains(t.optional, name) {
				continue
			}
			if rc.kind == bodyMultipart && isBinary(body[name]) {
				continue
			}
			required = append(required, name)
		}
	}
	for name := range t.fixed {
		if _, inBody := props[name]; inBody {
			return nil, fmt.Errorf("champ impose %s encore propose", name)
		}
	}
	for _, name := range t.only {
		if _, inBody := props[name]; !inBody {
			return nil, fmt.Errorf("champ %s absent du corps de la route", name)
		}
	}
	if t.confirmIf != nil {
		props[argConfirm] = map[string]any{
			"type":        "boolean",
			"description": "true quand l'appel rend quelque chose visible du client, une fois l'accord explicite de l'utilisateur obtenu.",
		}
	}

	if rc.kind == bodyMultipart {
		props[argFileName] = map[string]any{
			"type": "string", "minLength": 1, "description": "Nom du fichier, extension comprise (devis.pdf).",
		}
		props[argFileBase64] = map[string]any{
			"type": "string", "description": "Contenu du fichier encodé en base64. Exclusif de file_text.",
		}
		props[argFileText] = map[string]any{
			"type": "string", "description": "Contenu d'un fichier texte, en clair (UTF-8). Exclusif de file_base64.",
		}
		required = append(required, argFileName)
	}
	if t.confirmed() {
		props[argConfirm] = map[string]any{
			"type": "boolean", "const": true,
			"description": "true, une fois l'accord explicite de l'utilisateur obtenu pour ce geste précis.",
		}
		required = append(required, argConfirm)
	}

	raw := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		raw["required"] = required
	}
	// La description du corps parle de la route ; un outil qui complete le
	// corps lui-meme (prepare) la contredirait.
	if d, ok := rc.schema["description"].(string); ok && d != "" && t.prepare == nil {
		raw["description"] = d
	}
	return toSchema(raw)
}

// toSchema lit un schema ecrit en objet JSON et verifie qu'il se resout.
func toSchema(raw map[string]any) (*jsonschema.Schema, error) {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(encoded, &schema); err != nil {
		return nil, fmt.Errorf("schema illisible : %w", err)
	}
	if _, err := schema.Resolve(&jsonschema.ResolveOptions{ValidateDefaults: true}); err != nil {
		return nil, fmt.Errorf("schema invalide : %w", err)
	}
	return &schema, nil
}

func isBinary(p any) bool {
	m, ok := p.(map[string]any)
	return ok && m["type"] == "string" && m["format"] == "binary"
}

// runWrite execute un outil d'ecriture : confirmation, identifiants, corps,
// rappel de la route.
func (s *Server) runWrite(ctx context.Context, sess *session, t writeTool, kind bodyKind, in map[string]any) (any, error) {
	body := maps.Clone(in)
	if body == nil {
		body = map[string]any{}
	}
	if t.confirmed() {
		if body[argConfirm] != true {
			return nil, errConfirm
		}
		delete(body, argConfirm)
	}
	if t.confirmIf != nil {
		if t.confirmIf(body) && body[argConfirm] != true {
			return nil, errConfirm
		}
		delete(body, argConfirm)
	}
	ids := make([]string, 0, len(t.ids))
	for _, p := range t.ids {
		raw, _ := body[p.name].(string)
		id, err := p.parse(raw)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
		delete(body, p.name)
	}
	maps.Copy(body, t.fixed)
	if t.check != nil {
		if err := t.check(sess, ids, body); err != nil {
			return nil, err
		}
	}
	if t.prepare != nil {
		if err := t.prepare(ctx, s, sess, ids, body); err != nil {
			return nil, err
		}
	}

	req := request{tool: t.name, route: t.route, ids: ids}
	switch kind {
	case bodyJSON:
		req.body = body
	case bodyMultipart:
		raw, contentType, err := multipartBody(body)
		if err != nil {
			return nil, err
		}
		req.raw, req.contentType = raw, contentType
	}
	out, err := s.call(ctx, sess, req)
	if err != nil {
		return nil, err
	}
	// Ce que rend une route d'ecriture peut citer un client (un ticket, un
	// retour) : marque comme donnee, sauf un simple accuse.
	if m, ok := out.(map[string]any); ok && len(m) == 1 && m["ok"] == true {
		return out, nil
	}
	return untrusted(out), nil
}

// multipartBody forme le corps d'une route qui recoit un fichier : le fichier
// sous « file », les autres champs en valeurs de formulaire.
func multipartBody(body map[string]any) ([]byte, string, error) {
	name, _ := body[argFileName].(string)
	b64, hasB64 := body[argFileBase64].(string)
	text, hasText := body[argFileText].(string)
	if strings.TrimSpace(name) == "" || hasB64 == hasText {
		return nil, "", errFile
	}
	var content []byte
	if hasB64 {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
		if err != nil {
			return nil, "", errFileBase64
		}
		content = decoded
	} else {
		content = []byte(text)
	}
	delete(body, argFileName)
	delete(body, argFileBase64)
	delete(body, argFileText)

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, k := range slices.Sorted(maps.Keys(body)) {
		v := body[k]
		if v == nil {
			continue
		}
		if err := w.WriteField(k, formValue(v)); err != nil {
			return nil, "", err
		}
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{
		"name": "file", "filename": filepath.Base(name),
	}))
	header.Set("Content-Type", fileType(name, content))
	part, err := w.CreatePart(header)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(content); err != nil {
		return nil, "", err
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

// formValue ecrit une valeur de formulaire.
func formValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		encoded, _ := json.Marshal(x)
		return string(encoded)
	}
}

// fileType : le type annonce du fichier. La route verifie le contenu
// elle-meme quand elle restreint les types.
func fileType(name string, content []byte) string {
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); t != "" {
		return t
	}
	return http.DetectContentType(content)
}
