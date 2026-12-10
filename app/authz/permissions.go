// Package authz holds Streamly's permission catalog and default roles.
// The catalog is the single source of truth: the seeder syncs it to the
// database and the Gate checks abilities against it.
package authz

const (
	RoleOwner    = "owner"
	RoleAdmin    = "admin"
	RoleOperator = "operator"
	RoleViewer   = "viewer"
	// RoleCustomer is a sub-account: it sees and runs only its own sources,
	// destinations, broadcasts and media, within its plan's limits.
	RoleCustomer = "customer"
	// Team roles inside a customer account (the customer role is the
	// account's manager).
	RoleTeamOperator = "team_operator"
	RoleTeamViewer   = "team_viewer"
)

// AllAccounts lets staff see and manage every account's data. Without it a
// user sees only rows they own.
const AllAccounts = "accounts.all"

// Wildcard grants every permission. Only the owner role has it.
const Wildcard = "*"

type Permission struct {
	Key         string
	Description string
}

var Permissions = []Permission{
	{"broadcasts.view", "View broadcasts, runs, logs and statistics"},
	{"broadcasts.manage", "Create, edit, duplicate and delete broadcasts"},
	{"broadcasts.control", "Start, stop, restart and pause broadcasts"},
	{"sources.view", "View sources"},
	{"sources.manage", "Create, edit and delete sources"},
	{"destinations.view", "View destinations (never stream keys)"},
	{"destinations.manage", "Create, edit and delete destinations and stream keys"},
	{"media.view", "View the media library"},
	{"media.manage", "Upload, rename, move and delete media"},
	{"overlays.view", "View overlay templates"},
	{"overlays.manage", "Edit overlay templates in the Studio"},
	{"schedules.manage", "Create and edit schedules"},
	{"servers.view", "View streaming servers"},
	{"servers.manage", "Enroll, edit and remove streaming servers"},
	{"analytics.view", "View analytics and export reports"},
	{"settings.manage", "Change system settings"},
	{"system.update", "Install Streamly updates from the panel"},
	{"users.manage", "Manage users and roles"},
	{"audit.view", "View the audit log"},
	{"api_tokens.manage", "Manage own API tokens"},
	{"notifications.manage", "Set up your own email, Telegram and webhook alerts"},
	{"team.manage", "Add and remove members of your account's team"},
	{AllAccounts, "See and manage every account's sources, destinations, broadcasts and media"},
}

type Role struct {
	Name        string
	Description string
	Permissions []string
}

var Roles = []Role{
	{RoleOwner, "Full access, including users and security settings", []string{Wildcard}},
	{RoleAdmin, "Everything except managing users", []string{
		"broadcasts.view", "broadcasts.manage", "broadcasts.control",
		"sources.view", "sources.manage", "destinations.view", "destinations.manage",
		"media.view", "media.manage", "overlays.view", "overlays.manage",
		"schedules.manage", "servers.view", "servers.manage", "analytics.view",
		"settings.manage", "audit.view", "api_tokens.manage", "notifications.manage", "team.manage", AllAccounts,
	}},
	{RoleOperator, "Runs broadcasts and edits content, no infrastructure or settings", []string{
		"broadcasts.view", "broadcasts.manage", "broadcasts.control",
		"sources.view", "sources.manage", "destinations.view",
		"media.view", "media.manage", "overlays.view", "overlays.manage",
		"schedules.manage", "servers.view", "analytics.view", "api_tokens.manage", "notifications.manage",
	}},
	{RoleViewer, "Read-only access", []string{
		"broadcasts.view", "sources.view", "destinations.view", "media.view",
		"overlays.view", "servers.view", "analytics.view", "notifications.manage",
	}},
	{RoleCustomer, "A customer account: only its own data, within its plan", []string{
		"broadcasts.view", "broadcasts.manage", "broadcasts.control",
		"sources.view", "sources.manage", "destinations.view", "destinations.manage",
		"media.view", "media.manage", "overlays.view", "overlays.manage",
		"schedules.manage", "analytics.view", "api_tokens.manage", "notifications.manage", "team.manage",
	}},
	{RoleTeamOperator, "Team member: runs and edits the account's broadcasts", []string{
		"broadcasts.view", "broadcasts.manage", "broadcasts.control",
		"sources.view", "sources.manage", "destinations.view",
		"media.view", "media.manage", "overlays.view", "overlays.manage",
		"schedules.manage", "analytics.view", "api_tokens.manage", "notifications.manage",
	}},
	{RoleTeamViewer, "Team member: sees the account's broadcasts, changes nothing", []string{
		"broadcasts.view", "sources.view", "destinations.view", "media.view",
		"overlays.view", "analytics.view", "notifications.manage",
	}},
}

// Allows reports whether a granted permission set includes ability.
func Allows(granted []string, ability string) bool {
	for _, p := range granted {
		if p == Wildcard || p == ability {
			return true
		}
	}
	return false
}
