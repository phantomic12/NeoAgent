package authapi_test

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/NeoLabs-Systems/neoagent/internal/admin"
)

func TestAdminProvisioningLifecycle(t *testing.T) {
	mail := &fakeMailer{}
	s := newStack(t, copyEnv(nil), withMailer(mail))

	mux := http.NewServeMux()
	s.auth.Routes(mux)
	admin.New(admin.Deps{
		DB:      s.db,
		Records: s.auth.Records,
		Log:     s.auth.Log,
		Extra: admin.ExtraDeps{
			CreateUser:      s.auth.AdminCreateUser(),
			ResetPassword:   s.auth.AdminResetPassword(),
			CreateLoginLink: s.auth.AdminCreateLoginLink(),
		},
	}).Routes(mux)
	srv := httptest.NewServer(s.auth.Sessions.Middleware(mux))
	t.Cleanup(srv.Close)

	clientFor := func() *client {
		jar, _ := cookiejar.New(nil)
		return &client{t: t, base: srv.URL, http: &http.Client{Jar: jar}}
	}
	adminClient := clientFor()
	if status, out, _ := adminClient.do("POST", "/api/auth/register", map[string]any{"username": "owner", "email": "owner@example.com", "password": goodPassword}); status != http.StatusAccepted || out["requiresEmailConfirmation"] != true {
		t.Fatalf("register owner: %d %v", status, out)
	}
	ownerMail := mail.last(t)
	if st2, _ := adminClient.postForm("/api/auth/email/confirm", url.Values{"token": {tokenOf(t, ownerMail)}}); st2 != http.StatusOK {
		t.Fatalf("confirm owner email: %d", st2)
	}
	adminClient.mustOK("POST", "/api/auth/login", map[string]any{"username": "owner", "password": goodPassword})

	status, created, _ := adminClient.do("POST", "/api/admin/users", map[string]any{
		"username": "invited",
		"email":    "invited@example.com",
	})
	if status != http.StatusCreated {
		t.Fatalf("create user: %d %v", status, created)
	}
	if created["mustChangePassword"] != true || created["temporaryPassword"] == "" {
		t.Fatalf("generated password metadata: %v", created)
	}
	var emailVerified any
	if err := s.db.W.QueryRow(`SELECT email_verified_at FROM users WHERE username = 'invited'`).Scan(&emailVerified); err != nil || emailVerified != nil {
		t.Fatalf("admin-created email must start unconfirmed: %v %v", emailVerified, err)
	}
	user, ok := created["user"].(map[string]any)
	if !ok || user["username"] != "invited" || user["emailConfirmationRequired"] != true {
		t.Fatalf("created user payload: %v", created)
	}
	id, ok := user["id"].(float64)
	if !ok || id <= 0 {
		t.Fatalf("created user id: %v", user)
	}

	confirmation := mail.last(t)
	if confirmation.to != "invited@example.com" {
		t.Fatalf("confirmation recipient: %+v", confirmation)
	}
	if st2, _ := clientFor().postForm("/api/auth/email/confirm", url.Values{"token": {tokenOf(t, confirmation)}}); st2 != http.StatusOK {
		t.Fatalf("confirm email: %d", st2)
	}
	passwordClient := clientFor()
	temporaryPassword, _ := created["temporaryPassword"].(string)
	if status, out, _ := passwordClient.do("POST", "/api/auth/login", map[string]any{"username": "invited", "password": temporaryPassword}); status != http.StatusOK {
		t.Fatalf("temporary password sign-in after confirmation: %d %v", status, out)
	}

	status, linkBody, _ := adminClient.do("POST", "/api/admin/users/"+itoa(id)+"/login-link", map[string]any{})
	if status != http.StatusCreated {
		t.Fatalf("create login link: %d %v", status, linkBody)
	}
	link, _ := linkBody["link"].(string)
	parsed, err := url.Parse(link)
	if err != nil || parsed.Scheme+"://"+parsed.Host != "https://agent.example.com" || parsed.Path != "/app/" || parsed.Query().Get("login") == "" {
		t.Fatalf("login link: %q", link)
	}

	invited := clientFor()
	redeemed := invited.mustOK("POST", "/api/auth/login-link", map[string]any{"token": parsed.Query().Get("login")})
	if redeemed["success"] != true {
		t.Fatalf("redeem login link: %v", redeemed)
	}
	redeemedUser, _ := redeemed["user"].(map[string]any)
	if redeemedUser["username"] != "invited" || redeemedUser["mustChangePassword"] != true {
		t.Fatalf("redeemed user: %v", redeemed)
	}
	changed := invited.mustOK("PUT", "/api/account/password", map[string]any{"currentPassword": "", "newPassword": "An0ther&Strong-pass"})
	changedUser, _ := changed["user"].(map[string]any)
	if changedUser["mustChangePassword"] != false {
		t.Fatalf("link-only invitee cannot finish the required password change: %v", changed)
	}
	if status, out, _ := invited.do("POST", "/api/auth/login-link", map[string]any{"token": parsed.Query().Get("login")}); status != http.StatusBadRequest || out["code"] != "INVALID_LOGIN_LINK" {
		t.Fatalf("second redemption must fail: %d %v", status, out)
	}
}
