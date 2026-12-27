package access

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/api"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

// Authenticate verifies the bearer token and scope for standalone endpoints such as /metrics.
func (guard *Guard) Authenticate(responseWriter http.ResponseWriter, request *http.Request, scope string) (auth.Principal, bool) {
	principal, _, ok := guard.authenticate(responseWriter, request, scope)
	return principal, ok
}

func (guard *Guard) authenticate(responseWriter http.ResponseWriter, request *http.Request, scope string) (auth.Principal, auth.Claims, bool) {
	// 1. Extract and verify bearer JWT
	raw := api.BearerToken(request)
	if raw == "" {
		responseWriter.Header().Set("WWW-Authenticate", "Bearer")
		render.WriteAPIError(responseWriter, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return auth.Principal{}, auth.Claims{}, false
	}
	claims, verifyError := auth.VerifyJWTWithIssuerAudienceKeys(guard.tokenSecrets, raw, auth.TokenAccess, guard.tokenIssuer, guard.tokenAudience, time.Now())
	if verifyError != nil {
		responseWriter.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		// Signal TOKEN_EXPIRED so the console refreshes silently instead of signing out.
		code := "UNAUTHORIZED"
		if errors.Is(verifyError, auth.ErrExpiredToken) {
			code = "TOKEN_EXPIRED"
		}
		render.WriteAPIError(responseWriter, http.StatusUnauthorized, code, "authentication required")
		return auth.Principal{}, auth.Claims{}, false
	}

	// 2. Load user and enforce immediate revocation
	user, userError := guard.store.GetUser(request.Context(), claims.Subject)
	if errors.Is(userError, auth.ErrUserNotFound) {
		render.WriteAPIError(responseWriter, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return auth.Principal{}, auth.Claims{}, false
	}
	if userError != nil {
		guard.errors.Internal(responseWriter, request, "load user", userError)
		return auth.Principal{}, auth.Claims{}, false
	}
	if user.DisabledAt != nil || claims.TokenVersion != user.TokenVersion() {
		render.WriteAPIError(responseWriter, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return auth.Principal{}, auth.Claims{}, false
	}

	// 3. Resolve project membership and check required scope
	principal, ok := guard.principalFor(responseWriter, request, scope, user)
	return principal, claims, ok
}

func allowedWithTemporaryPassword(path string) bool {
	return path == "/api/v1/auth/me" || path == "/api/v1/auth/password"
}

// allowedBeforeMFA lists what an account may do while policy still waits for its second factor.
func allowedBeforeMFA(path string) bool {
	return allowedWithTemporaryPassword(path) || path == "/api/v1/auth/mfa/setup" || path == "/api/v1/auth/mfa/enable"
}

func (guard *Guard) principalFor(responseWriter http.ResponseWriter, request *http.Request, scope string, user auth.User) (auth.Principal, bool) {
	// 1. Enforce temporary-password restriction across all routes
	if user.MustChangePassword && !allowedWithTemporaryPassword(request.URL.Path) {
		render.WriteAPIError(responseWriter, http.StatusForbidden, "PASSWORD_CHANGE_REQUIRED", "change your temporary password before continuing")
		return auth.Principal{}, false
	}
	if auth.MFASetupRequired(guard.requireMFA, user) && !allowedBeforeMFA(request.URL.Path) {
		render.WriteAPIError(responseWriter, http.StatusForbidden, "MFA_SETUP_REQUIRED", "turn on two-step sign-in before continuing")
		return auth.Principal{}, false
	}

	// 2. Handle session- and platform-level scopes
	principal := auth.Principal{UserID: user.ID, PlatformAdmin: user.PlatformAdmin, MustChangePassword: user.MustChangePassword, Scopes: []string{auth.ScopeSession}}
	if user.PlatformAdmin {
		principal.Scopes = append(principal.Scopes, auth.ScopePlatform)
	}
	switch scope {
	case auth.ScopeSession:
		return principal, true
	case auth.ScopePlatform:
		if !user.PlatformAdmin {
			render.WriteAPIError(responseWriter, http.StatusForbidden, "FORBIDDEN", "super administrator access is required")
			return auth.Principal{}, false
		}
		return principal, true
	}

	// 3. Resolve project and member role
	reference := request.PathValue("projectID")
	if reference == "" {
		reference = strings.TrimSpace(request.Header.Get(api.HeaderProjectID))
	}
	if reference == "" {
		render.WriteAPIError(responseWriter, http.StatusBadRequest, "PROJECT_REQUIRED", "choose a project with the "+api.HeaderProjectID+" header")
		return auth.Principal{}, false
	}
	now := time.Now()
	project, found := guard.projectFor(responseWriter, request, reference, now)
	if !found {
		return auth.Principal{}, false
	}
	role := auth.RoleOwner
	if !user.PlatformAdmin {
		if role, found = guard.roleFor(responseWriter, request, project.ID, user.ID, now); !found {
			return auth.Principal{}, false
		}
	}

	// 4. Verify project scope permission
	principal.ProjectID, principal.Role = project.ID, role
	principal.Scopes = append(principal.Scopes, auth.ScopesForRole(role)...)
	if !principal.HasScope(scope) {
		render.WriteAPIError(responseWriter, http.StatusForbidden, "FORBIDDEN", "your role in this project does not allow this action")
		return auth.Principal{}, false
	}
	return principal, true
}

func (guard *Guard) projectFor(responseWriter http.ResponseWriter, request *http.Request, reference string, now time.Time) (auth.Project, bool) {
	if project, cached := guard.projects.get(reference, now); cached {
		guard.metrics.ObserveAuthCache("project", "hit")
		return project, true
	}
	guard.metrics.ObserveAuthCache("project", "miss")
	project, projectError := guard.store.GetProject(request.Context(), reference)
	if errors.Is(projectError, auth.ErrProjectNotFound) {
		// Return 403 instead of 404 to prevent project name/ID enumeration.
		render.WriteAPIError(responseWriter, http.StatusForbidden, "FORBIDDEN", "you do not have access to this project")
		return auth.Project{}, false
	}
	if projectError != nil {
		guard.errors.Internal(responseWriter, request, "get project", projectError)
		return auth.Project{}, false
	}
	// Not under the slug: one that reads as another project's ID would answer for that project.
	guard.projects.put(project, now, reference, project.ID)
	return project, true
}

func (guard *Guard) roleFor(responseWriter http.ResponseWriter, request *http.Request, projectID, userID string, now time.Time) (string, bool) {
	key := roleCacheKey(projectID, userID)
	if role, cached := guard.roles.get(key, now); cached {
		guard.metrics.ObserveAuthCache("role", "hit")
		return role, true
	}
	guard.metrics.ObserveAuthCache("role", "miss")
	role, roleError := guard.store.MemberRole(request.Context(), projectID, userID)
	if roleError != nil {
		guard.errors.Internal(responseWriter, request, "get member role", roleError)
		return "", false
	}
	guard.roles.put(role, now, key)
	return role, true
}
