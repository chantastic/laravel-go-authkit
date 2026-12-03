package middleware

import (
	"log/slog"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/services"
	"app/support/workos"
)

// ValidateWorkOSSession ports the PHP starter kit's ValidateSessionWithWorkOS:
// it refreshes an expired access token, and logs the user out once their
// AuthKit session has ended, such as when it's revoked in the WorkOS dashboard.
type ValidateWorkOSSession struct{}

func (ValidateWorkOSSession) Handle(r *web.Request, next web.Next) *web.Response {
	session, ok := workos.SessionOf(r)
	if ok && session.Claims().IsExpired(date.Now(r)) {
		refreshed, err := services.From(r).WorkOS.Refresh(r, session.RefreshToken)
		if err != nil {
			slog.InfoContext(r, "AuthKit session ended", "error", err)
		} else {
			refreshed.Store(r)
		}
		ok = err == nil
	}

	if !ok {
		if err := auth.Logout(r); err != nil {
			return web.Fail(err)
		}

		return web.Redirect("/")
	}

	return next(r)
}
