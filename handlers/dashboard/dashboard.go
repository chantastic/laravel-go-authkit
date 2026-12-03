package dashboard

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/support/workos"
)

func Show(r *web.Request) *web.Response {
	session, _ := workos.SessionOf(r)
	claims := session.Claims()

	return inertia.Render("Dashboard", inertia.Props{
		"workos": inertia.Props{
			"userId":         claims.UserID,
			"sessionId":      claims.SessionID,
			"organizationId": claims.OrganizationID,
		},
	})
}
