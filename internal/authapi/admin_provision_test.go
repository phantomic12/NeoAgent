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
	s := newStack(t, map[string]string{"PUBLIC_URL": "https://agent.example.com", "SECURE_COOKIES": "false"})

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
	register(t, adminClient, "owner")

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
	if err := s.db.W.QueryRow(`SELECT email_verified_at FROM users WHERE username = 'invited'`).Scan(&emailVerified); err != nil || emailVerified == nil {
		t.Fatalf("admin-created email must be sign-in ready: %v %v", emailVerified, err)
	}
	user, ok := created["user"].(map[string]any)
	if !ok || user["username"] != "invited" {
		t.Fatalf("created user payload: %v", created)
	}
	id, ok := user["id"].(float64)
	if !ok || id <= 0 {
		t.Fatalf("created user id: %v", user)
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
	if status, out, _ := invited.do("POST", "/api/auth/login-link", map[string]any{"token": parsed.Query().Get("login")}); status != http.StatusBadRequest || out["code"] != "INVALID_LOGIN_LINK" {
		t.Fatalf("second redemption must fail: %d %v", status, out)
	}
}
