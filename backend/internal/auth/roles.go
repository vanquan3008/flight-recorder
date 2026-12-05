package auth

// Account-level scopes never granted to ingest senders.
const (
	ScopeSession  = "session"
	ScopePlatform = "platform"
)

// Project member roles (platform admins act as owners across all projects).
const (
	RoleOwner = "owner"
	RoleUser  = "user"
)

// Roles lists project roles from most to least privileged.
var Roles = []string{RoleOwner, RoleUser}

// ValidRole reports whether role is a known project member role.
func ValidRole(role string) bool {
	for _, known := range Roles {
		if role == known {
			return true
		}
	}
	return false
}

// ScopesForRole maps a project role to its allowed scopes (replay stays owner-only for SSRF safety).
func ScopesForRole(role string) []string {
	switch role {
	case RoleOwner:
		return []string{ScopeAdmin, ScopeRead, ScopeReplay, ScopeWrite}
	case RoleUser:
		return []string{ScopeRead, ScopeWrite}
	default:
		return nil
	}
}

// CanManageRole reports whether actorRole may grant, change, or remove project memberships.
func CanManageRole(actorRole, targetRole string) bool {
	return actorRole == RoleOwner && ValidRole(targetRole)
}
