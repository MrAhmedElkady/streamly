package v1

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	nethttp "net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/facades"
	"streamly/app/http/middleware"
	"streamly/app/services"
	apidocs "streamly/docs/api"
	"streamly/internal/buildinfo"
)

// MCP: a Model Context Protocol server (streamable HTTP, JSON responses) so
// AI agents — Claude, Cursor and others — can run Streamly. It needs an API
// token (Authorization: Bearer stly_…). Every tool is a call to the REST API
// made with that same token, so the agent can do exactly what the token's
// user may do, in their account only.

type McpController struct{}

func NewMcpController() *McpController { return &McpController{} }

const mcpProtocol = "2025-06-18"

var mcpProtocols = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// mcpTool maps a tool to a REST call. Path holds {name} placeholders taken
// from the arguments; other arguments go in the query (GET/DELETE) or the
// JSON body. Shape, when set, trims the response for the model.
type mcpTool struct {
	Name, Description, Method, Path string
	Input                           map[string]any
	Shape                           func(data any) any
	Body                            func(args map[string]any) any
}

func props(required []string, p map[string]any) map[string]any {
	s := map[string]any{"type": "object", "properties": p}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
func num(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }
func strs(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}

var idArg = map[string]any{"id": str("Broadcast id (from list_broadcasts)")}

// shapeBroadcast keeps what a model needs from a broadcast.
func shapeBroadcast(v any) any {
	b, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{"id": b["id"], "name": b["name"], "status": b["status"]}
	if p, ok := b["encoding_profile"].(map[string]any); ok {
		out["profile"] = p["name"]
	}
	if r, ok := b["current_run"].(map[string]any); ok && r != nil {
		out["run"] = map[string]any{"status": r["status"], "attempt": r["attempt"], "live_at": r["live_at"], "error": r["error"]}
	}
	var srcs, dests []string
	if ss, ok := b["sources"].([]any); ok {
		for _, s := range ss {
			if m, ok := s.(map[string]any); ok {
				if src, ok := m["source"].(map[string]any); ok {
					srcs = append(srcs, fmt.Sprintf("%v (%v)", src["name"], m["role"]))
				}
			}
		}
	}
	if ds, ok := b["destinations"].([]any); ok {
		for _, d := range ds {
			if m, ok := d.(map[string]any); ok {
				if dest, ok := m["destination"].(map[string]any); ok {
					dests = append(dests, fmt.Sprint(dest["name"]))
				}
			}
		}
	}
	out["sources"], out["destinations"] = srcs, dests
	return out
}

func shapeList(f func(any) any) func(any) any {
	return func(v any) any {
		list, ok := v.([]any)
		if !ok {
			return v
		}
		out := make([]any, 0, len(list))
		for _, x := range list {
			out = append(out, f(x))
		}
		return out
	}
}

func pick(keys ...string) func(any) any {
	return func(v any) any {
		m, ok := v.(map[string]any)
		if !ok {
			return v
		}
		out := map[string]any{}
		for _, k := range keys {
			if x, ok := m[k]; ok {
				out[k] = x
			}
		}
		return out
	}
}

var mcpTools = []mcpTool{
	{Name: "get_account", Description: "Your account: plan, limits, expiry and current usage (broadcasts on air, sources, storage).",
		Method: "GET", Path: "/account", Input: props(nil, map[string]any{})},
	{Name: "list_broadcasts", Description: "List broadcasts with their status (live, starting, reconnecting, stopped, failed, draft, scheduled), source and destinations.",
		Method: "GET", Path: "/broadcasts", Shape: shapeList(shapeBroadcast),
		Input: props(nil, map[string]any{"status": str("Only this status, e.g. live"), "search": str("Name contains")})},
	{Name: "get_broadcast", Description: "One broadcast in detail: status, current run, sources, destinations, profile and overlay.",
		Method: "GET", Path: "/broadcasts/{id}", Input: props([]string{"id"}, idArg)},
	{Name: "start_broadcast", Description: "Start a broadcast (go live). It connects to the source and pushes to every enabled destination.",
		Method: "POST", Path: "/broadcasts/{id}/start", Input: props([]string{"id"}, idArg)},
	{Name: "stop_broadcast", Description: "Stop a broadcast: it goes off air on every destination.",
		Method: "POST", Path: "/broadcasts/{id}/stop", Input: props([]string{"id"}, idArg)},
	{Name: "restart_broadcast", Description: "Restart a running broadcast (a few seconds off air), e.g. after it froze.",
		Method: "POST", Path: "/broadcasts/{id}/restart", Input: props([]string{"id"}, idArg)},
	{Name: "get_broadcast_logs", Description: "Recent FFmpeg log lines of a broadcast's latest run (live, or stored warnings and errors).",
		Method: "GET", Path: "/broadcasts/{id}/logs", Input: props([]string{"id"}, idArg),
		Shape: func(v any) any {
			if l, ok := v.([]any); ok && len(l) > 80 {
				return l[len(l)-80:]
			}
			return v
		}},
	{Name: "create_broadcast", Description: "Create a broadcast from a source and destinations (ids from list_sources and list_destinations). It isn't started.",
		Method: "POST", Path: "/broadcasts", Shape: shapeBroadcast,
		Input: props([]string{"name", "primary_source_id", "destination_ids"}, map[string]any{
			"name": str("Name"), "primary_source_id": str("Source id"), "destination_ids": strs("Destination ids"),
			"fallback_source_ids": strs("Sources to switch to when the primary fails"), "encoding_profile_id": str("Profile id (list_encoding_profiles); default if empty"),
			"overlay_template_id": str("Studio overlay id, optional")})},
	{Name: "list_sources", Description: "List sources (IPTV/HLS links, RTMP, SRT, files) with health and probe info. Credentials in links are hidden.",
		Method: "GET", Path: "/sources", Shape: shapeList(pick("id", "name", "type", "url", "health_status", "last_error", "probe")),
		Input: props(nil, map[string]any{"search": str("Name contains"), "type": str("hls, rtmp, srt, file or playlist")})},
	{Name: "add_source", Description: "Add a source from a link: an HLS/IPTV URL (http/https), rtmp:// or srt://. It's checked with FFprobe in the background.",
		Method: "POST", Path: "/sources", Input: props([]string{"name", "url"}, map[string]any{
			"name": str("Name"), "url": str("Stream link"), "type": str("hls (default for http/https), rtmp or srt"),
			"user_agent": str("HTTP User-Agent the provider expects, optional"), "referer": str("HTTP Referer, optional")}),
		Body: func(a map[string]any) any {
			u := fmt.Sprint(a["url"])
			typ, _ := a["type"].(string)
			if typ == "" {
				typ = "hls"
				if strings.HasPrefix(u, "rtmp") {
					typ = "rtmp"
				} else if strings.HasPrefix(u, "srt") {
					typ = "srt"
				}
			}
			opts := map[string]any{"timeout_seconds": 15, "reconnect": true}
			for _, k := range []string{"user_agent", "referer"} {
				if v, ok := a[k]; ok {
					opts[k] = v
				}
			}
			return map[string]any{"name": a["name"], "type": typ, "url": u, "options": opts}
		}},
	{Name: "check_source", Description: "Probe a source now with FFprobe: is it reachable, what video and audio does it carry.",
		Method: "POST", Path: "/sources/{id}/probe", Input: props([]string{"id"}, map[string]any{"id": str("Source id")})},
	{Name: "list_destinations", Description: "List destinations (Telegram, YouTube, RTMP servers…). Stream keys are never shown.",
		Method: "GET", Path: "/destinations", Shape: shapeList(pick("id", "name", "platform", "rtmp_url", "enabled", "health_status", "last_error")),
		Input: props(nil, map[string]any{})},
	{Name: "list_encoding_profiles", Description: "Encoding profiles (resolution, frame rate, bitrate) a broadcast can use.",
		Method: "GET", Path: "/encoding-profiles", Shape: shapeList(pick("id", "name", "video", "audio")), Input: props(nil, map[string]any{})},
	{Name: "list_schedules", Description: "Scheduled starts of broadcasts, with the next run time.",
		Method: "GET", Path: "/schedules", Input: props(nil, map[string]any{"broadcast_id": str("Only this broadcast")})},
	{Name: "create_schedule", Description: "Schedule a broadcast to start at a time (once, or repeating with an RRULE), optionally stopping after a duration.",
		Method: "POST", Path: "/schedules", Input: props([]string{"broadcast_id", "kind", "starts_at", "timezone"}, map[string]any{
			"broadcast_id": str("Broadcast id"), "kind": str("once or recurring"), "starts_at": str("Local time in the timezone, e.g. 2026-12-24T20:00"),
			"timezone": str("IANA zone, e.g. Africa/Cairo"), "rrule": str("recurring: e.g. FREQ=WEEKLY;BYDAY=FR"),
			"duration_seconds": num("Stop after this many seconds (60 to 604800), optional")})},
	{Name: "delete_schedule", Description: "Delete a schedule (the broadcast stays).",
		Method: "DELETE", Path: "/schedules/{id}", Input: props([]string{"id"}, map[string]any{"id": str("Schedule id")})},
	{Name: "get_live_texts", Description: "The editable texts of a broadcast's overlay (lower thirds, tickers) and their current values.",
		Method: "GET", Path: "/broadcasts/{id}/overlay-text", Input: props([]string{"id"}, idArg)},
	{Name: "set_live_text", Description: "Change a text of the overlay on air (e.g. the score or a headline); it updates within about a second, no restart.",
		Method: "PUT", Path: "/broadcasts/{id}/overlay-text", Input: props([]string{"id", "key", "text"}, map[string]any{
			"id": str("Broadcast id"), "key": str("Text key from get_live_texts"), "text": str("New text")})},
	{Name: "get_analytics", Description: "Streaming hours, runs, failures and destination reliability over the last N days.",
		Method: "GET", Path: "/analytics", Input: props(nil, map[string]any{"days": num("Days back (1 to 90, default 7)")}),
		Shape: pick("totals", "destinations", "days")},
	{Name: "get_recent_events", Description: "The latest broadcast events (started, live, failed, recovered, stopped) across your account.",
		Method: "GET", Path: "/events/recent", Input: props(nil, map[string]any{})},
}

func toolByName(name string) *mcpTool {
	for i := range mcpTools {
		if mcpTools[i].Name == name {
			return &mcpTools[i]
		}
	}
	return nil
}

func (c *McpController) Get(ctx http.Context) http.Response {
	// No server-sent stream: every answer comes back on the POST.
	ctx.Response().Header("Allow", "POST")
	return ctx.Response().String(nethttp.StatusMethodNotAllowed, "Use POST with JSON-RPC (Model Context Protocol, streamable HTTP).")
}

func (c *McpController) Post(ctx http.Context) http.Response {
	raw, ok := middleware.BearerToken(ctx)
	if !ok {
		ctx.Response().Header("WWW-Authenticate", `Bearer realm="streamly"`)
		return ctx.Response().Json(nethttp.StatusUnauthorized, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"),
			Error: &rpcError{Code: -32001, Message: "Send an API token: Authorization: Bearer stly_… (Settings → API tokens)"}})
	}
	if _, _, _, err := services.VerifyToken(raw); err != nil {
		ctx.Response().Header("WWW-Authenticate", `Bearer realm="streamly", error="invalid_token"`)
		return ctx.Response().Json(nethttp.StatusUnauthorized, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"),
			Error: &rpcError{Code: -32001, Message: "This API token is invalid, expired or revoked."}})
	}
	body, err := io.ReadAll(io.LimitReader(ctx.Request().Origin().Body, 1<<20))
	if err != nil {
		return ctx.Response().Json(nethttp.StatusBadRequest, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "Can't read the request."}})
	}
	call := func(req rpcRequest) *rpcResponse { return c.handle(ctx, raw, req) }

	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var reqs []rpcRequest
		if json.Unmarshal(trimmed, &reqs) != nil {
			return ctx.Response().Json(nethttp.StatusBadRequest, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "Parse error"}})
		}
		var out []*rpcResponse
		for _, r := range reqs {
			if res := call(r); res != nil {
				out = append(out, res)
			}
		}
		if len(out) == 0 {
			return ctx.Response().String(nethttp.StatusAccepted, "")
		}
		return ctx.Response().Json(nethttp.StatusOK, out)
	}
	var req rpcRequest
	if json.Unmarshal(trimmed, &req) != nil {
		return ctx.Response().Json(nethttp.StatusBadRequest, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "Parse error"}})
	}
	res := call(req)
	if res == nil { // a notification
		return ctx.Response().String(nethttp.StatusAccepted, "")
	}
	return ctx.Response().Json(nethttp.StatusOK, res)
}

func (c *McpController) handle(ctx http.Context, token string, req rpcRequest) *rpcResponse {
	if len(req.ID) == 0 {
		return nil // notifications (e.g. notifications/initialized) get no answer
	}
	ok := func(result any) *rpcResponse { return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result} }
	bad := func(code int, msg string) *rpcResponse {
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: code, Message: msg}}
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := mcpProtocol
		for _, v := range mcpProtocols {
			if v == p.ProtocolVersion {
				version = v
			}
		}
		return ok(map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "streamly", "title": "Streamly", "version": buildinfo.Version},
			"instructions": "Streamly runs live broadcasts: a source (IPTV/HLS link, RTMP, SRT or file) is encoded once and pushed to destinations " +
				"(Telegram, YouTube, RTMP servers). Use list_broadcasts to find ids, then start_broadcast / stop_broadcast. " +
				"Ask the user before starting or stopping broadcasts that are on air for an audience.",
		})
	case "ping":
		return ok(map[string]any{})
	case "tools/list":
		list := make([]map[string]any, 0, len(mcpTools))
		for _, t := range mcpTools {
			list = append(list, map[string]any{"name": t.Name, "description": t.Description, "inputSchema": t.Input})
		}
		return ok(map[string]any{"tools": list})
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &p) != nil {
			return bad(-32602, "Invalid params")
		}
		t := toolByName(p.Name)
		if t == nil {
			return bad(-32602, "Unknown tool: "+p.Name)
		}
		text, isErr := c.run(ctx, token, t, p.Arguments)
		return ok(map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isErr})
	case "resources/list":
		return ok(map[string]any{"resources": []any{}})
	case "prompts/list":
		return ok(map[string]any{"prompts": []any{}})
	}
	return bad(-32601, "Method not found: "+req.Method)
}

// run makes the tool's REST call with the caller's token, in process.
func (c *McpController) run(ctx http.Context, token string, t *mcpTool, args map[string]any) (string, bool) {
	if args == nil {
		args = map[string]any{}
	}
	path := t.Path
	rest := map[string]any{}
	for k, v := range args {
		ph := "{" + k + "}"
		if strings.Contains(path, ph) {
			path = strings.ReplaceAll(path, ph, url.PathEscape(fmt.Sprint(v)))
		} else {
			rest[k] = v
		}
	}
	if strings.Contains(path, "{") {
		return "Missing argument: " + path, true
	}
	if t.Name == "get_analytics" {
		days := 7
		if d, ok := rest["days"].(float64); ok && d >= 1 && d <= 90 {
			days = int(d)
		}
		now := time.Now().UTC()
		rest = map[string]any{"from": now.AddDate(0, 0, -days).Format(time.RFC3339), "to": now.Format(time.RFC3339)}
	}
	target := "/api/v1" + path
	var body io.Reader
	if t.Method == "GET" || t.Method == "DELETE" {
		q := url.Values{}
		keys := make([]string, 0, len(rest))
		for k := range rest {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			q.Set(k, fmt.Sprint(rest[k]))
		}
		if len(q) > 0 {
			target += "?" + q.Encode()
		}
	} else {
		payload := any(rest)
		if t.Body != nil {
			payload = t.Body(args)
		}
		b, _ := json.Marshal(payload)
		body = bytes.NewReader(b)
	}
	req := httptest.NewRequest(t.Method, target, body)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Streamly-MCP")
	req.RemoteAddr = ctx.Request().Origin().RemoteAddr
	rec := httptest.NewRecorder()
	facades.Route().ServeHTTP(rec, req)

	var env struct {
		Data  any `json:"data"`
		Error *struct {
			Message string              `json:"message"`
			Fields  map[string][]string `json:"fields"`
		} `json:"error"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &env) != nil {
		return fmt.Sprintf("HTTP %d", rec.Code), rec.Code >= 400
	}
	if rec.Code >= 400 || env.Error != nil {
		msg := fmt.Sprintf("HTTP %d", rec.Code)
		if env.Error != nil {
			msg = env.Error.Message
			for f, m := range env.Error.Fields {
				msg += fmt.Sprintf(" %s: %s.", f, strings.Join(m, " "))
			}
		}
		return msg, true
	}
	data := env.Data
	if t.Shape != nil {
		data = t.Shape(data)
	}
	out, _ := json.MarshalIndent(data, "", "  ")
	return string(out), false
}

// OpenAPI serves the API description (public: it's the same as the source).
func OpenAPI(ctx http.Context) http.Response {
	spec := apidocs.Spec
	if i := bytes.IndexByte(spec, '\n'); i >= 0 && bytes.HasPrefix(spec, []byte("#")) {
		spec = spec[i+1:] // drop the YAML comment line: plain JSON
	}
	ctx.Response().Header("Cache-Control", "public, max-age=300")
	return ctx.Response().Data(nethttp.StatusOK, "application/json", spec)
}
