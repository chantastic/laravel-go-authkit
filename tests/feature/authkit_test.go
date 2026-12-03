package feature_test

import (
	"encoding/base64"
	"encoding/json/v2"
	"net/http"
	"testing"
	"time"

	"go.laravel.com/auth/social"
	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/support/workos"
	"app/tests"
)

func TestGuestsAreSentToAuthKitFromTheDashboard(t *testing.T) {
	client := tests.New(t)

	client.Get("/dashboard").AssertRedirect("/login")

	client.Get("/login").
		AssertRedirectContains("https://api.workos.com/user_management/authorize?").
		AssertRedirectContains("provider=authkit").
		AssertRedirectContains("client_id=client_TEST").
		AssertRedirectContains("redirect_uri=http%3A%2F%2Flocalhost%3A8000%2Fauthenticate").
		AssertRedirectContains("code_challenge_method=S256")
}

func TestInertiaLinksLeaveTheAppForAuthKit(t *testing.T) {
	client := tests.New(t)

	client.WithHeader("X-Inertia", "true").Get("/login").
		AssertConflict().
		AssertHeaderContains("X-Inertia-Location", "https://api.workos.com/user_management/authorize?")
}

func TestRegisterOpensAuthKitOnTheSignUpScreen(t *testing.T) {
	client := tests.New(t)

	client.Get("/register").AssertRedirectContains("screen_hint=sign-up")
}

func TestPeopleSignUpThroughAuthKit(t *testing.T) {
	client := tests.New(t)
	token := accessToken(client, 5*time.Minute)

	client.FakeSocial(workos.Provider, ada(token)).Get("/authenticate").AssertRedirect("/dashboard")

	client.AssertDatabaseHas("users", db.Values{
		"email":       "ada@lovelace.dev",
		"name":        "Ada Lovelace",
		"provider":    "workos",
		"provider_id": "user_01ADA",
	})
	client.Get("/dashboard").
		AssertOK().
		AssertInertia("Dashboard").
		AssertProp("workos.userId", "user_01ADA").
		AssertProp("workos.sessionId", "session_01ADA").
		AssertSessionHas("workos_access_token", token).
		AssertSessionHas("workos_refresh_token", "refresh_01")
}

func TestReturningUsersAreFoundByTheirWorkOSID(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User, func(u *models.User) {
		u.Email = "ada@old-address.dev"
		u.Provider = new(workos.Provider)
		u.ProviderID = new("user_01ADA")
	})

	client.FakeSocial(workos.Provider, ada(accessToken(client, 5*time.Minute))).
		Get("/authenticate").
		AssertRedirect("/dashboard").
		AssertAuthenticatedAs(&user)

	client.AssertDatabaseCount("users", 1)
}

func TestVerifiedEmailsLinkExistingAccounts(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User, func(u *models.User) { u.Email = "ada@lovelace.dev" })

	client.FakeSocial(workos.Provider, ada(accessToken(client, 5*time.Minute))).
		Get("/authenticate").
		AssertAuthenticatedAs(&user)

	client.AssertDatabaseHas("users", db.Values{"id": user.ID, "provider": "workos", "provider_id": "user_01ADA"})
}

func TestUnverifiedEmailsCannotTakeOverExistingAccounts(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User, func(u *models.User) { u.Email = "ada@lovelace.dev" })
	profile := ada(accessToken(client, 5*time.Minute))
	profile.EmailVerified = false

	client.FakeSocial(workos.Provider, profile).
		Get("/authenticate").
		AssertRedirect("/").
		AssertSessionHas("status", "We couldn't sign you in with that account.").
		AssertGuest()

	client.AssertDatabaseMissing("users", db.Values{"provider_id": "user_01ADA"})
}

func TestCancellingAtAuthKitReturnsHome(t *testing.T) {
	client := tests.New(t)

	client.FakeSocialDenied(workos.Provider).Get("/authenticate").AssertRedirect("/").AssertGuest()
}

func TestLoggingOutAlsoEndsTheAuthKitSession(t *testing.T) {
	client := tests.New(t)
	signIn(client)

	client.Post("/logout", nil).
		AssertRedirect("https://api.workos.com/user_management/sessions/logout?session_id=session_01ADA").
		AssertGuest()
}

func TestLogoutCanReturnToTheApp(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"WORKOS_LOGOUT_REDIRECT_URL": "http://localhost:8000"}))
	signIn(client)

	client.Post("/logout", nil).AssertRedirectContains("return_to=http%3A%2F%2Flocalhost%3A8000")
}

func TestLiveAuthKitSessionsReachTheDashboard(t *testing.T) {
	client := tests.New(t)
	api := httpclienttest.New(client).PreventStrayRequests()
	signIn(client)

	client.Travel(4 * time.Minute).Get("/dashboard").AssertOK()

	api.AssertNothingSent()
}

func TestExpiredAccessTokensAreRefreshed(t *testing.T) {
	client := tests.New(t)
	refreshed := accessTokenAt(client.Now().Add(15*time.Minute), "session_01ADA")
	api := httpclienttest.New(client).
		Respond("api.workos.com/user_management/authenticate", httpclienttest.JSON(map[string]string{
			"access_token":  refreshed,
			"refresh_token": "refresh_02",
		})).
		PreventStrayRequests()
	signIn(client)

	client.Travel(10*time.Minute).Get("/dashboard").
		AssertOK().
		AssertProp("workos.sessionId", "session_01ADA").
		AssertSessionHas("workos_access_token", refreshed).
		AssertSessionHas("workos_refresh_token", "refresh_02")

	api.AssertSent(func(req *httpclienttest.Request) bool {
		form := req.Data()

		return req.Method == http.MethodPost &&
			form["grant_type"] == "refresh_token" &&
			form["refresh_token"] == "refresh_01" &&
			form["client_id"] == "client_TEST" &&
			form["client_secret"] == "sk_test_TEST"
	})
}

func TestRevokedAuthKitSessionsAreLoggedOut(t *testing.T) {
	client := tests.New(t)
	httpclienttest.New(client).
		Respond("api.workos.com/user_management/authenticate", httpclienttest.JSON(map[string]string{
			"error":             "invalid_grant",
			"error_description": "Session has already ended.",
		}).WithStatus(400)).
		PreventStrayRequests()
	signIn(client)

	client.Travel(10*time.Minute).Get("/dashboard").AssertRedirect("/").AssertGuest()
}

func TestSessionsWithoutAuthKitTokensAreLoggedOut(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Get("/dashboard").AssertRedirect("/").AssertGuest()
}

func TestTheWorkOSUserBecomesTheSocialProfile(t *testing.T) {
	client := tests.New(t)
	api := httpclienttest.New(client).
		Respond("api.workos.com/user_management/users/user_01ADA", httpclienttest.JSON(map[string]any{
			"id":                  "user_01ADA",
			"email":               "ada@lovelace.dev",
			"email_verified":      true,
			"first_name":          "Ada",
			"last_name":           "Lovelace",
			"profile_picture_url": "https://lovelace.dev/ada.png",
		})).
		PreventStrayRequests()

	profile, err := services.From(client.Context()).WorkOS.User(client.Context(), social.Token{Access: accessToken(client, 5*time.Minute)})
	if err != nil {
		t.Fatal(err)
	}

	if profile.ID != "user_01ADA" || profile.Name != "Ada Lovelace" || profile.VerifiedEmail() != "ada@lovelace.dev" {
		t.Errorf("got %+v", profile)
	}
	if profile.Avatar != "https://lovelace.dev/ada.png" || profile.Raw["session_id"] != "session_01ADA" {
		t.Errorf("got %+v", profile)
	}
	api.AssertSent(func(req *httpclienttest.Request) bool {
		return req.HasHeader("Authorization", "Bearer sk_test_TEST")
	})
}

func TestUnverifiedWorkOSEmailsStayUnverified(t *testing.T) {
	client := tests.New(t)
	httpclienttest.New(client).
		Respond("api.workos.com/user_management/users/*", httpclienttest.JSON(map[string]any{
			"id":             "user_01ADA",
			"email":          "ada@lovelace.dev",
			"email_verified": false,
		}))

	profile, err := services.From(client.Context()).WorkOS.User(client.Context(), social.Token{Access: accessToken(client, 5*time.Minute)})
	if err != nil {
		t.Fatal(err)
	}

	if profile.VerifiedEmail() != "" || profile.Name != "" {
		t.Errorf("got %+v", profile)
	}
}

func TestUnreadableAccessTokensFailTheLogin(t *testing.T) {
	client := tests.New(t)
	api := httpclienttest.New(client)

	_, err := services.From(client.Context()).WorkOS.User(client.Context(), social.Token{Access: "not-a-jwt"})
	if err == nil {
		t.Fatal("expected an error")
	}

	api.AssertNothingSent()
}

func signIn(client *laraveltest.Client) {
	client.FakeSocial(workos.Provider, ada(accessToken(client, 5*time.Minute))).
		Get("/authenticate").
		AssertRedirect("/dashboard")
}

func ada(accessToken string) *social.Profile {
	return &social.Profile{
		ID:            "user_01ADA",
		Name:          "Ada Lovelace",
		Email:         "ada@lovelace.dev",
		EmailVerified: true,
		Token:         social.Token{Access: accessToken, Refresh: "refresh_01"},
	}
}

func accessToken(client *laraveltest.Client, expiresIn time.Duration) string {
	return accessTokenAt(client.Now().Add(expiresIn), "session_01ADA")
}

func accessTokenAt(expiresAt time.Time, sessionID string) string {
	claims, _ := json.Marshal(map[string]any{"sub": "user_01ADA", "sid": sessionID, "exp": expiresAt.Unix()})

	return "eyJhbGciOiJSUzI1NiJ9." + base64.RawURLEncoding.EncodeToString(claims) + ".signature"
}
