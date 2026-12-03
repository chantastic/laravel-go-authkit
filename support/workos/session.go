package workos

import (
	"go.laravel.com/auth/social"
	"go.laravel.com/web"
)

// Session holds an AuthKit session's tokens, under the same session keys as
// Laravel's PHP WorkOS starter kit.
type Session struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

const (
	accessTokenKey  = "workos_access_token"
	refreshTokenKey = "workos_refresh_token"
)

// SessionFromToken is the AuthKit session that a login's token starts.
func SessionFromToken(token social.Token) Session {
	return Session{AccessToken: token.Access, RefreshToken: token.Refresh}
}

// SessionOf returns the AuthKit session kept in r's session, if any.
func SessionOf(r *web.Request) (Session, bool) {
	access, _ := r.Session().Value[string](accessTokenKey)
	refresh, _ := r.Session().Value[string](refreshTokenKey)

	return Session{AccessToken: access, RefreshToken: refresh}, access != "" && refresh != ""
}

// Store keeps the AuthKit session in r's session.
func (s Session) Store(r *web.Request) {
	r.Session().Put(accessTokenKey, s.AccessToken)
	r.Session().Put(refreshTokenKey, s.RefreshToken)
}

// Claims reads the access token's claims, or none if it's unreadable.
func (s Session) Claims() Claims {
	claims, _ := ClaimsOf(s.AccessToken)

	return claims
}
