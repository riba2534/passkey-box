package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/riba2534/passkey-box/server/internal/api"
)

type inviteJSON struct {
	ID        int64  `json:"id"`
	Prefix    string `json:"prefix"`
	MaxUses   int    `json:"max_uses"`
	UsedCount int    `json:"used_count"`
	CreatedAt string `json:"created_at"`
}

const invitesPath = "/api/v1/admin/invites"

func (r *response) invites() []inviteJSON {
	r.t.Helper()
	var list struct {
		Invites []inviteJSON `json:"invites"`
	}
	r.decode(&list)
	if list.Invites == nil {
		r.t.Fatal("invites missing or null")
	}
	return list.Invites
}

func TestInviteEndpoints(t *testing.T) {
	e := newEnv(t, func(o *api.Options) { o.AllowRegister = true })
	root := e.createUser("root", "pw", true)
	admin := e.browser()
	admin.do("POST", "/api/v1/auth/login", map[string]string{"username": "root", "password": "pw"}).expect(http.StatusOK)
	reader := e.bearer(e.createToken(root.ID, "reader", true, nil))
	reader.do("POST", invitesPath, map[string]int{"max_uses": 1}).expectError(http.StatusForbidden, "read_only_token")
	for _, body := range []string{
		`{}`, `{"max_uses":null}`, `{"max_uses":0}`, `{"max_uses":-1}`,
		`{"max_uses":10001}`, `{"max_uses":1.5}`, `{"max_uses":"1"}`,
	} {
		admin.do("POST", invitesPath, body).expectError(http.StatusBadRequest, "invalid_request")
	}

	var created struct {
		Invite inviteJSON `json:"invite"`
		Code   string     `json:"code"`
	}
	r := admin.do("POST", invitesPath, map[string]int{"max_uses": 2}).expect(http.StatusCreated)
	r.decode(&created)
	i := created.Invite
	if i.ID < 1 || i.MaxUses != 2 || i.UsedCount != 0 || i.CreatedAt != startTime.Format(time.RFC3339) ||
		i.Prefix == "" || i.Prefix == created.Code || !strings.HasPrefix(created.Code, i.Prefix) || r.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected invitation metadata: %+v", i)
	}
	registered := e.anon().do("POST", "/api/v1/auth/register", map[string]any{
		"username": "alice", "password": "pw", "invite_code": created.Code, "is_admin": true,
	}).expect(http.StatusCreated)
	if registered.user().IsAdmin {
		t.Fatal("self-registration granted administrator access")
	}
	admin.do("POST", invitesPath, map[string]int{"max_uses": 10000}).expect(http.StatusCreated)
	r = reader.do("GET", invitesPath, nil).expect(http.StatusOK)
	list := r.invites()
	i.UsedCount++
	if len(list) != 2 || list[1] != i || list[0].MaxUses != 10000 {
		t.Fatalf("invites = %+v", list)
	}
	if body := string(r.body); strings.Contains(body, created.Code) || strings.Contains(body, `"code":`) || strings.Contains(body, `"code_hash":`) {
		t.Fatal("invitation list disclosed a secret or hash")
	}

	path := fmt.Sprintf("%s/%d", invitesPath, i.ID)
	reader.do("DELETE", path, nil).expectError(http.StatusForbidden, "read_only_token")
	admin.do("DELETE", path, nil).expect(http.StatusNoContent)
	admin.do("DELETE", path, nil).expectError(http.StatusNotFound, "not_found")
	admin.do("DELETE", invitesPath+"/abc", nil).expectError(http.StatusNotFound, "not_found")
	e.anon().register("bob", "pw", created.Code).expectError(http.StatusForbidden, "invalid_invite")
	audit := admin.do("GET", "/api/v1/admin/audit?action=invite.", nil).expect(http.StatusOK)
	if strings.Contains(string(audit.body), created.Code) {
		t.Fatal("audit revealed an invitation code")
	}
}

func TestInviteRegistrationDisabled(t *testing.T) {
	e := newEnv(t)
	e.createUser("root", "pw", true)
	admin := e.basic("root", "pw")
	// An invitation issued before registration was disabled remains revocable.
	code := e.inviteCode(1)
	admin.do("POST", invitesPath, map[string]int{"max_uses": 1}).expectError(http.StatusForbidden, "registration_disabled")
	e.anon().register("alice", "pw", code).expectError(http.StatusForbidden, "registration_disabled")
	list := admin.do("GET", invitesPath, nil).expect(http.StatusOK).invites()
	if len(list) != 1 || list[0].UsedCount != 0 {
		t.Fatalf("invites = %+v", list)
	}
	admin.do("DELETE", fmt.Sprintf("%s/%d", invitesPath, list[0].ID), nil).expect(http.StatusNoContent)
	if got := admin.do("GET", invitesPath, nil).expect(http.StatusOK).invites(); len(got) != 0 {
		t.Fatalf("invites after revocation = %+v", got)
	}
}

func TestRegisterRequiresInvite(t *testing.T) {
	e := newEnv(t, func(o *api.Options) { o.AllowRegister = true })
	e.createUser("alice", "pw", false)
	b := e.browser()
	for _, r := range []*response{
		b.do("POST", "/api/v1/auth/register", map[string]string{"username": "bob", "password": "pw"}),
		b.register("bob", "pw", "  "),
		b.register("bob", "pw", "invalid"),
		b.register("bob", "pw", strings.Repeat("x", 32)),
		b.register("alice", "pw", "invalid"),
	} {
		r.expectError(http.StatusForbidden, "invalid_invite")
		if sessionCookieFrom(r) != nil {
			t.Fatal("failed registration set a session cookie")
		}
	}
	e.basic("bob", "pw").do("GET", "/api/v1/me", nil).expectError(http.StatusUnauthorized, "unauthorized")
}

func TestRegisterRejectsCrossSiteRequests(t *testing.T) {
	e := newEnv(t, func(o *api.Options) { o.AllowRegister = true })
	code := e.inviteCode(1)
	body := fmt.Sprintf(`{"username":"bob","password":"pw","invite_code":%q}`, code)
	req, err := http.NewRequest("POST", e.srv.URL+"/api/v1/auth/register", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden || len(res.Cookies()) != 0 {
		t.Fatalf("cross-site registration status = %d, cookies = %d", res.StatusCode, len(res.Cookies()))
	}
	e.anon().register("bob", "pw", code).expect(http.StatusCreated)
}
