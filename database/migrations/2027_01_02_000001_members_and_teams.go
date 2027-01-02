package migrations

import (
	"context"

	ormstore "migration-orm"
	"orm/schema"
)

// Sharing a project. A project keeps its one owner (applications.user_id)
// and may belong to a team as well (applications.team_id: the team's
// owners and admins then have what the owner has). Everyone else gets in
// through project_members: a role (a named set of levels per section) and
// grants, the sections the role is overridden in ({"files": "manage"}).
func init() {
	register(ormstore.Migration{
		Name: "2027_01_02_000001_members_and_teams",
		Up: func(ctx context.Context, db *ormstore.DB) error {
			if err := db.Schema.Create(ctx, "teams", func(t *schema.Blueprint) {
				t.ID()
				t.UUID("public_id").Unique()
				t.String("name", 100)
				t.Timestamps()
			}); err != nil {
				return err
			}
			if err := db.Schema.Create(ctx, "team_members", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("team_id").References("id").On("teams").OnDelete("cascade")
				t.ForeignID("user_id").References("id").On("users").OnDelete("cascade")
				t.String("role", 20).Default("member") // owner, admin, member
				t.Timestamps()
				t.UniqueCols("team_id", "user_id")
				t.IndexCols("user_id")
			}); err != nil {
				return err
			}
			if err := db.Schema.Table(ctx, "applications", func(t *schema.Blueprint) {
				t.ForeignID("team_id").Nullable().References("id").On("teams").OnDelete("set null")
			}); err != nil {
				return err
			}
			return db.Schema.Create(ctx, "project_members", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("application_id").References("id").On("applications").OnDelete("cascade")
				t.ForeignID("user_id").References("id").On("users").OnDelete("cascade")
				t.String("role", 30)
				t.Text("grants") // JSON: section → level, over the role
				t.BigInteger("invited_by").Nullable()
				t.Timestamps()
				t.UniqueCols("application_id", "user_id")
				t.IndexCols("user_id")
			})
		},
		Down: func(ctx context.Context, db *ormstore.DB) error {
			if err := db.Schema.DropIfExists(ctx, "project_members"); err != nil {
				return err
			}
			if err := db.Schema.Table(ctx, "applications", func(t *schema.Blueprint) { t.DropColumn("team_id") }); err != nil {
				return err
			}
			if err := db.Schema.DropIfExists(ctx, "team_members"); err != nil {
				return err
			}
			return db.Schema.DropIfExists(ctx, "teams")
		},
	})
}
