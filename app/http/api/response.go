// Package api holds the JSON conventions shared by every /api/v1 endpoint.
//
// Success:  {"data": ...}            (+ "meta" for paginated lists)
// Error:    {"error": {"code", "message", "fields"?, "request_id"?}}
package api

import (
	"github.com/goravel/framework/contracts/http"
)

const (
	CodeValidation   = "validation_failed"
	CodeUnauthorized = "unauthenticated"
	CodeForbidden    = "forbidden"
	CodeNotFound     = "not_found"
	CodeConflict     = "conflict"
	CodeRateLimited  = "rate_limited"
	CodeInternal     = "internal_error"
	CodeUnavailable  = "unavailable"
)

type Error struct {
	Code      string              `json:"code"`
	Message   string              `json:"message"`
	Fields    map[string][]string `json:"fields,omitempty"`
	RequestID string              `json:"request_id,omitempty"`
}

func Data(ctx http.Context, status int, data any) http.Response {
	return ctx.Response().Json(status, http.Json{"data": data})
}

func Fail(ctx http.Context, status int, code, message string) http.Response {
	return FailFields(ctx, status, code, message, nil)
}

func FailFields(ctx http.Context, status int, code, message string, fields map[string][]string) http.Response {
	return ctx.Response().Json(status, http.Json{"error": newError(ctx, code, message, fields)})
}

// Abort writes an error envelope from middleware and stops the chain.
func Abort(ctx http.Context, status int, code, message string) {
	ctx.Request().AbortWithStatusJson(status, http.Json{"error": newError(ctx, code, message, nil)})
}

// ValidationFields flattens Goravel validation errors to field -> messages.
func ValidationFields(all map[string]map[string]string) map[string][]string {
	out := make(map[string][]string, len(all))
	for field, rules := range all {
		for _, msg := range rules {
			out[field] = append(out[field], msg)
		}
	}
	return out
}

func newError(ctx http.Context, code, message string, fields map[string][]string) Error {
	id, _ := ctx.Value(RequestIDKey).(string)
	return Error{Code: code, Message: message, Fields: fields, RequestID: id}
}

type contextKey string

const (
	RequestIDKey   contextKey = "request_id"
	UserKey        contextKey = "user"
	PermissionsKey contextKey = "permissions"
	AccountKey     contextKey = "account"
	TokenKey       contextKey = "api_token" // id of the API token, when one authenticated the request
)

// Paginated wraps a list with meta.
func List(ctx http.Context, items any, meta map[string]any) http.Response {
	body := http.Json{"data": items}
	if meta != nil {
		body["meta"] = meta
	}
	return ctx.Response().Json(http.StatusOK, body)
}
