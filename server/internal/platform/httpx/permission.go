package httpx

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"quizzivy/internal/shared/access"
)

// ErrUnknownPrincipal is what a PrincipalResolver wraps when no user has the
// id a token names.
var ErrUnknownPrincipal = errors.New("httpx: unknown principal")

// PrincipalResolver answers who a user acts as: the role's permissions, the
// session epoch a token must carry and whether the account is disabled. It
// wraps ErrUnknownPrincipal when no user has the id.
type PrincipalResolver interface {
	Resolve(ctx context.Context, userID string) (access.Principal, error)
}

// RequirePermission enforces each operation's declared permission, keyed by
// route pattern as PermissionRequirements builds them. A route with no
// requirement is open and passes untouched. Any other request needs the
// principal RequireAuth put in the context: without one, or when the user is
// unknown, disabled or the token's epoch is older than the user's, it answers
// 401 so the single-flight refresh settles the session; when the user's
// permissions do not meet the requirement it answers 403 FORBIDDEN. An account
// that must still change its temporary password gets 403
// PASSWORD_CHANGE_REQUIRED from every operation whose requirement does not
// allow a temporary password, before its permissions are weighed. A session
// of the student host gets 403 FORBIDDEN from every operation under /teacher
// and /admin, and one of the staff host from every operation under /app,
// whatever the user's permissions. A resolve
// that fails because the client cancelled the request answers
// StatusClientClosedRequest, and any other failure 500. On success the
// resolved principal joins the context. The request's log line carries the
// token's user id, whatever the answer.
func RequirePermission(requirements map[string]access.Requirement, resolver PrincipalResolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requirement, gated := requirements[r.Pattern]
			if !gated {
				next.ServeHTTP(w, r)
				return
			}
			caller, ok := PrincipalFromContext(r.Context())
			if !ok {
				writeUnauthenticated(w, r)
				return
			}
			AddLogFields(r.Context(), "user_id", caller.UserID)
			resolved, err := resolver.Resolve(r.Context(), caller.UserID)
			switch {
			case errors.Is(err, ErrUnknownPrincipal):
				writeUnauthenticated(w, r)
				return
			case ClientGone(r.Context(), err):
				WriteClientGone(w)
				return
			case err != nil:
				WriteError(w, r, http.StatusInternalServerError, CodeInternal,
					TextFor(r, "Đã xảy ra lỗi. Vui lòng thử lại.", "Something went wrong. Try again."))
				return
			case resolved.Disabled, caller.Epoch < resolved.Epoch:
				writeUnauthenticated(w, r)
				return
			case resolved.MustChangePassword && !requirement.AllowsTemporaryPassword():
				writePasswordChangeRequired(w, r)
				return
			case !audienceReaches(caller.Audience, r.URL.Path), !requirement.SatisfiedBy(resolved.Permissions):
				writeForbidden(w, r)
				return
			}
			caller.Access = resolved
			next.ServeHTTP(w, withPrincipal(r, caller))
		})
	}
}

func audienceReaches(audience access.Audience, path string) bool {
	switch audience {
	case access.AudienceStudent:
		return !strings.HasPrefix(path, teacherTree) && !strings.HasPrefix(path, adminTree)
	case access.AudienceStaff:
		return !strings.HasPrefix(path, studentTree)
	default:
		return true
	}
}

func writePasswordChangeRequired(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusForbidden, CodePasswordChange,
		TextFor(r, "Bạn cần đổi mật khẩu tạm thời trước khi tiếp tục.", "Change your temporary password before you continue."))
}

func writeForbidden(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusForbidden, CodeForbidden,
		TextFor(r, "Bạn không có quyền truy cập chức năng này.", "You do not have permission to use this feature."))
}
