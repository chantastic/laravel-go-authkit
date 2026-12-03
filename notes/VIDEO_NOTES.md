# Video notes: "WorkOS AuthKit × Laravel for Go (launch day)"

Working title ideas:
- "Laravel for Go launched today. Does AuthKit work with it?"
- "AuthKit in Laravel's new Go framework: one struct literal"
- "Laravel for Rust, then Go: adding WorkOS login to both"

Hook (≤15s): *"Yesterday Laravel shipped a Rust framework. Today it shipped one for Go. Last time, AuthKit took 165 lines in Rust. Let's see if Go makes it easier."*

## Assets captured (in `notes/media/`)

| File | What it shows | Use it for |
| --- | --- | --- |
| `welcome.png` | Stock Go welcome page with our Log in / Register buttons | Cold open |
| `authkit-sign-in.png` | Hosted AuthKit sign-in (unclaimed env, "temporary environment" banner) | Show the hand-off |
| `dashboard.png` | Dashboard after a real AuthKit login: WorkOS user ID, AuthKit session ID | Payoff shot |
| `logout-homepage-error.png` | `app-homepage-url-not-found` after logout in a fresh unclaimed env | Gotcha segment |

Terminal, code, docs, landing-page, and app-flow b-roll is kept outside the repo.

## Beat sheet

1. **What shipped** (30s)
   - Laravel for Go: built on `net/http` with a goroutine per request. Routing, validation, models, queues, workflows, and Inertia + React.
   - "Why Laravel Go alongside Laravel Rust?": close to Rust's speed, faster compiles.
   - `laravel new --help`: `--go` sits next to `--rust`, and `--workos` is still under *PHP options*.

2. **Scaffold** (40s)
   - `laravel new authkit-demo --go`: 23 s cold, including `npm install` and compiling a 50 MB binary.
   - The default DB is Postgres, so the stock tests fail without a server. Swap `postgres.Driver` for `sqlite.Driver`, run `go mod tidy`, and change `DATABASE_URL`. It's pure Go, so no cgo.
   - Agent tip: `AGENTS.md` says *"Never guess Laravel for Go APIs"*, and `docs-path.sh` points at the docs bundled in the module for the version you installed.

3. **The key discovery: `social.OAuth2`** (60s)
   - Social login (Google, GitHub, Microsoft) plus "Adding providers": register any OAuth 2.0 provider by name.
   - The whole AuthKit provider:
     ```go
     social.OAuth2{
         AuthorizeURL: a.APIURL + "/user_management/authorize?provider=authkit",
         TokenURL:     a.APIURL + "/user_management/authenticate",
         ClientID:     a.ClientID,
         ClientSecret: a.APIKey,
         RedirectURI:  a.RedirectURL,
         User:         a.User,
     }
     ```
   - Registered in `bootstrap/app.go` with `app.SocialProvider(workos.Provider, …)`.
   - `User` decodes `sub` from the access token and fetches `GET /user_management/users/{id}`. AuthKit returns no `id_token`, so the one-line `social.UserInfo` doesn't work (friction #6).

4. **Same `.env` as the PHP starter kit** (20s)
   - `WORKOS_CLIENT_ID`, `WORKOS_API_KEY`, and `WORKOS_REDIRECT_URL="${APP_URL}/authenticate"` go straight into `ClientSecret` and `RedirectURI`.
   - Contrast with Rust, which needed a 20-line config override for the same thing.

5. **Routes + handlers** (45s), in `routes/web.go`
   - Guest group (`RedirectIfAuthenticated` + throttle): `/login` named `login`, so `auth.Authenticate` sends guests straight to AuthKit. `/register` is one line with `screen_hint=sign-up`. `/authenticate` is the callback.
   - Callback: find by WorkOS ID, else link by **verified** email, else create. Store the tokens under the PHP kit's session keys.
   - Logout: `auth.Logout`, then `inertia.Location(<AuthKit logout URL>)` so AuthKit ends its session too.

6. **Parity with PHP's `ValidateSessionWithWorkOS`** (30s)
   - The middleware checks the access token's `exp` against `date.Now`. When it has expired, it refreshes. When the refresh fails, it logs out.
   - Verified for real: after ~5 min, a reload refreshed (new `jti`, same `sid`, +289 ms). After `POST /user_management/sessions/revoke`, the next refresh failed with `invalid_grant` and the user was logged out.

7. **Tests** (30s)
   - `client.FakeSocial(workos.Provider, profile)` with a fake token, `httpclienttest` for the refresh endpoint, and `client.Travel(10 * time.Minute)` instead of waiting.
   - 16 AuthKit tests + 2 stock = 18 green in ~0.5 s, with no network.
   - Contrast with Rust: Go's fake profile carries tokens, so the refresh tests go through the real callback.

8. **Real AuthKit with zero signup** (60s)
   - `npx workos profile provision` produces creds in about 2 s.
   - Redirect URI: `POST /user_management/redirect_uris` with the env API key.
   - Demo: welcome → Log in → hosted AuthKit → dashboard with real `user_…` and `session_…` IDs. Then Register → AuthKit opens on Sign up.

9. **What that one provider buys you** (45s). This is the part most interesting to Laravel developers:
   - Laravel for Go's built-in social login has Google, GitHub, and Microsoft, plus your own password tables. AuthKit puts all of the below behind the same `social.OAuth2` provider. Each one is a dashboard toggle that shows up on the hosted page, with no new routes or handlers.
   - **Sign-in methods:** email + password (on by default, breached passwords rejected, email verification always on), Magic Auth (6-digit email code), passkeys (hosted UI only), and social login: Google, Microsoft, GitHub, Apple, GitLab, LinkedIn, Slack, plus Salesforce, Vercel, Intuit, and Xero.
   - **On top of any method:** MFA with an authenticator app (TOTP; a passkey also satisfies it).
   - **Enterprise:** SAML/OIDC SSO routed by email domain, Directory Sync (SCIM), organizations, and RBAC.
   - **Ops:** Radar bot and brute-force protection, user impersonation from the dashboard, and CLI device-flow auth.
   - The cost: free up to 1M MAU (the PHP starter-kit docs also say this).
   - Be honest on camera: only email + password was exercised for real. The unclaimed env's sign-in page *showed* Google, Microsoft, GitHub, and Apple buttons. Google and GitHub have WorkOS default credentials in staging, so they work before you create an OAuth app. Production needs your own.
   - Docs: https://workos.com/docs/authkit/hosted-ui, plus `/email-password`, `/magic-auth`, `/passkeys`, `/social-login`, `/mfa`, `/sso`, `/radar`, `/impersonation`, and `/cli-auth` under https://workos.com/docs/authkit/

10. **Gotchas segment** (60s). This is the new-information part:
   - Logout in a fresh unclaimed env → `app-homepage-url-not-found` (same as Rust).
   - **The fix I missed last time:** `workos api /user_management/app_homepage_url -X PUT -d '{"url":"http://localhost:8000"}'` works with the API key, and logout lands back on the app. `workos install` does this for you, but `profile provision` doesn't, `config homepage-url set` refuses the key, and `workos api ls homepage` can't find the endpoint.
   - `return_to` is still ignored.
   - `@example.com` belongs to the seeded Test Organization's SSO, so use another domain for demo users.

11. **Outro**
    - Repo link. Rust vs Go scorecard: same extension point, fewer lines of glue, zero compile errors. "Laravel team: `--workos` for `--go`?"

## Numbers worth saying on camera
- Laravel CLI 0.4.0, `go.laravel.com` v0.1.1, Go 1.27.4
- `laravel new … --go`: 23 s cold, 8 s warm. The app binary is 50 MB.
- Integration: 435 lines of Go (AuthKit provider and session 206, handlers 96, find/link/create action 75, middleware 40, migration 18), plus a 78-line dashboard page
- Tests: 268 lines, 16 AuthKit + 2 stock = 18 green in ~0.5 s
- First build: 0 compile errors and 0 vet warnings. First test run: 1 failure (my own assertion on query-parameter order). CI caught one unformatted line in the tests.
- Unclaimed env provisioning: ~2 s. Access token lifetime: 300 s. A real refresh added ~289 ms to that request.
