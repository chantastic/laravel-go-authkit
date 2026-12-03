# Friction log: WorkOS AuthKit × Laravel for Go

Context: Laravel for Go (`go.laravel.com` v0.1.1, Laravel CLI 0.4.0, Go 1.27.4) launched 2026-12-02, the day after Laravel for Rust. I wired WorkOS AuthKit into a fresh app through the framework's `social.OAuth2` provider, then tested it against a real **unclaimed** WorkOS environment provisioned with `workos profile provision` (CLI 0.24.0). This is the sibling of the [Laravel for Rust run](https://github.com/chantastic/laravel-rust-authkit/blob/main/notes/FRICTION_LOG.md).

Bottom line: **AuthKit and Laravel for Go work together, and Go was the smoothest of the two.** Everything below was verified against the real API: login, sign-up via `screen_hint`, the callback and user fetch, token refresh after the ~5 min access-token expiry (new `jti`, same `sid`, +289 ms on that request), and logout-on-revoke after `POST /user_management/sessions/revoke` (the refresh gets `400 invalid_grant: Session has already ended.`, and the user is logged out). The code compiled and vetted clean on the first try.

The AuthKit issues are the same ones the Rust run hit, with one important correction: **the logout error in unclaimed environments has an API-key fix**, which the Rust log said didn't exist. It just isn't discoverable.

## Ranked by severity

### 1. Logout fails in a fresh unclaimed environment, and the fix can't be found (`app-homepage-url-not-found`)

- Same as Rust: `GET /user_management/sessions/logout?session_id=…` → `302 {authkit_domain}/api/logout` → `307 https://error.workos.com/user_management/app-homepage-url-not-found`. The session ends, but the user lands on an error page.
- **New in this run:** `PUT /user_management/app_homepage_url {"url": "http://localhost:8000"}` with the unclaimed environment's API key returns `200`, and logout then lands on `http://localhost:8000/`. The Rust friction log said there was no API workaround. That was wrong.
- I found the endpoint by reading the CLI binary, not the docs:
  - `workos install` already calls it, and sets the homepage URL automatically when the key belongs to an unclaimed environment.
  - `workos profile provision` doesn't, so anyone who provisions and then wires things up by hand (as this video does) hits the error.
  - `workos config homepage-url set` refuses the API key (see #2), even though the endpoint accepts it.
  - `workos api ls homepage` returns `{"data": []}`. The endpoint isn't in the CLI's API catalog, though `workos api /user_management/app_homepage_url -X PUT …` works.
- Repro: `notes/media/logout-homepage-error.png`.
- Asks, in order of impact:
  - Have `profile provision` set the homepage URL (default `http://localhost:3000`, plus a `--homepage-url` flag), just as `install` does.
  - Let `config homepage-url set` use this endpoint when only `WORKOS_API_KEY` is set.
  - Document `PUT /user_management/app_homepage_url` and add it to the `workos api ls` catalog.
  - Default the homepage URL on unclaimed environments so logout never 404s.

### 2. The CLI's `config` commands reject API keys, and the hint still contradicts the message

- Same as Rust: `workos config homepage-url set …` with `WORKOS_API_KEY` set fails with `auth_required`.
- The message changed since the Rust run. It now says *"…does not accept API keys. Run `workos auth login` to authenticate, or use `workos api` for API-key requests."* That's better: `workos api` does work (see #1).
- But `recovery.hints` still ends with *"Or set WORKOS_API_KEY before invoking the CLI."*, which is exactly what failed.
- Ask: drop that hint, or fall back to the API-key endpoints (`/user_management/redirect_uris`, `/user_management/app_homepage_url`) for unclaimed environments.

### 3. `return_to` on logout is silently ignored, before and after the homepage fix

- Before the homepage URL is set: same error page with or without `return_to=http://localhost:8000`.
- After: logout goes to the homepage URL and ignores `return_to` (I tried `return_to=http://localhost:8000/?bye`). Presumably `return_to` must be on a logout-redirect allowlist. `workos api ls logout` shows no endpoint to manage one, so it needs a dashboard login.
- Ask: say why `return_to` was ignored (error page or query param), and allow `http://localhost:*` on unclaimed or sandbox environments.

### 4. Typing an `@example.com` address in an unclaimed env lands on "Sign in to WorkOS"

- Unchanged from Rust. `ada@example.com` routes to the seeded Test Organization's SSO and ends at `signin.workos.com`, "Sign in to WorkOS", which looks like the *app* is asking for a WorkOS dashboard login.
- Workaround: create demo users on another domain with `POST /user_management/users` (`ada@lovelace.dev` here).
- Ask: label the test SSO hop, or document `example.com` as reserved for the seeded test org.

### 5. The logout error page says "Couldn't sign in"

- Unchanged from Rust. The user was signing *out*.

### 6. The code exchange isn't standard OIDC, so the user has to be fetched again

- Same as Rust. `/user_management/authenticate` accepted Laravel's generic form-encoded exchange with PKCE, `client_secret` in the body, and an empty `scope=`, unchanged.
- But the response carries `user` inline with no `id_token`, and Laravel Go's `social.OAuth2.User` only receives the `social.Token`. So the provider decodes `sub` from the access token and calls `GET /user_management/users/{id}` with the API key: one extra request per login.
- Laravel Go ships `social.UserInfo(url)` for standard OIDC userinfo endpoints. AuthKit has no userinfo endpoint for User Management tokens, so that one-liner can't be used either.
- Ask: when `scope=openid` is requested, return a standard `id_token` (or expose a userinfo endpoint). Then AuthKit is a five-line `social.OAuth2` entry with `User: social.UserInfo(…)`.

### 7. There's no first-party Go story yet

- `laravel new --help` still lists `--workos` under "PHP options" only, and `laravel new --go` has no auth scaffolding.
- The integration here is 435 lines of app code (206 of it in `support/workos/`) plus 268 lines of tests. It's very packageable, and Laravel Go has a package mechanism (`Registrar.SocialProvider`) built for this.
- Opportunity: a `go.laravel.com`-compatible WorkOS package, or a WorkOS-maintained Go starter variant. `workos install` might already handle this; I didn't run it, because it's an AI-driven installer and the point here was to test the framework's own extension point.

### 8. AuthKit tokens sit in plaintext in the database session (FYI)

- Like the PHP kit, the app keeps `workos_access_token` and `workos_refresh_token` in the session. Laravel Go's default is `SESSION_DRIVER=database` and `SESSION_ENCRYPT=false`, so the refresh token is readable in the `sessions` table.
- Not a bug, but worth a line in any AuthKit guide: set `SESSION_ENCRYPT=true` when storing refresh tokens in the session.

### 9. Unclaimed environments can't be deleted

- `workos profile provision` makes a new environment in about 2 s, so making a few while experimenting (or recording) is easy. But nothing deletes one: `workos profile remove` only drops the local profile ("does not delete or unclaim the environment in WorkOS"), `workos api ls environment` lists no delete endpoint, and the CLI doesn't say whether or when unclaimed environments expire.
- Ask: a `workos profile destroy` (or `DELETE` with the environment's own API key) for unclaimed environments, and a documented expiry policy.

## Notes for the Laravel for Go team (FYI, not AuthKit)

- **The scaffold ships no CI workflow.** `laravel new --rust` includes `.github/workflows/ci.yml`. `--go` doesn't, so I wrote one (gofmt, vet, test, plus the frontend checks).
- **Stock tests fail out of the box without Postgres.** `go test ./...` on a fresh app fails with `dial tcp 127.0.0.1:5432: connect: connection refused`. The docs explain the SQLite switch well (driver import, `go mod tidy`, `DATABASE_URL`), but PHP defaults to SQLite, and a `--database sqlite` flag for `--go` would avoid the detour.
- **`httpclienttest` can't fake the social code exchange.** `auth/social` sends the token request through its own `http.Client` rather than `httpclient`, so tests can only use `FakeSocial`, which skips state, PKCE, and the exchange entirely. The provider's `User` function (which does use `httpclient`) is fakeable and tested directly.
- **`social.OAuth2.User` gets only the `Token`,** not the raw token response, same as Rust's `Tokens`. Providers that return the profile inline (WorkOS, Slack) need an extra request.
- **Two documented ways to add a provider.** The social-login guide uses `Register: … app.SocialProvider(…)`, while the `social.OAuth2` godoc points at `laravel.Options.SocialProviders`. Both work. One canonical way in the godoc would help.
- **The Laravel CLI switches to JSON output when it detects a coding agent** (`CLAUDECODE`, `AI_AGENT`, …): `laravel new` printed `{"success":true,…}` instead of its normal output. That's sensible, but surprising when an agent drives a terminal recording for humans. Unset those variables first.
- **Tests silently depend on `.env`.** `tests/tests.go` doesn't set `DATABASE_URL`, so `RefreshDatabase` reads it from the gitignored `.env`. Tests passed locally and failed in CI (`RefreshDatabase needs a database`). Fix: pin `"DATABASE_URL": "sqlite::memory:"` in `tests/tests.go`, as the packages guide does.
- `laravel dev` prints air's `build.bin is deprecated; set build.entrypoint instead` warning on every start.
- Feature tests log a Vite "manifest can't be read" warning unless `npm run build` has run. Harmless but noisy.

## Same as or different from the Rust run

**Same:**
- The extension point: a custom social provider gets state, PKCE, session binding, the code exchange, Inertia's `409 X-Inertia-Location`, and test fakes for free.
- An extra user fetch is needed (#6), the default DB is Postgres (switched to SQLite), `--workos` is PHP-only, and the docs and agent skills are bundled with the version you installed.
- AuthKit: ~5 min access tokens, the logout error, `return_to` ignored, the `example.com` gotcha, and "Couldn't sign in".

**Better in Go:**
- `social.OAuth2` has `ClientSecret` and `RedirectURI` fields, so `WORKOS_API_KEY` and `WORKOS_REDIRECT_URL="${APP_URL}/authenticate"` map straight in. Rust needed a 20-line config-section override.
- `FakeSocial` profiles carry a `Token` with a refresh token, so the refresh and revoke tests go through the real callback. Rust's fake couldn't set tokens, so those tests seeded the session by hand.
- `client.Travel(10 * time.Minute)` plus `date.Now(ctx)` tests token expiry without sleeping, and `httpclienttest` fakes the refresh endpoint.
- Zero compile errors on the first build (Rust: one borrow-checker error). 18 tests run in ~0.5 s.
- `laravel new --go` took 23 s cold (8 s warm) vs ~40 s for Rust, and the pure-Go SQLite driver needs no cgo.

**Worse in Go:** no CI workflow in the scaffold, and the token exchange can't be faked at the HTTP layer (see the Laravel notes above).

## What worked well (good video material)

- The whole AuthKit provider is one struct literal: three URLs, the client ID, the API key, and the redirect URI. Then `app.SocialProvider("workos", …)`.
- `social.RedirectWith(r, workos.Provider, social.Options{Params: url.Values{"screen_hint": {"sign-up"}}})` is the entire `/register` route.
- Login worked against real AuthKit on the first try. Provisioning took about 2 s.
