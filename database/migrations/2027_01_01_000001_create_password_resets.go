package migrations

import (
	"context"

	ormstore "migration-orm"
	"orm/schema"
)

// The links by which a developer sets a new password ("Forgot your
// password?"): only the hash of a link's token is kept.
func init() {
	register(ormstore.Migration{
		Name: "2027_01_01_000001_create_password_resets",
		Up: func(ctx context.Context, db *ormstore.DB) error {
			return db.Schema.Create(ctx, "password_resets", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("user_id").References("id").On("users").OnDelete("cascade")
				t.Char("hash", 64).Unique() // hex SHA-256 of the token
				t.String("ip", 64).Default("")
				t.Timestamp("expires_at")
				t.Timestamp("used_at").Nullable()
				t.Timestamps()
				t.IndexCols("user_id")
			})
		},
		Down: func(ctx context.Context, db *ormstore.DB) error {
			return db.Schema.DropIfExists(ctx, "password_resets")
		},
	})
}
