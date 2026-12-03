<img src="assets/icon.svg" width="64" height="64" alt="">

# laravel-go-authkit

[WorkOS AuthKit](https://authkit.com) in a [Laravel for Go](https://laravel.com/go) app (`go.laravel.com` v0.1.1), built on launch day.

AuthKit plugs into Laravel's social login as a custom `social.OAuth2` provider, so the framework handles OAuth state, PKCE, the code exchange, and test fakes. It uses the same `.env` keys and routes as Laravel's PHP WorkOS starter kit. This is the Go sibling of [laravel-rust-authkit](https://github.com/chantastic/laravel-rust-authkit).

| Route | What it does |
| --- | --- |
| `GET /login` | Redirects to AuthKit (also where `auth.Authenticate` sends guests) |
| `GET /register` | Redirects to AuthKit's sign-up screen (`screen_hint=sign-up`) |
| `GET /authenticate` | AuthKit callback: finds, links, or creates the user and logs them in |
| `GET /dashboard` | Protected. `ValidateWorkOSSession` refreshes the AuthKit session or logs out |
| `POST /logout` | Logs out locally, then ends the AuthKit session |

## Setup

Needs Go 1.27+, Node.js, and the [Laravel CLI](https://laravel.com/go/docs/installation#installing-the-laravel-cli).

```sh
npm install
cp .env.example .env
laravel key:generate    # sets APP_KEY
# then set WORKOS_CLIENT_ID and WORKOS_API_KEY in .env
laravel migrate         # SQLite, no server needed
laravel dev
```

No WorkOS account? `npx workos profile provision --json` creates an unclaimed environment and prints its API key and client ID. Then set the redirect URI and the app homepage URL (AuthKit sends users there after logout) with the environment's API key:

```sh
curl -X POST https://api.workos.com/user_management/redirect_uris \
  -H "Authorization: Bearer $WORKOS_API_KEY" -H "Content-Type: application/json" \
  -d '{"uri":"http://localhost:8000/authenticate"}'

npx workos api /user_management/app_homepage_url -X PUT -d '{"url":"http://localhost:8000"}'
```

## What AuthKit adds

Laravel for Go's built-in social login covers Google, GitHub, and Microsoft. Through this one `social.OAuth2` provider, AuthKit's hosted page adds the methods below. Each is enabled in the WorkOS dashboard and needs no app changes.

| | |
| --- | --- |
| Sign in | Email + password (with breached-password checks and email verification), Magic Auth email codes, passkeys |
| Social | Google, Microsoft, GitHub, Apple, GitLab, LinkedIn, Slack, Salesforce, Vercel, Intuit, Xero |
| Security | MFA (authenticator app), Radar bot and brute-force protection, user impersonation |
| Enterprise | SAML/OIDC SSO routed by email domain, Directory Sync (SCIM), organizations, RBAC |

This repo tested email + password end to end. A fresh unclaimed environment shows Google, Microsoft, GitHub, and Apple buttons out of the box. See the [AuthKit docs](https://workos.com/docs/authkit) for each method's setup.

## Where things are

- `support/workos/workos.go`: the AuthKit provider, user fetch, token refresh, and logout URL
- `support/workos/session.go`: the AuthKit tokens kept in the Laravel session
- `bootstrap/app.go`: registers the provider with `app.SocialProvider`
- `handlers/sessions/`, `handlers/registrations/`: login, callback, register, logout
- `actions/users.go`: find by WorkOS ID, else link by verified email, else create
- `middleware/workos.go`: port of PHP's `ValidateSessionWithWorkOS`
- `tests/feature/authkit_test.go`: feature tests using `FakeSocial`, `httpclienttest`, and `Travel`
- `notes/`: [friction log](notes/FRICTION_LOG.md) and [video notes](notes/VIDEO_NOTES.md)

```sh
go test ./...
```
