package migrations

import (
	"context"

	ormstore "migration-orm"
	"orm/schema"
)

// An invitation to a team for someone who has no dashboard account yet:
// the role in the team and, for a plain member, the role in its projects;
// the hash of the token of the letter's link. As a project's invitation,
// it gives nothing until the person, signed in with that email, accepts.
func init() {
	register(ormstore.Migration{
		Name: "2027_01_02_000005_team_invitations",
		Up: func(ctx context.Context, db *ormstore.DB) error {
			return db.Schema.Create(ctx, "team_invitations", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("team_id").References("id").On("teams").OnDelete("cascade")
				t.String("email", 254)
				t.String("role", 20)
				t.String("project_role", 30)
				t.Char("hash", 64).Unique() // hex SHA-256 of the token
				t.Timestamp("expires_at")
				t.ForeignID("invited_by").References("id").On("users").OnDelete("cascade")
				t.Timestamps()
				t.UniqueCols("team_id", "email")
			})
		},
		Down: func(ctx context.Context, db *ormstore.DB) error {
			return db.Schema.DropIfExists(ctx, "team_invitations")
		},
	})
}
