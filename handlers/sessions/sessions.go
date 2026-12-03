package sessions

import (
	"errors"

	"go.laravel.com/auth"
	"go.laravel.com/auth/social"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/services"
	"app/support/workos"
)

func Create(r *web.Request) *web.Response {
	return social.Redirect(r, workos.Provider)
}

func Store(r *web.Request) *web.Response {
	profile, err := social.User(r, workos.Provider)
	if errors.Is(err, social.ErrDenied) {
		return web.Redirect("/")
	}
	if err != nil {
		return web.Fail(err)
	}

	user, err := actions.FindOrCreateUser(r, profile)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		return web.Redirect("/").With("status", "We couldn't sign you in with that account.")
	}

	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}
	workos.SessionFromToken(profile.Token).Store(r)

	return auth.RedirectIntendedRoute("dashboard")
}

func Destroy(r *web.Request) *web.Response {
	session, hasSession := workos.SessionOf(r)
	sessionID := session.Claims().SessionID

	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	inertia.ClearHistory(r)

	if !hasSession || sessionID == "" {
		return web.Redirect("/")
	}

	return inertia.Location(services.From(r).WorkOS.LogoutURL(sessionID))
}
