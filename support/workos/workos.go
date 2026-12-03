// Package workos signs users in with WorkOS AuthKit through Laravel's social
// login, and keeps their AuthKit session alive in the Laravel session.
package workos

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/auth/social"
	"go.laravel.com/config"
	"go.laravel.com/httpclient"
)

// Provider is the name AuthKit is registered under with social login.
const Provider social.Provider = "workos"

// AuthKit holds the same settings as Laravel's PHP WorkOS starter kit.
type AuthKit struct {
	APIURL            string
	ClientID          string
	APIKey            string
	RedirectURL       string
	LogoutRedirectURL string
}

func FromEnv(env *config.Env) AuthKit {
	return AuthKit{
		APIURL:            strings.TrimRight(env.String("WORKOS_API_URL", "https://api.workos.com"), "/"),
		ClientID:          env.String("WORKOS_CLIENT_ID", ""),
		APIKey:            env.String("WORKOS_API_KEY", ""),
		RedirectURL:       env.String("WORKOS_REDIRECT_URL", "/authenticate"),
		LogoutRedirectURL: env.String("WORKOS_LOGOUT_REDIRECT_URL", ""),
	}
}

// SocialProvider describes AuthKit to social login, which then handles the
// state, PKCE, and code exchange.
func (a AuthKit) SocialProvider() social.OAuth2 {
	return social.OAuth2{
		AuthorizeURL: a.APIURL + "/user_management/authorize?provider=authkit",
		TokenURL:     a.APIURL + "/user_management/authenticate",
		ClientID:     a.ClientID,
		ClientSecret: a.APIKey,
		RedirectURI:  a.RedirectURL,
		User:         a.User,
	}
}

// User reads the signed-in WorkOS user. The code exchange already returned the
// user, but social login only passes on the tokens, so fetch it again...
func (a AuthKit) User(ctx context.Context, token social.Token) (*social.Profile, error) {
	claims, err := ClaimsOf(token.Access)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(claims.UserID, "user_") {
		return nil, errors.New("the access token has no WorkOS user")
	}

	user, err := httpclient.Token(a.APIKey).
		AcceptJSON().
		GetJSON[workosUser](ctx, a.APIURL+"/user_management/users/"+url.PathEscape(claims.UserID))
	if err != nil {
		return nil, err
	}

	return &social.Profile{
		ID:            user.ID,
		Name:          user.name(),
		Email:         user.Email,
		EmailVerified: user.EmailVerified && user.Email != "",
		Avatar:        user.ProfilePictureURL,
		Raw: map[string]any{
			"session_id":      claims.SessionID,
			"organization_id": claims.OrganizationID,
		},
	}, nil
}

// Refresh trades the refresh token for new tokens. It fails once the AuthKit
// session has ended, such as when it's revoked in the WorkOS dashboard.
func (a AuthKit) Refresh(ctx context.Context, refreshToken string) (Session, error) {
	session, err := httpclient.Form(url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {a.ClientID},
		"client_secret": {a.APIKey},
		"refresh_token": {refreshToken},
	}).
		AcceptJSON().
		PostJSON[Session](ctx, a.APIURL+"/user_management/authenticate")
	if err != nil {
		return Session{}, fmt.Errorf("refreshing the AuthKit session: %w", err)
	}
	if session.AccessToken == "" || session.RefreshToken == "" {
		return Session{}, errors.New("refreshing the AuthKit session: WorkOS returned no tokens")
	}

	return session, nil
}

// LogoutURL is where to send the browser so AuthKit ends its session too.
// Without a logout redirect, AuthKit sends the browser to the app homepage URL
// set in the WorkOS dashboard.
func (a AuthKit) LogoutURL(sessionID string) string {
	query := url.Values{"session_id": {sessionID}}
	if a.LogoutRedirectURL != "" {
		query.Set("return_to", a.LogoutRedirectURL)
	}

	return a.APIURL + "/user_management/sessions/logout?" + query.Encode()
}

// Claims are the parts of an AuthKit access token this app reads.
type Claims struct {
	UserID         string `json:"sub"`
	SessionID      string `json:"sid"`
	OrganizationID string `json:"org_id"`
	ExpiresAt      int64  `json:"exp"`
}

// ClaimsOf reads an access token's claims. The token came from WorkOS over
// TLS in exchange for the API key, so its signature isn't checked...
func ClaimsOf(accessToken string) (Claims, error) {
	var claims Claims
	parts := strings.Split(accessToken, ".")
	if len(parts) != 3 {
		return claims, errors.New("the access token isn't a JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return claims, fmt.Errorf("the access token is unreadable: %w", err)
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return claims, fmt.Errorf("the access token is unreadable: %w", err)
	}

	return claims, nil
}

// IsExpired reports whether the token has expired at now.
func (c Claims) IsExpired(now time.Time) bool {
	return c.ExpiresAt <= now.Unix()
}

type workosUser struct {
	ID                string `json:"id"`
	Email             string `json:"email"`
	EmailVerified     bool   `json:"email_verified"`
	FirstName         string `json:"first_name"`
	LastName          string `json:"last_name"`
	ProfilePictureURL string `json:"profile_picture_url"`
}

func (u workosUser) name() string {
	return strings.TrimSpace(u.FirstName + " " + u.LastName)
}
