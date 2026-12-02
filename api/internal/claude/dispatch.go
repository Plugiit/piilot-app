package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/valyala/fasthttp"

	"github.com/plugiit/piilot-app/api/internal/middleware"
)

// route : une route REST que les outils ont le droit de rappeler. Le motif
// suit l'OpenAPI : /api/v1/admin/tasks/{id}.
type route struct {
	method  string
	pattern string
}

// sessionTTL : le jeton de session signe pour un rappel ne sert que le temps
// de ce rappel, et ne quitte jamais le processus.
const sessionTTL = time.Minute

var errRouteNotAllowed = errors.New("route non ouverte aux outils")

// apiError : le refus d'une route, tel que l'interface l'aurait recu.
type apiError struct {
	Status  int            `json:"-"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details"`
}

func (e *apiError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = fmt.Sprintf("Erreur HTTP %d", e.Status)
	}
	if e.Code != "" {
		msg += " (" + e.Code + ")"
	}
	if len(e.Details) > 0 {
		if d, err := json.Marshal(e.Details); err == nil {
			msg += " " + string(d)
		}
	}
	return msg
}

// request : un rappel a faire.
type request struct {
	// tool : l'outil qui rappelle, pour le journal d'audit.
	tool  string
	route route
	// ids remplissent les {…} du motif, dans l'ordre : des UUID reformates
	// ou des codes deja valides (le code d'un role).
	ids   []string
	query url.Values
	// body : encode en JSON. Ignore si raw est renseigne.
	body any
	// raw et contentType : un corps deja forme (multipart).
	raw         []byte
	contentType string
}

// call rappelle une route REST dans le processus, au nom du compte de la
// session, et rend sa reponse decodee.
//
// La requete traverse toute la chaine de l'application : garde de session
// (compte actif, role), permission de la route, validation, audit. Le compte
// agit comme depuis l'interface, rien de plus.
func (s *Server) call(_ context.Context, sess *session, r request) (any, error) {
	if !s.routes[r.route] {
		return nil, errRouteNotAllowed
	}
	handler := s.router.Load()
	if handler == nil {
		return nil, errors.New("serveur en cours de demarrage, reessayez")
	}
	path, err := r.route.build(r.ids)
	if err != nil {
		return nil, err
	}
	token, err := s.cfg.Signer.Sign(sess.caller.UserID, sess.caller.Role, sessionTTL)
	if err != nil {
		return nil, fmt.Errorf("signature de la session : %w", err)
	}

	var req fasthttp.Request
	req.Header.SetMethod(r.route.method)
	if len(r.query) > 0 {
		path += "?" + r.query.Encode()
	}
	req.SetRequestURI(path)
	req.Header.SetHost(s.host())
	req.Header.Set(fiber.HeaderUserAgent, "Piilot MCP ("+sess.caller.Client+")")
	req.Header.Set(fiber.HeaderAccept, fiber.MIMEApplicationJSON)
	req.Header.SetCookie(middleware.AccessCookieName, token)
	switch {
	case r.raw != nil:
		req.Header.SetContentType(r.contentType)
		req.SetBody(r.raw)
	case r.body != nil:
		payload, err := json.Marshal(r.body)
		if err != nil {
			return nil, fmt.Errorf("encodage de la requete : %w", err)
		}
		req.Header.SetContentType(fiber.MIMEApplicationJSON)
		req.SetBody(payload)
	}

	var rc fasthttp.RequestCtx
	rc.Init(&req, remoteAddr(sess.ip), nil)
	// La marque vit sur le contexte du rappel, pas dans un en-tete : une
	// requete venue du reseau ne peut pas la porter.
	rc.SetUserValue(toolKey{}, mark{tool: r.tool, client: sess.caller.Client, grant: sess.caller.GrantID})
	(*handler)(&rc)

	status := rc.Response.StatusCode()
	body := bytes.Clone(rc.Response.Body())
	if status >= 400 {
		e := &apiError{Status: status}
		_ = json.Unmarshal(body, e)
		// Un refus rend son detail a Claude : masque comme une reponse.
		redactSecrets(map[string]any(e.Details))
		return nil, e
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return map[string]any{"ok": true}, nil
	}
	var out any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("reponse illisible : %w", err)
	}
	redactSecrets(out)
	// Le resultat structure d'un outil est un objet JSON.
	if _, isObject := out.(map[string]any); !isObject {
		out = map[string]any{"items": out}
	}
	return out, nil
}

// secretKeys : ce qu'une route peut rendre et qui ne doit jamais partir vers
// Claude, donc chez Anthropic : secrets de webhooks, jetons, liens
// d'invitation ou de reinitialisation (qui valent un mot de passe),
// adresses de webhook qui portent leur jeton. Les reglages qui en ont besoin
// se relisent dans l'ecran de Piilot.
var secretKeys = map[string]bool{
	"secret": true, "token": true, "link": true, "webhook_url": true, "hook_url": true, "urls": true,
	"password": true, "imap_password": true, "api_key": true, "api_token": true,
	"access_token": true, "refresh_token": true,
}

// redacted : ce que Claude lit a la place d'un secret.
const redacted = "[masqué : un secret ne sort jamais vers Claude ; il se lit dans l'écran de Piilot]"

// redactSecrets masque les secrets d'une reponse, a toute profondeur. Les
// drapeaux qui disent seulement si un secret est renseigne (api_key_set…)
// restent lisibles.
func redactSecrets(v any) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if secretKeys[k] && child != nil && child != "" {
				x[k] = redacted
				continue
			}
			redactSecrets(child)
		}
	case []any:
		for _, child := range x {
			redactSecrets(child)
		}
	}
}

// toolKey : la cle de la marque d'un rappel.
type toolKey struct{}

// mark : d'ou vient un rappel.
type mark struct {
	tool   string
	client string
	grant  uuid.UUID
}

// Origin dit si la requete est un rappel d'un outil de Claude, et lequel :
// l'outil, le client (Claude, Claude Code) et la connexion. Le journal
// d'audit s'en sert pour tracer chaque modification faite par Claude.
func Origin(c fiber.Ctx) (tool, client string, grant uuid.UUID, ok bool) {
	m, ok := c.Locals(toolKey{}).(mark)
	if !ok {
		return "", "", uuid.Nil, false
	}
	return m.tool, m.client, m.grant, true
}

// open declare les routes qu'un outil rappelle.
func (s *Server) open(routes ...route) {
	for _, r := range routes {
		s.routes[r] = true
	}
}

// segmentPattern : ce qui peut entrer dans un chemin. Un UUID reformate ou
// un code (celui d'un role) passe ; un point, une barre, un pourcent jamais.
var segmentPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// build remplit le motif. Chaque segment est revalide ici, quel que soit
// l'outil qui l'a produit : rien d'autre n'entre dans le chemin.
func (r route) build(ids []string) (string, error) {
	var b strings.Builder
	rest := r.pattern
	for _, id := range ids {
		if !segmentPattern.MatchString(id) {
			return "", fmt.Errorf("motif %s : segment refuse", r.pattern)
		}
		start := strings.IndexByte(rest, '{')
		end := strings.IndexByte(rest, '}')
		if start < 0 || end < start {
			return "", fmt.Errorf("motif %s : trop d'identifiants", r.pattern)
		}
		b.WriteString(rest[:start])
		b.WriteString(id)
		rest = rest[end+1:]
	}
	if strings.ContainsRune(rest, '{') {
		return "", fmt.Errorf("motif %s : identifiant manquant", r.pattern)
	}
	b.WriteString(rest)
	return b.String(), nil
}

// host : l'hote de la ressource, pour que l'application voie le rappel
// arriver sur son propre domaine.
func (s *Server) host() string {
	u, err := url.Parse(s.cfg.Resource)
	if err != nil {
		return "localhost"
	}
	return u.Host
}

// remoteAddr : l'adresse de Claude, pour que le journal et les bornes voient
// le meme appelant que la barriere.
func remoteAddr(ip string) net.Addr {
	addr := &net.TCPAddr{IP: net.ParseIP(ip)}
	if addr.IP == nil {
		addr.IP = net.IPv4zero
	}
	return addr
}

// parseID lit un identifiant fourni par Claude.
func parseID(field, raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return uuid.Nil, fmt.Errorf("%s : identifiant invalide (UUID attendu)", field)
	}
	return id, nil
}
