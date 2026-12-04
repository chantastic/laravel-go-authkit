<img src="assets/icon.svg" width="64" height="64" alt="">

# WorkOS AuthKit for Laravel for Go

Laravel for Go ships without login pages. This repo adds [WorkOS AuthKit](https://authkit.com) to a fresh [Laravel for Go](https://laravel.com/go) app: hosted sign-in, sign-up, SSO, passkeys, and MFA, through one `social.OAuth2` provider. It uses the same `.env` keys, routes, and session keys as Laravel's PHP WorkOS starter kit.

[![Laravel for Rust & Go Ship Without Login. Here's the Fix](https://img.youtube.com/vi/_zDYt-bOytk/maxresdefault.jpg)](https://youtu.be/_zDYt-bOytk)

▶ **[Watch: Laravel for Rust & Go Ship Without Login. Here's the Fix](https://youtu.be/_zDYt-bOytk)**

## Add AuthKit to your app

The quickest way is to give your coding agent the skill in this repo. It has every file, the WorkOS setup, the tests to write, and the gotchas we hit.

**Option 1: paste this prompt** into Claude Code, Codex, Cursor, or any agent that can fetch URLs:

```text
Add WorkOS AuthKit login to this Laravel for Go app. Follow this skill:
https://raw.githubusercontent.com/chantastic/laravel-go-authkit/main/skills/laravel-go-authkit/SKILL.md
```

**Option 2: save the skill** into your app, then ask your agent to use it:

```sh
mkdir -p .agents/skills/laravel-go-authkit && curl -fsSL \
  https://raw.githubusercontent.com/chantastic/laravel-go-authkit/main/skills/laravel-go-authkit/SKILL.md \
  -o .agents/skills/laravel-go-authkit/SKILL.md
```

Apps from `laravel new --go` keep their skills in `.agents/skills/`. For Claude Code, use `.claude/skills/` instead.

**Option 3: copy the whole skill** and paste it into your agent:

<details>
<summary><strong>SKILL.md</strong> (click to expand, then use the copy button)</summary>

````markdown
---
name: laravel-go-authkit
description: Add WorkOS AuthKit login (hosted sign-in, sign-up, SSO, passkeys, MFA) to a Laravel for Go app as a custom social login provider, with session refresh and logout. Use when someone asks to add auth, login, sign-up, SSO, or WorkOS to a Laravel for Go (`go.laravel.com`) app.
---

# WorkOS AuthKit for Laravel for Go

Laravel for Go ships sessions, guards, and social login, but new apps leave the login, registration, and logout pages up to you. This skill hands those pages to WorkOS AuthKit by registering it with Laravel's social login as a `social.OAuth2` provider. The framework keeps doing OAuth state, PKCE, the code exchange, and test fakes.

It mirrors Laravel's PHP WorkOS starter kit: same `.env` keys (`WORKOS_CLIENT_ID`, `WORKOS_API_KEY`, `WORKOS_REDIRECT_URL`), same routes (`/login`, `/authenticate`, `/logout`), same session keys, and a port of `ValidateSessionWithWorkOS`.

Reference implementation: https://github.com/chantastic/laravel-go-authkit (built against `go.laravel.com` v0.1.1, Go 1.27). The code below is copied from it. The module is named `app`; change the `app/...` imports if yours differs.

## Before you start

- This is for a Laravel for Go app created with `laravel new <name> --go`. Check `go.mod` for `go.laravel.com`.
- The framework is new and its APIs may change. Check the installed version's docs for authentication and social login before writing code (in apps from `laravel new --go`, the `writing-laravel-go-apps` skill tells you where they are). If a type or function below doesn't exist in the installed version, follow the docs and keep the same design.
- Match the app's existing patterns. If the app already has a `users` table with other columns, or handlers named differently, adapt instead of overwriting.
- Never print, log, or commit `WORKOS_API_KEY` or `APP_KEY`. `.env` stays gitignored.

## How it works

1. `GET /login` redirects to AuthKit's hosted sign-in (`/user_management/authorize?provider=authkit`). `GET /register` does the same with `screen_hint=sign-up`.
2. AuthKit redirects back to `GET /authenticate` with a code. Laravel's generic OAuth client exchanges it at `/user_management/authenticate`. The WorkOS API key is the OAuth client secret.
3. The provider reads the user ID (`sub`) and session ID (`sid`) from the access token, then fetches the user from `/user_management/users/{id}`. The token response does include the user, but `social.OAuth2.User` only receives the token.
4. The callback finds the user by WorkOS ID, links an existing account only by a **verified** email, or creates one. It logs them in and stores the AuthKit access and refresh tokens in the session.
5. On protected routes, `ValidateWorkOSSession` refreshes an expired access token. If the refresh fails because the session ended or was revoked in WorkOS, it logs the user out.
6. `POST /logout` logs out locally, then sends the browser to `/user_management/sessions/logout` so AuthKit ends its session too.

## 1. Get WorkOS credentials

If the user has a WorkOS account, use the environment's API key (`sk_…`) and client ID (`client_…`) from the dashboard. If not, this makes an unclaimed environment with no sign-up:

```sh
npx workos profile provision --json   # prints an API key, client ID, and AuthKit domain
```

Then register the redirect URI and the app homepage URL (where AuthKit sends people after logout). Both work with just the API key:

```sh
curl -X POST https://api.workos.com/user_management/redirect_uris \
  -H "Authorization: Bearer $WORKOS_API_KEY" -H "Content-Type: application/json" \
  -d '{"uri": "http://localhost:8000/authenticate"}'

curl -X PUT https://api.workos.com/user_management/app_homepage_url \
  -H "Authorization: Bearer $WORKOS_API_KEY" -H "Content-Type: application/json" \
  -d '{"url": "http://localhost:8000"}'
```

Use the app's real `APP_URL` instead of `http://localhost:8000` if it differs. Without the homepage URL, logout ends on WorkOS's `app-homepage-url-not-found` error page.

## 2. Environment

No new Go modules are needed. Add to `.env` and `.env.example` (values only in `.env`):

```sh
WORKOS_CLIENT_ID=
WORKOS_API_KEY=
WORKOS_REDIRECT_URL="${APP_URL}/authenticate"
# Optional: where AuthKit sends users after logout. Defaults to the homepage URL set in WorkOS.
# WORKOS_LOGOUT_REDIRECT_URL="${APP_URL}"
```

The refresh token lives in the session. New apps store sessions in the database with `SESSION_ENCRYPT=false`, so set `SESSION_ENCRYPT=true`.

## 3. The AuthKit provider

Create `support/workos/workos.go`:

```go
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
```

And `support/workos/session.go`, which keeps the AuthKit tokens under the same session keys as the PHP kit:

```go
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
```

## 4. Register it

Add the provider to the app's services in `services/services.go`, so handlers and middleware can reach it:

```go
package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/support/workos"
)

type Services struct {
	WorkOS workos.AuthKit
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{WorkOS: workos.FromEnv(env)}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
```

Register it with social login in `bootstrap/app.go`, inside `laravel.Options`, and share the signed-in user with Inertia. New apps already have the Inertia middleware and `share`; the new parts are `Register` and the `"auth"` prop:

```go
		Register: func(app *laravel.Registrar) error {
			app.SocialProvider(workos.Provider, workos.FromEnv(app.Env()).SocialProvider())

			return nil
		},
		// ...
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(auth.Session[models.User]{})

			m.Web.Append(inertia.Middleware{
				Share:     share,
				ErrorPage: "Error",
			})
		},
// ...

func share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{
		"name":   config.From(r).App.Name,
		"auth":   inertia.Props{"user": models.CurrentUser(r)},
		"status": r.Session().Get("status"),
	}, nil
}
```

## 5. Users table and model

Add `database/migrations/<date>_add_workos_to_users_table.go` and list it in `database/migrations/migrations.go`. Passwords become optional because AuthKit owns them:

```go
package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addWorkOSToUsersTable(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("password").Nullable().Change()
		table.String("provider").Nullable()
		table.String("provider_id").Nullable()
		table.Text("avatar").Nullable()

		table.Unique("provider", "provider_id")
	})
}
```

```go
	{Name: "2026_12_02_000000_add_workos_to_users_table", Run: addWorkOSToUsersTable},
```

Update `models/user.go`:

```go
package models

import (
	"context"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/auth/social"
)

type User struct {
	ID              int64            `json:"id"`
	Name            string           `json:"name"`
	Email           string           `json:"email"`
	EmailVerifiedAt *time.Time       `json:"email_verified_at"`
	Password        *string          `json:"-"`
	RememberToken   *string          `json:"-"`
	Provider        *social.Provider `json:"provider"`
	ProviderID      *string          `json:"-"`
	Avatar          *string          `json:"avatar"`
	CreatedAt       time.Time        `json:"created_at"`
	UpdatedAt       time.Time        `json:"updated_at"`
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}
```

## 6. Find, link, or create the user

`actions/users.go`:

```go
package actions

import (
	"cmp"
	"context"
	"database/sql"
	"errors"

	"go.laravel.com/auth/social"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// FindOrCreateUser finds the user by their WorkOS user ID, else links the
// account with the same verified email, else creates one. It returns no user
// when the profile has no verified email to link or create an account with.
func FindOrCreateUser(ctx context.Context, profile *social.Profile) (*models.User, error) {
	linked, err := model.Query[models.User]().
		Where("provider", "=", profile.Provider).
		Where("provider_id", "=", profile.ID).
		First(ctx)
	if err == nil {
		return &linked, model.Update(ctx, &linked, db.Values{"avatar": avatarOf(profile)})
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	email := profile.VerifiedEmail()
	if email == "" {
		return nil, nil
	}

	user, err := model.Query[models.User]().Where("email", "=", email).First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		now := date.Now(ctx)
		user = models.User{
			Name:            cmp.Or(profile.Name, email),
			Email:           email,
			EmailVerifiedAt: &now,
			Provider:        &profile.Provider,
			ProviderID:      &profile.ID,
			Avatar:          avatarOf(profile),
		}

		return &user, model.Create(ctx, &user)
	}
	if err != nil {
		return nil, err
	}

	// Linking an address the app never verified drops the password, so whoever
	// set it can't keep using it once the address's owner signs in...
	if user.EmailVerifiedAt == nil {
		values := db.Values{"password": nil, "email_verified_at": date.Now(ctx)}
		if err := model.Update(ctx, &user, values); err != nil {
			return nil, err
		}
	}

	values := db.Values{"provider": profile.Provider, "provider_id": profile.ID, "avatar": avatarOf(profile)}

	return &user, model.Update(ctx, &user, values)
}

func avatarOf(profile *social.Profile) *string {
	if profile.Avatar == "" {
		return nil
	}

	return &profile.Avatar
}
```

## 7. Handlers

`handlers/sessions/sessions.go` holds login, the callback, and logout. It assumes a route named `dashboard`; swap in the app's own.

```go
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
```

`handlers/registrations/registrations.go` opens AuthKit on its sign-up screen:

```go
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
```

## 8. Session middleware

`middleware/workos.go`, a port of PHP's `ValidateSessionWithWorkOS`:

```go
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
```

## 9. Routes

In `routes/web.go`. The `login` route name is where `auth.Authenticate` sends guests.

```go
package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	laravelmiddleware "go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/dashboard"
	"app/handlers/registrations"
	"app/handlers/sessions"
	"app/handlers/welcome"
	"app/middleware"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)

	route.Middleware(auth.RedirectIfAuthenticated{}, laravelmiddleware.ThrottlePerMinute(20).WithBucket("authkit")).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Get("/register", registrations.Create).Name("register")
		route.Get("/authenticate", sessions.Store)
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/dashboard", dashboard.Show).Name("dashboard").Middleware(middleware.ValidateWorkOSSession{})
		route.Post("/logout", sessions.Destroy).Name("logout")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
```

Put `middleware.ValidateWorkOSSession{}` on every route that needs a signed-in user.

## 10. Frontend (Inertia)

- Link to `/login` and `/register` with Inertia `<Link>` or plain anchors. Social login answers Inertia requests with an external redirect, so the browser goes to AuthKit.
- Logout has to be a POST: `<Link href="/logout" method="post" as="button">Log out</Link>`.
- The signed-in user is in the shared `auth.user` prop (step 4).

## 11. Tests

Set fake WorkOS env values in `tests/tests.go` (`WORKOS_API_URL=https://api.workos.com`, `WORKOS_CLIENT_ID`, `WORKOS_API_KEY`, `WORKOS_REDIRECT_URL`, and `WORKOS_LOGOUT_REDIRECT_URL=""`), then write feature tests with `FakeSocial`, `httpclienttest`, and `Travel`. Cover:

- Guests hitting a protected page are sent to `/login`, which redirects to the `workos` provider. `/register` adds `screen_hint=sign-up`.
- `/authenticate` creates a user, logs them in, and stores the AuthKit tokens.
- Returning users are found by WorkOS ID. A verified email links an existing account; an **unverified** email can't take it over.
- Cancelling at AuthKit returns home as a guest.
- Logout redirects to `…/user_management/sessions/logout?session_id=…`.
- A live access token makes no HTTP calls. An expired one is refreshed. A failed refresh logs the user out.
- The provider's `User` maps a WorkOS user onto the profile and rejects unreadable tokens. Social login's own code exchange can't be faked with `httpclienttest`, so test `User` directly.

The full test file: https://github.com/chantastic/laravel-go-authkit/blob/main/tests/feature/authkit_test.go

## 12. Verify

```sh
gofmt -l . && go vet ./... && go test ./...
laravel migrate
laravel dev
```

Open the app, click Log in, sign in on AuthKit, and confirm you land on the dashboard. Then log out and confirm you land back on the app.

## Gotchas

- **Logout ends on `app-homepage-url-not-found`:** the environment has no app homepage URL. Set it (step 1). `return_to` is silently ignored unless that URL is allowed in WorkOS.
- **`@example.com` emails go to "Sign in to WorkOS":** unclaimed environments seed a test organization that owns `example.com` with a test SSO connection. Use another domain for demo accounts.
- **`redirect_uri` errors at AuthKit:** the redirect URI must match `WORKOS_REDIRECT_URL` exactly, including port and path.
- **`workos config …` CLI commands fail with an API key:** they need a dashboard login. Use the API calls in step 1 instead.
- **Stock tests fail without Postgres:** new `--go` apps default to PostgreSQL. Switch to SQLite (the docs cover it) if there's no database server.
- **Access tokens last about 5 minutes,** so refreshes happen often. That's expected.
````

</details>

No WorkOS account? You don't need one to try it. `npx workos profile provision` creates a temporary environment in a few seconds, and AuthKit is free for your first million monthly active users.

## How it works

AuthKit plugs into Laravel's built-in social login as a `social.OAuth2` provider. The framework handles OAuth state, PKCE, the code exchange, and test fakes. The provider supplies two URLs and fetches the user.

```mermaid
sequenceDiagram
    participant B as Browser
    participant A as Laravel for Go app
    participant W as WorkOS AuthKit
    B->>A: GET /login
    A-->>B: redirect to AuthKit (state + PKCE)
    B->>W: sign in (password, SSO, passkey…)
    W-->>B: redirect to /authenticate?code=…
    B->>A: GET /authenticate
    A->>W: exchange code (API key as client secret)
    A->>W: GET /user_management/users/{id}
    A-->>B: logged in, redirect to /dashboard
    Note over A,W: Each protected request: refresh an expired token,<br/>or log out if the AuthKit session was revoked
```

| Route | What it does |
| --- | --- |
| `GET /login` | Redirects to AuthKit (also where `auth.Authenticate` sends guests) |
| `GET /register` | Redirects to AuthKit's sign-up screen (`screen_hint=sign-up`) |
| `GET /authenticate` | AuthKit callback: finds, links, or creates the user and logs them in |
| `GET /dashboard` | Protected. `ValidateWorkOSSession` refreshes the AuthKit session or logs out |
| `POST /logout` | Logs out locally, then ends the AuthKit session |

## What AuthKit adds

Laravel for Go's built-in social login covers Google, GitHub, and Microsoft. Through this one `social.OAuth2` provider, AuthKit's hosted page adds the methods below. Each is enabled in the WorkOS dashboard and needs no app changes.

| | |
| --- | --- |
| Sign in | Email + password (with breached-password checks and email verification), Magic Auth email codes, passkeys |
| Social | Google, Microsoft, GitHub, Apple, GitLab, LinkedIn, Slack, Salesforce, Vercel, Intuit, Xero |
| Security | MFA (authenticator app), Radar bot and brute-force protection, user impersonation |
| Enterprise | SAML/OIDC SSO routed by email domain, Directory Sync (SCIM), organizations, RBAC |

This repo tested email + password end to end. A fresh unclaimed environment shows Google, Microsoft, GitHub, and Apple buttons out of the box. See the [AuthKit docs](https://workos.com/docs/authkit) for each method's setup.

## Run this demo

Needs Go 1.27+, Node.js, and the [Laravel CLI](https://laravel.com/go/docs/installation#installing-the-laravel-cli).

```sh
git clone https://github.com/chantastic/laravel-go-authkit && cd laravel-go-authkit
npm install
cp .env.example .env
laravel key:generate    # sets APP_KEY
npx workos profile provision --json   # or use keys from your WorkOS dashboard
# put WORKOS_CLIENT_ID and WORKOS_API_KEY in .env
laravel migrate         # SQLite, no server needed
laravel dev
```

Then tell WorkOS where your app lives. Both calls work with just the API key (`export WORKOS_API_KEY=…` first):

```sh
curl -X POST https://api.workos.com/user_management/redirect_uris \
  -H "Authorization: Bearer $WORKOS_API_KEY" -H "Content-Type: application/json" \
  -d '{"uri": "http://localhost:8000/authenticate"}'

curl -X PUT https://api.workos.com/user_management/app_homepage_url \
  -H "Authorization: Bearer $WORKOS_API_KEY" -H "Content-Type: application/json" \
  -d '{"url": "http://localhost:8000"}'
```

Open http://localhost:8000 and click **Log in**. Run the tests with `go test ./...` (18 tests, no network).

## Where things are

- [`support/workos/workos.go`](support/workos/workos.go): the AuthKit provider, user fetch, token refresh, and logout URL
- [`support/workos/session.go`](support/workos/session.go): the AuthKit tokens kept in the Laravel session
- [`bootstrap/app.go`](bootstrap/app.go): registers the provider with `app.SocialProvider`
- [`handlers/sessions/`](handlers/sessions/), [`handlers/registrations/`](handlers/registrations/): login, callback, register, logout
- [`actions/users.go`](actions/users.go): find by WorkOS ID, else link by verified email, else create
- [`middleware/workos.go`](middleware/workos.go): port of PHP's `ValidateSessionWithWorkOS`
- [`tests/feature/authkit_test.go`](tests/feature/authkit_test.go): feature tests using `FakeSocial`, `httpclienttest`, and `Travel`
- [`skills/laravel-go-authkit/SKILL.md`](skills/laravel-go-authkit/SKILL.md): the agent skill above
- [`notes/FRICTION_LOG.md`](notes/FRICTION_LOG.md): everything that tripped us up, with fixes

## Gotchas

- **Logout lands on `app-homepage-url-not-found`.** Set the app homepage URL (the `PUT` above).
- **`@example.com` emails go to "Sign in to WorkOS".** Temporary environments route `example.com` to a test SSO connection. Use another domain.
- **Refresh tokens sit in the session.** Set `SESSION_ENCRYPT=true`; new apps store sessions in the database unencrypted.
- **`workos config …` commands want a dashboard login.** Use the API calls above instead.

Details in the [friction log](notes/FRICTION_LOG.md).

## Using Laravel for Rust?

Same idea, same routes, in Rust: [chantastic/laravel-rust-authkit](https://github.com/chantastic/laravel-rust-authkit).

## Links

- [Laravel for Go docs: authentication](https://laravel.com/go/docs/authentication) and [social login](https://laravel.com/go/docs/social-login)
- [Laravel's PHP starter kits with WorkOS](https://laravel.com/php/docs/starter-kits#workos)
- [AuthKit docs](https://workos.com/docs/authkit)
- [WorkOS on YouTube](https://www.youtube.com/@WorkOS)
