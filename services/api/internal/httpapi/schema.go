package httpapi

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RequiredTables are the control-plane tables every route depends on.
var RequiredTables = []string{"users", "sessions", "devices", "entitlements", "google_identities"}

// CheckSchema reports which required tables are missing. A database without
// them answers every account request with a generic failure, so the API says
// so at readiness instead of leaving the user with "account unavailable".
func CheckSchema(ctx context.Context, pool *pgxpool.Pool) error {
	var missing []string
	for _, table := range RequiredTables {
		var found *string
		if err := pool.QueryRow(ctx, "SELECT to_regclass($1)::text", "public."+table).Scan(&found); err != nil {
			return fmt.Errorf("check database schema: %w", err)
		}
		if found == nil {
			missing = append(missing, table)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("database schema is not set up (missing %s): apply infra/atlas/migrations to this database (task migrate), or point the API at the branch that has them", strings.Join(missing, ", "))
	}
	return nil
}
