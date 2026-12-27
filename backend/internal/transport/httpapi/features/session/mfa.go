package session

import (
	"errors"
	"net/http"
	"time"

	sessionapp "github.com/vanquan3008/tracepilot/internal/application/session"
	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/api"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/middleware"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/openapi"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

func (handler *Handler) mfaRoutes() []api.Route {
	return []api.Route{
		{Path: "/api/v1/auth/mfa/setup", Method: http.MethodPost, Scope: auth.ScopeSession, Tags: []string{"auth"}, OperationID: "beginTwoStepSetup", SuccessStatus: http.StatusOK, RequestBody: true, Handler: handler.beginMFA, Request: openapi.TypeOf[passwordRequest](), Response: openapi.Object[mfaSetupResponse]()},
		{Path: "/api/v1/auth/mfa/enable", Method: http.MethodPost, Scope: auth.ScopeSession, Tags: []string{"auth"}, OperationID: "enableTwoStep", SuccessStatus: http.StatusOK, RequestBody: true, Handler: handler.enableMFA, Request: openapi.TypeOf[codeRequest](), Response: openapi.Object[recoveryCodesResponse]()},
		{Path: "/api/v1/auth/mfa/disable", Method: http.MethodPost, Scope: auth.ScopeSession, Tags: []string{"auth"}, OperationID: "disableTwoStep", SuccessStatus: http.StatusNoContent, RequestBody: true, Handler: handler.disableMFA, Request: openapi.TypeOf[disableMFARequest](), Response: openapi.Empty()},
	}
}

type passwordRequest struct {
	Password string `json:"password"`
}

type codeRequest struct {
	Code string `json:"code"`
}

type disableMFARequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

// mfaSetupResponse carries the secret once, for the authenticator app.
type mfaSetupResponse struct {
	Secret string `json:"secret"`
	URL    string `json:"otpauth_url"`
}

type recoveryCodesResponse struct {
	RecoveryCodes []string `json:"recovery_codes"`
}

func (handler *Handler) mfa() sessionapp.MFA {
	return sessionapp.MFA{Store: handler.backend, Keys: handler.config.MFAKeys, Issuer: "TracePilot"}
}

// confirmedUser loads the account after it proved its password again: changing how an account signs in
// must take more than a session somebody left open.
func (handler *Handler) confirmedUser(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal, password string) (auth.User, bool) {
	if !handler.allowAttempt(responseWriter, request, "password:"+principal.UserID, "too many attempts; try again later") {
		return auth.User{}, false
	}
	credentials, loadError := handler.backend.GetCredentialsByID(request.Context(), principal.UserID)
	if handler.errors.Identity(responseWriter, request, "load credentials", loadError) {
		return auth.User{}, false
	}
	if len(password) > auth.MaxPasswordLength*4 || !auth.VerifyPassword(password, credentials.PasswordHash) {
		render.WriteAPIError(responseWriter, http.StatusUnauthorized, "INVALID_CREDENTIALS", "current password is incorrect")
		return auth.User{}, false
	}
	return credentials.User, true
}

func (handler *Handler) beginMFA(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	var payload passwordRequest
	if !api.DecodeBody(responseWriter, request, &payload) {
		return
	}
	user, ok := handler.confirmedUser(responseWriter, request, principal, payload.Password)
	if !ok {
		return
	}
	secret, link, beginError := handler.mfa().Begin(request.Context(), user)
	if !handler.writeMFAError(responseWriter, request, "begin two-step setup", beginError) {
		render.WriteJSON(responseWriter, http.StatusOK, mfaSetupResponse{Secret: secret, URL: link})
	}
}

func (handler *Handler) enableMFA(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	var payload codeRequest
	if !api.DecodeBody(responseWriter, request, &payload) || !handler.allowAttempt(responseWriter, request, "mfa:"+principal.UserID, "too many attempts; try again later") {
		return
	}
	user, userError := handler.backend.GetUser(request.Context(), principal.UserID)
	if handler.errors.Identity(responseWriter, request, "get user", userError) {
		return
	}
	codes, enableError := handler.mfa().Confirm(request.Context(), user, payload.Code, principal.Actor())
	if !handler.writeMFAError(responseWriter, request, "enable two-step sign-in", enableError) {
		render.WriteJSON(responseWriter, http.StatusOK, recoveryCodesResponse{RecoveryCodes: codes})
	}
}

func (handler *Handler) disableMFA(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	var payload disableMFARequest
	if !api.DecodeBody(responseWriter, request, &payload) {
		return
	}
	user, ok := handler.confirmedUser(responseWriter, request, principal, payload.Password)
	if !ok {
		return
	}
	if auth.MFASetupRequired(handler.config.RequireMFA, auth.User{PlatformAdmin: user.PlatformAdmin}) {
		render.WriteAPIError(responseWriter, http.StatusConflict, "MFA_REQUIRED_BY_POLICY", "this server requires two-step sign-in for your account")
		return
	}
	if !handler.writeMFAError(responseWriter, request, "disable two-step sign-in", handler.mfa().Disable(request.Context(), user, payload.Code, principal.Actor())) {
		responseWriter.WriteHeader(http.StatusNoContent)
	}
}

// writeMFAError answers a second-factor failure and reports whether it did.
func (handler *Handler) writeMFAError(responseWriter http.ResponseWriter, request *http.Request, operation string, mfaError error) bool {
	var locked *auth.MFALockedError
	switch {
	case mfaError == nil:
		return false
	case errors.As(mfaError, &locked):
		responseWriter.Header().Set("Retry-After", middleware.RetryAfterSeconds(time.Until(locked.Until)))
		render.WriteAPIError(responseWriter, http.StatusTooManyRequests, "MFA_LOCKED", "too many wrong codes; try again in a few minutes")
	case errors.Is(mfaError, auth.ErrMFASetupExpired):
		render.WriteAPIError(responseWriter, http.StatusConflict, "MFA_SETUP_EXPIRED", auth.ErrMFASetupExpired.Error())
	case errors.Is(mfaError, auth.ErrMFASecretUnusable):
		// The signing secret changed without the previous one configured, so no code can be checked.
		handler.logger.ErrorContext(request.Context(), operation, "error", mfaError)
		render.WriteAPIError(responseWriter, http.StatusConflict, "MFA_RESET_REQUIRED", "two-step sign-in for this account must be reset by an administrator; a recovery code still works")
	case errors.Is(mfaError, auth.ErrInvalidMFACode):
		render.WriteAPIError(responseWriter, http.StatusUnauthorized, "INVALID_MFA_CODE", auth.ErrInvalidMFACode.Error())
	case errors.Is(mfaError, auth.ErrMFARequired):
		render.WriteAPIError(responseWriter, http.StatusUnauthorized, "MFA_REQUIRED", auth.ErrMFARequired.Error())
	case errors.Is(mfaError, auth.ErrMFAAlreadyEnabled):
		render.WriteAPIError(responseWriter, http.StatusConflict, "MFA_ALREADY_ENABLED", auth.ErrMFAAlreadyEnabled.Error())
	case errors.Is(mfaError, auth.ErrMFANotEnabled):
		render.WriteAPIError(responseWriter, http.StatusConflict, "MFA_NOT_ENABLED", "start the setup first")
	default:
		handler.errors.Internal(responseWriter, request, operation, mfaError)
	}
	return true
}
