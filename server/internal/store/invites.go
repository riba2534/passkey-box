package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

// MaxInviteUses caps the number of accounts a single invitation can create.
const MaxInviteUses = 10000

const inviteBytes = 24

// ErrInvalidInvite covers unknown, revoked and exhausted invitation codes.
var ErrInvalidInvite = errors.New("invalid or exhausted invitation code")

// Invite is the part of an invitation an administrator can see after creation.
type Invite struct {
	ID        int64
	Prefix    string
	MaxUses   int
	UsedCount int
	CreatedAt time.Time
}

// CreateInvite returns the code once. Only its SHA-256 and a display prefix
// are stored. The 24 characters after the prefix retain 144 random bits.
func (s *Store) CreateInvite(ctx context.Context, actor Actor, maxUses int, now time.Time) (Invite, string, error) {
	if maxUses < 1 || maxUses > MaxInviteUses {
		return Invite{}, "", Invalid("max_uses must be between 1 and %d", MaxInviteUses)
	}
	var buf [inviteBytes]byte
	rand.Read(buf[:])
	code := base64.RawURLEncoding.EncodeToString(buf[:])
	invite := Invite{Prefix: code[:8], MaxUses: maxUses, CreatedAt: fromMillis(toMillis(now))}
	err := s.inTx(ctx, false, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `INSERT INTO invites (code_hash, prefix, max_uses, created_at)
			VALUES (?, ?, ?, ?) RETURNING id`, hashToken(code), invite.Prefix, maxUses, toMillis(now)).Scan(&invite.ID)
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, now, actor, AuditEntry{Action: "invite.create",
			Detail: map[string]any{"invite_id": invite.ID, "max_uses": maxUses}})
	})
	if err != nil {
		return Invite{}, "", err
	}
	return invite, code, nil
}

// ListInvites includes exhausted invitations, newest first.
func (s *Store) ListInvites(ctx context.Context) ([]Invite, error) {
	return queryRows(ctx, s.db, func(r rowScanner) (Invite, error) {
		var invite Invite
		var created int64
		err := r.Scan(&invite.ID, &invite.Prefix, &invite.MaxUses, &invite.UsedCount, &created)
		invite.CreatedAt = fromMillis(created)
		return invite, err
	}, `SELECT id, prefix, max_uses, used_count, created_at FROM invites ORDER BY id DESC`)
}

// DeleteInvite revokes the code without affecting accounts created with it.
func (s *Store) DeleteInvite(ctx context.Context, actor Actor, id int64, now time.Time) error {
	return s.inTx(ctx, false, func(tx *sql.Tx) error {
		n, err := execCount(ctx, tx, `DELETE FROM invites WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return writeAudit(ctx, tx, now, actor, AuditEntry{Action: "invite.revoke",
			Detail: map[string]any{"invite_id": id}})
	})
}

// RegisterWithInvite redeems one use, creates a non-admin user and starts
// their session in the same transaction. The conditional update runs both
// before hashing and at commit, so another registration can take the last
// use or an administrator can revoke the code while the password is hashed.
func (s *Store) RegisterWithInvite(ctx context.Context, username, password, code, sessionToken string, now, expires time.Time) (User, error) {
	// Missing and malformed codes don't need a write transaction.
	code = strings.TrimSpace(code)
	if len(code) != base64.RawURLEncoding.EncodedLen(inviteBytes) {
		return User{}, ErrInvalidInvite
	}
	codeHash := hashToken(code)
	var user User
	err := s.withPasswords(ctx, false, []string{password}, func(tx *sql.Tx, hashes []string) error {
		var id int64
		err := tx.QueryRowContext(ctx, `UPDATE invites SET used_count = used_count + 1
			WHERE code_hash = ? AND used_count < max_uses RETURNING id`, codeHash).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalidInvite
		}
		if err != nil {
			return err
		}
		if s.ReservedUsername(username) {
			return errUsernameTaken
		}
		// The extension uses HTTP Basic, which separates the username and
		// password at the first colon. Don't spend a use on an unusable login.
		if strings.Contains(username, ":") {
			return Invalid("username must not contain a colon")
		}
		user, err = insertUser(ctx, tx, SystemActor, NewUser{Username: username, Password: password}, hashes[0], now)
		if err != nil {
			return err
		}
		if err := insertSession(ctx, tx, sessionToken, user.ID, now, expires); err != nil {
			return err
		}
		subject := user.Brief()
		return writeAudit(ctx, tx, now, SystemActor, AuditEntry{Action: "invite.redeem", Subject: &subject,
			Detail: map[string]any{"invite_id": id}})
	})
	if err != nil {
		return User{}, err
	}
	return user, nil
}
