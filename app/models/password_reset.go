package models

import (
	"time"

	"orm"
)

// PasswordReset is a link by which a developer sets a new password. The
// token of the link is never stored, only its hash.
type PasswordReset struct {
	orm.BaseModel
	UserID    int64      `db:"user_id"`
	Hash      string     `db:"hash"`
	IP        string     `db:"ip"` // who asked
	ExpiresAt time.Time  `db:"expires_at"`
	UsedAt    *time.Time `db:"used_at"`
	orm.Timestamps
}

// TableName implements orm.Model.
func (PasswordReset) TableName() string { return "password_resets" }
