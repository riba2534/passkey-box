package store

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestInvites(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	actor := Actor{ID: 42, Name: "admin", Via: "session"}
	for _, n := range []int{-1, 0, MaxInviteUses + 1} {
		var inv *InvalidError
		if _, code, err := s.CreateInvite(ctx, actor, n, t0); !errors.As(err, &inv) || code != "" {
			t.Fatalf("CreateInvite(%d) = %v", n, err)
		}
	}
	invite, code, err := s.CreateInvite(ctx, actor, MaxInviteUses, t0)
	if err != nil || invite.MaxUses != MaxInviteUses || invite.UsedCount != 0 || !invite.CreatedAt.Equal(t0) ||
		len(code) != 32 || invite.Prefix != code[:8] {
		t.Fatalf("CreateInvite = %+v, %v", invite, err)
	}
	var stored string
	if err := s.db.QueryRow(`SELECT code_hash FROM invites WHERE id = ?`, invite.ID).Scan(&stored); err != nil || stored != hashToken(code) {
		t.Fatalf("stored code digest: %v", err)
	}
	second, other, err := s.CreateInvite(ctx, actor, 1, t0)
	if err != nil || code == other {
		t.Fatalf("second invite = %+v, %v", second, err)
	}
	if list, err := s.ListInvites(ctx); err != nil || len(list) != 2 || list[0] != second || list[1] != invite {
		t.Fatalf("ListInvites = %+v, %v", list, err)
	}
	expires := t0.Add(time.Hour)
	user, err := s.RegisterWithInvite(ctx, " alice ", "pw", " "+code+"\n", "session", t0, expires)
	if err != nil || user.IsAdmin || user.Username != "alice" {
		t.Fatalf("registration = %+v, %v", user, err)
	}
	if err := s.DeleteInvite(ctx, actor, invite.ID, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteInvite(ctx, actor, invite.ID, t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("repeated revocation = %v", err)
	}
	if _, err := s.RegisterWithInvite(ctx, "bob", "pw", code, "other", t0, expires); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("revoked invite = %v", err)
	}
	if got, err := s.SessionUser(ctx, "session", t0); err != nil || got.ID != user.ID {
		t.Fatalf("session after revocation = %+v, %v", got, err)
	}
	events, err := s.ListAudit(ctx, AuditFilter{Limit: 10})
	if err != nil || len(events) != 5 {
		t.Fatalf("audit = %+v, %v", events, err)
	}
	for i, action := range []string{"invite.revoke", "invite.redeem", "user.create", "invite.create", "invite.create"} {
		if events[i].Action != action || strings.Contains(string(events[i].Detail), code) || strings.Contains(string(events[i].Detail), stored) {
			t.Fatalf("audit event %d: wrong action or leaked code", i)
		}
	}
	if events[0].Actor == nil || events[0].Actor.ID != actor.ID || events[1].Subject == nil || events[1].Subject.ID != user.ID ||
		string(events[1].Detail) != fmt.Sprintf(`{"invite_id":%d}`, invite.ID) {
		t.Fatal("invite audit references the wrong account or invitation")
	}
}

func TestFailedInviteRegistrationRollsBack(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	if _, err := s.EnsureAdmin(ctx, "admin", "pw", t0); err != nil {
		t.Fatal(err)
	}
	admin, err := s.Authenticate(ctx, "admin", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, SystemActor, admin.ID, t0); err != nil {
		t.Fatal(err)
	}
	_, code, err := s.CreateInvite(ctx, SystemActor, 2, t0)
	if err != nil {
		t.Fatal(err)
	}
	register := func(name, password, invite, session string) error {
		_, err := s.RegisterWithInvite(ctx, name, password, invite, session, t0, t0.Add(time.Hour))
		return err
	}
	if err := register("alice", "pw", code, "session"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{" ADMIN ", "Alice"} {
		if err := register(name, "pw", "", "other"); !errors.Is(err, ErrInvalidInvite) {
			t.Fatalf("name check before code check for %q: %v", name, err)
		}
		if err := register(name, "pw", code, "other"); !errors.Is(err, ErrConflict) {
			t.Fatalf("reserved or duplicate username %q: %v", name, err)
		}
	}
	if err := register("bob", strings.Repeat("x", 73), code, "other"); !errors.Is(err, errLongPassword) {
		t.Fatalf("long password: %v", err)
	}
	// The session insert fails after the user and user.create audit row were written.
	if err := register("bob", "pw", code, "session"); err == nil {
		t.Fatal("duplicate session succeeded")
	}
	if got, err := s.ListInvites(ctx); err != nil || len(got) != 1 || got[0].UsedCount != 1 {
		t.Fatalf("failed registration consumed an invitation: %+v, %v", got, err)
	}
	if ev, err := s.ListAudit(ctx, AuditFilter{Action: "user.create", Limit: 10}); err != nil || len(ev) != 2 {
		t.Fatalf("expected only admin and alice creation events: %+v, %v", ev, err)
	}
	if err := register("bob", "pw", code, "other"); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if err := register("carol", "pw", code, "third"); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("exhausted invite: %v", err)
	}
}

func TestConcurrentInviteRegistrations(t *testing.T) {
	const uses = 3
	s := openTest(t)
	ctx := t.Context()
	_, code, err := s.CreateInvite(ctx, SystemActor, uses, t0)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			name := fmt.Sprintf("user-%d", i)
			u, err := s.RegisterWithInvite(ctx, name, "pw", code, name, t0, t0.Add(time.Hour))
			if errors.Is(err, ErrInvalidInvite) {
				return
			}
			if err != nil {
				t.Errorf("register %s: %v", name, err)
			} else if got, err := s.SessionUser(ctx, name, t0); err != nil || got.ID != u.ID {
				t.Errorf("session for %s = %+v, %v", name, got, err)
			}
		})
	}
	wg.Wait()
	if users, err := s.ListUsers(ctx, UserFilter{}); err != nil || len(users) != uses {
		t.Fatalf("created %d users, want %d: %v", len(users), uses, err)
	}
	if list, err := s.ListInvites(ctx); err != nil || len(list) != 1 || list[0].UsedCount != uses {
		t.Fatalf("exhausted invite = %+v, %v", list, err)
	}
	if ev, err := s.ListAudit(ctx, AuditFilter{Action: "invite.redeem", Limit: 20}); err != nil || len(ev) != uses {
		t.Fatalf("redeem events = %d, %v", len(ev), err)
	}
}
