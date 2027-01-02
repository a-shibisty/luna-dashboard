package migrations

import (
	"context"

	ormstore "migration-orm"
	"orm/schema"
)

// An invitation to a project for someone who has no dashboard account yet:
// the role and grants the membership will have, and the hash of the token
// of the letter's link. It becomes a membership when the person, signed in
// with that email, accepts it; until then it gives nothing.
func init() {
	register(ormstore.Migration{
		Name: "2027_01_02_000002_project_invitations",
		Up: func(ctx context.Context, db *ormstore.DB) error {
			return db.Schema.Create(ctx, "project_invitations", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("application_id").References("id").On("applications").OnDelete("cascade")
				t.String("email", 254)
				t.String("role", 30)
				t.Text("grants")
				t.Char("hash", 64).Unique() // hex SHA-256 of the token
				t.Timestamp("expires_at")
				t.ForeignID("invited_by").References("id").On("users").OnDelete("cascade")
				t.Timestamps()
				t.UniqueCols("application_id", "email")
			})
		},
		Down: func(ctx context.Context, db *ormstore.DB) error {
			return db.Schema.DropIfExists(ctx, "project_invitations")
		},
	})
}
