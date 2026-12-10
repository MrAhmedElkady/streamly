package services

import (
	"github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/support/carbon"

	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/models"
)

type AuditEntry struct {
	ActorType   string // user | api_token | node | system
	ActorID     string
	Action      string // e.g. auth.login, broadcast.started
	SubjectType string
	SubjectID   string
	Changes     map[string]any // never include secrets
}

type AuditService struct{}

func NewAuditService() *AuditService {
	return &AuditService{}
}

// Record writes an audit entry. Failures are logged, never returned: an audit
// write must not break the action it describes.
func (s *AuditService) Record(ctx http.Context, e AuditEntry) {
	if e.ActorType == "" {
		e.ActorType = "user"
	}
	if e.Changes == nil {
		e.Changes = map[string]any{}
	}
	now := carbon.NewDateTime(carbon.Now())
	entry := models.AuditLog{
		ID:          models.NewID(),
		ActorType:   e.ActorType,
		ActorID:     optional(e.ActorID),
		Action:      e.Action,
		SubjectType: optional(e.SubjectType),
		SubjectID:   optional(e.SubjectID),
		Changes:     e.Changes,
		CreatedAt:   now,
	}
	if ctx != nil {
		if tokenID, ok := ctx.Value(api.TokenKey).(string); ok && e.ActorType == "user" {
			// Done with an API token: record the token, keep the user in changes.
			e.Changes["via_api_token"] = tokenID
			entry.Changes = e.Changes
		}
		entry.IP = optional(api.ClientIP(ctx))
		entry.UserAgent = optional(ctx.Request().Header("User-Agent"))
		if id, ok := ctx.Value(api.RequestIDKey).(string); ok {
			entry.RequestID = optional(id)
		}
	}
	if err := facades.Orm().Query().Create(&entry); err != nil {
		facades.Log().Errorf("audit log write failed: action=%s error=%v", e.Action, err)
	}
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
