package migrations

import (
	"context"

	ormstore "migration-orm"
	"orm/schema"
)

// Who changed who is in a project, and when: sharing, invitations, handing
// the project over, teams. A record names what was done (action), to whom
// (subject: an email or a team's name) and a detail (a role's key). It is
// written by the dashboard and never changed.
func init() {
	register(ormstore.Migration{
		Name: "2027_01_02_000004_project_audit",
		Up: func(ctx context.Context, db *ormstore.DB) error {
			return db.Schema.Create(ctx, "project_audit", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("application_id").References("id").On("applications").OnDelete("cascade")
				t.BigInteger("user_id").Nullable() // who did it; the account may be gone later
				t.String("actor", 254).Default("") // their email then, kept for when the account is gone
				t.String("action", 40)
				t.String("subject", 254).Default("")
				t.String("detail", 100).Default("")
				t.Timestamps()
				t.IndexCols("application_id", "id")
			})
		},
		Down: func(ctx context.Context, db *ormstore.DB) error {
			return db.Schema.DropIfExists(ctx, "project_audit")
		},
	})
}
