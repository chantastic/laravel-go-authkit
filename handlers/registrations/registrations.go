package registrations

import (
	"net/url"

	"go.laravel.com/auth/social"
	"go.laravel.com/web"

	"app/support/workos"
)

func Create(r *web.Request) *web.Response {
	return social.RedirectWith(r, workos.Provider, social.Options{
		Params: url.Values{"screen_hint": {"sign-up"}},
	})
}
