package store

import (
	"errors"
	"time"
)

// MaxInviteUses caps the number of accounts a single invitation can create.
const MaxInviteUses = 10000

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
