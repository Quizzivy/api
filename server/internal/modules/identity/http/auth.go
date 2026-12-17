package http

import (
	"context"
	"errors"
	"fmt"
	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/identity/application/command"
	"quizzivy/internal/modules/identity/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/platform/ratelimit"
	"quizzivy/internal/shared/access"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"
)

// Login implements POST /auth/login (§5.1).
func (h Identity) Login(ctx context.Context, request openapi.LoginRequestObject) (openapi.LoginResponseObject, error) {
	if h.app == nil {
		return nil, httpx.ErrNotImplemented
	}
	if request.Body == nil {
		return openapi.Login401JSONResponse(invalidCredentials(ctx)), nil
	}

	meta := httpx.RequestMetaFromContext(ctx)
	session, err := h.app.Commands.Login.Handle(ctx, command.Login{Email: string(request.Body.Email),
		Password:  request.Body.Password,
		Audience:  audienceFromContext(ctx),
		UserAgent: meta.UserAgent,
		IP:        meta.IP,
		GeoLabel:  GeoLabelFromContext(ctx),
		Attempts:  loginAttempts(ctx, meta.IP),
	})
	if err != nil {
		return h.loginRefused(ctx, err)
	}

	return openapi.Login200JSONResponse{
		Body: openapi.AuthSuccess{
			AccessToken: session.AccessToken,
			ExpiresIn:   session.ExpiresIn,
			User:        h.currentUser(ctx, session.User, session.Permissions),
		},
		Headers: openapi.Login200ResponseHeaders{
			SetCookie: httpapi.Ptr(refreshCookie(audienceFromContext(ctx), session.RefreshToken, h.refreshTTL, h.cookieSecure).String()),
		},
	}, nil
}

// loginRefused answers a sign-in that failed with err: the refusal it names,
// or err itself when it is a fault.
func (h Identity) loginRefused(ctx context.Context, err error) (openapi.LoginResponseObject, error) {
	if errors.Is(err, domain.ErrInvalidCredentials) {
		return openapi.Login401JSONResponse(invalidCredentials(ctx)), nil
	}
	if throttled, ok := errors.AsType[*domain.SignInThrottledError](err); ok {
		return loginThrottled(ctx, throttled.RetryAfter), nil
	}
	if errors.Is(err, domain.ErrPasswordSignInDisabled) {
		return openapi.Login403JSONResponse(passwordSignInOff(ctx)), nil
	}
	if errors.Is(err, domain.ErrWrongHost) {
		return openapi.Login403JSONResponse(h.wrongHost(ctx)), nil
	}
	return nil, err
}

// loginAttempts hands the sign-in the budget of failed sign-ins the rate
// limiter recorded for the request (router.RateLimits, perEmail), and none
// when it recorded none.
func loginAttempts(ctx context.Context, ip string) command.Attempts {
	budget, ok := ratelimit.FailureBudgetFrom(ctx, loginFailureBucket)
	if !ok {
		return command.Attempts{}
	}
	attempts := command.Attempts{Account: budget, Network: ratelimit.Network(ip)}
	if atAddress := budget.AtAddress(); atAddress.Valid() {
		attempts.AtAddress = atAddress
	}
	return attempts
}

// loginFailureBucket is the name of login's bucket of failed sign-ins, in the
// router's registry and in the contract's x-rate-limit block.
const loginFailureBucket = "perEmail"

// loginThrottled is the 429 of a sign-in whose budget of failed attempts is
// spent: the answer and Retry-After the rate limiter gives, and on the request
// log line the bucket that refused it.
func loginThrottled(ctx context.Context, retry time.Duration) openapi.Login429JSONResponse {
	seconds := int(retry.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	httpx.AddLogFields(ctx, "limited_by", loginFailureBucket)
	if budget, ok := ratelimit.FailureBudgetFrom(ctx, loginFailureBucket); ok {
		httpx.AddLogFields(ctx, "limit_key", httpx.KeyDigest(budget.Key()))
	}
	return openapi.Login429JSONResponse{TooManyRequestsJSONResponse: openapi.TooManyRequestsJSONResponse{
		Body:    httpapi.Error(ctx, openapi.RATELIMITED, httpx.Text(ctx, "Bạn thao tác quá nhanh. Vui lòng thử lại sau.", "You are going too fast. Please try again later.")),
		Headers: openapi.TooManyRequestsResponseHeaders{RetryAfter: seconds},
	}}
}

func (h Identity) wrongHost(ctx context.Context) openapi.ErrorResponse {
	other := audienceFromContext(ctx).Other()
	host := hostName(h.hosts.URL(other))
	if other == access.AudienceStudent {
		return httpapi.Error(ctx, openapi.FORBIDDEN, fmt.Sprintf(httpx.Text(ctx,
			"Đây là tài khoản học viên. Hãy đăng nhập tại %s.",
			"This is a student account. Sign in at %s."), host))
	}
	return httpapi.Error(ctx, openapi.FORBIDDEN, fmt.Sprintf(httpx.Text(ctx,
		"Tài khoản này dành cho giáo viên và quản trị viên. Hãy đăng nhập tại %s.",
		"This account is for teachers and admins. Sign in at %s."), host))
}

func hostName(origin string) string {
	if _, host, found := strings.Cut(origin, "://"); found {
		return host
	}
	return origin
}

func invalidCredentials(ctx context.Context) openapi.ErrorResponse {
	return openapi.ErrorResponse{
		Error: struct {
			Code      openapi.ErrorCode       `json:"code"`
			Details   *map[string]interface{} `json:"details,omitempty"`
			Message   string                  `json:"message"`
			RequestId openapi.Uuid            `json:"requestId"`
		}{
			Code:      openapi.INVALIDCREDENTIALS,
			Message:   httpx.Text(ctx, "Email hoặc mật khẩu không đúng.", "The email or password is incorrect."),
			RequestId: httpapi.ParseUUID(httpx.RequestIDFromContext(ctx)),
		},
	}
}

// RefreshSession implements POST /auth/refresh (§5.2).
func (h Identity) RefreshSession(ctx context.Context, _ openapi.RefreshSessionRequestObject) (openapi.RefreshSessionResponseObject, error) {
	if h.app == nil {
		return nil, httpx.ErrNotImplemented
	}

	meta := httpx.RequestMetaFromContext(ctx)
	res, err := h.app.Commands.Refresh.Handle(ctx, command.Refresh{Token: refreshTokenFromContext(ctx),
		Audience:  audienceFromContext(ctx),
		UserAgent: meta.UserAgent,
		IP:        meta.IP,
		GeoLabel:  GeoLabelFromContext(ctx),
	})
	switch {
	case errors.Is(err, domain.ErrRefreshReused):
		return openapi.RefreshSession401JSONResponse(httpapi.Error(ctx, openapi.REFRESHTOKENREUSED,
			httpx.Text(ctx, "Phiên đăng nhập này đã được sử dụng ở nơi khác. Vì lý do an toàn, vui lòng đăng nhập lại.",
				"This session was used somewhere else. For your safety, please sign in again."))), nil
	case errors.Is(err, domain.ErrRefreshRejected):
		return openapi.RefreshSession401JSONResponse(httpapi.Error(ctx, openapi.REFRESHTOKENINVALID,
			httpx.Text(ctx, "Phiên đăng nhập đã hết hạn. Vui lòng đăng nhập lại.",
				"Your session has expired. Please sign in again."))), nil
	case err != nil:
		return nil, err
	}

	var body openapi.RefreshSession200JSONResponse
	body.Body.AccessToken = res.AccessToken
	body.Body.ExpiresIn = res.ExpiresIn
	body.Headers.SetCookie = httpapi.Ptr(refreshCookie(audienceFromContext(ctx), res.RefreshToken, h.refreshTTL, h.cookieSecure).String())
	return body, nil
}

// Logout implements POST /auth/logout (§5.4): it ends the session of the host
// the request came from and clears that host's cookie, and the docs cookie
// except at the student host. When the revoke fails the answer is the
// router's 500 and still clears them.
func (h Identity) Logout(ctx context.Context, _ openapi.LogoutRequestObject) (openapi.LogoutResponseObject, error) {
	if h.app == nil {
		return nil, httpx.ErrNotImplemented
	}

	token := refreshTokenFromContext(ctx)
	if token == "" {
		return openapi.Logout401JSONResponse(httpapi.Error(ctx, openapi.REFRESHTOKENINVALID,
			httpx.Text(ctx, "Không có phiên đăng nhập.", "There is no sign-in session."))), nil
	}
	if _, err := h.app.Commands.Logout.Handle(ctx, command.Logout{Token: token}); err != nil {
		return failedLogout{cleared: h.signedOut(audienceFromContext(ctx)), err: err}, nil
	}

	return h.signedOut(audienceFromContext(ctx)), nil
}

func toCurrentUser(u domain.User, permissions access.Set) openapi.CurrentUser {
	providers := make([]openapi.CurrentUserLinkedProviders, 0, len(u.LinkedProviders))
	for _, p := range u.LinkedProviders {
		providers = append(providers, openapi.CurrentUserLinkedProviders(p))
	}
	keys := make([]openapi.PermissionKey, 0, permissions.Len())
	for _, k := range permissions.Keys() {
		keys = append(keys, openapi.PermissionKey(k))
	}
	workspaces := make([]openapi.Workspace, 0, 3)
	for _, w := range access.Workspaces(permissions) {
		workspaces = append(workspaces, openapi.Workspace(w))
	}
	prefs := toAPIPreferences(u.Preferences)
	role := toCurrentUserRole(u.Role)
	return openapi.CurrentUser{
		Id:                 httpapi.ParseUUID(u.ID),
		Email:              openapi_types.Email(u.Email),
		FullName:           u.FullName,
		DisplayName:        u.DisplayName,
		Phone:              u.Phone,
		Locale:             (*openapi.CurrentUserLocale)(u.Locale),
		TimeZone:           u.TimeZone,
		Preferences:        &prefs,
		Role:               &role,
		HasPassword:        u.HasPassword(),
		LinkedProviders:    providers,
		MustChangePassword: u.MustChangePassword,
		CreatedAt:          u.CreatedAt,
		PasswordChangedAt:  u.PasswordChangedAt,
		Permissions:        keys,
		Workspaces:         workspaces,
	}
}

func toCurrentUserRole(r domain.Role) openapi.CurrentUserRole {
	out := openapi.CurrentUserRole{Id: httpapi.ParseUUID(r.ID), Name: r.Name}
	if r.BuiltinKey != nil {
		out.BuiltinKey = new(openapi.BuiltinRoleKey(*r.BuiltinKey))
	}
	return out
}
