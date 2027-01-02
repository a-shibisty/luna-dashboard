package models

import (
	"time"

	"orm"
)

// Member is someone a project is shared with: a role, and the sections
// the role is overridden in (Grants, JSON: section → level).
type Member struct {
	orm.BaseModel
	ApplicationID int64  `db:"application_id"`
	UserID        int64  `db:"user_id"`
	Role          string `db:"role"`
	Grants        string `db:"grants"`
	InvitedBy     *int64 `db:"invited_by"`
	orm.Timestamps
}

// TableName implements orm.Model.
func (Member) TableName() string { return "project_members" }

// Team owns projects together: its owners and admins have in the team's
// projects what a project's owner has.
type Team struct {
	orm.BaseModel
	PublicID string `db:"public_id"`
	Name     string `db:"name"`
	orm.Timestamps
}

// TableName implements orm.Model.
func (Team) TableName() string { return "teams" }

// TeamMember is a person of a team: owner, admin or member.
type TeamMember struct {
	orm.BaseModel
	TeamID int64  `db:"team_id"`
	UserID int64  `db:"user_id"`
	Role   string `db:"role"`
	// ProjectRole is a plain member's role in every project of the team.
	ProjectRole string `db:"project_role"`
	orm.Timestamps
}

// TableName implements orm.Model.
func (TeamMember) TableName() string { return "team_members" }

// Invitation is a membership offered to an email that has no account yet.
type Invitation struct {
	orm.BaseModel
	ApplicationID int64     `db:"application_id"`
	Email         string    `db:"email"`
	Role          string    `db:"role"`
	Grants        string    `db:"grants"`
	Hash          string    `db:"hash"`
	ExpiresAt     time.Time `db:"expires_at"`
	InvitedBy     int64     `db:"invited_by"`
	orm.Timestamps
}

// TableName implements orm.Model.
func (Invitation) TableName() string { return "project_invitations" }

// AuditRecord is one change of who is in a project.
type AuditRecord struct {
	orm.BaseModel
	ApplicationID int64  `db:"application_id"`
	UserID        *int64 `db:"user_id"`
	Actor         string `db:"actor"`
	Action        string `db:"action"`
	Subject       string `db:"subject"`
	Detail        string `db:"detail"`
	orm.Timestamps
}

// TableName implements orm.Model.
func (AuditRecord) TableName() string { return "project_audit" }

// TeamInvitation is a membership of a team offered to an email that has
// no account yet.
type TeamInvitation struct {
	orm.BaseModel
	TeamID      int64     `db:"team_id"`
	Email       string    `db:"email"`
	Role        string    `db:"role"`
	ProjectRole string    `db:"project_role"`
	Hash        string    `db:"hash"`
	ExpiresAt   time.Time `db:"expires_at"`
	InvitedBy   int64     `db:"invited_by"`
	orm.Timestamps
}

// TableName implements orm.Model.
func (TeamInvitation) TableName() string { return "team_invitations" }
