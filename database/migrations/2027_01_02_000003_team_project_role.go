package migrations

import (
	"context"

	ormstore "migration-orm"
	"orm/schema"
)

// A team's plain member has a role in every project of the team
// (team_members.project_role: a project role's key); owners and admins of
// the team have what a project's owner has, as before.
func init() {
	register(ormstore.Migration{
		Name: "2027_01_02_000003_team_project_role",
		Up: func(ctx context.Context, db *ormstore.DB) error {
			return db.Schema.Table(ctx, "team_members", func(t *schema.Blueprint) {
				t.String("project_role", 30).Default("viewer")
			})
		},
		Down: func(ctx context.Context, db *ormstore.DB) error {
			return db.Schema.Table(ctx, "team_members", func(t *schema.Blueprint) { t.DropColumn("project_role") })
		},
	})
}
