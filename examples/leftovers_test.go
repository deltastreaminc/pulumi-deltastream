package examples

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestListLeftoverResources is a READ-ONLY listing of databases and stores in the
// org whose names look like integration-test artifacts. It deletes nothing.
// Run: LIST_LEFTOVERS=1 go test -run TestListLeftoverResources -v ./examples
func TestListLeftoverResources(t *testing.T) {
	if os.Getenv("LIST_LEFTOVERS") == "" {
		t.Skip("set LIST_LEFTOVERS=1 to list leftover test resources")
	}
	apiKey, server := getCredentials(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, err := openFixtureDB(ctx, apiKey, server)
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck

	for _, table := range []string{"databases", "stores"} {
		rows, err := db.QueryContext(ctx, fmt.Sprintf(`SELECT name, "owner", created_at FROM deltastream.sys."%s" ORDER BY created_at;`, table))
		require.NoError(t, err)
		fmt.Printf("== %s ==\n", table)
		for rows.Next() {
			var name, owner string
			var created time.Time
			require.NoError(t, rows.Scan(&name, &owner, &created))
			if !strings.HasPrefix(name, "pulumi") {
				continue
			}
			kind := "leftover?"
			for _, f := range []Fixtures{QueryFixtures, AppFixtures} {
				if name == f.Database || name == f.KafkaStore || name == f.PostgresStore || name == f.SnowflakeStore {
					kind = "FIXTURE (keep)"
				}
			}
			fmt.Printf("%-45s owner=%-12s created=%s  %s\n", name, owner, created.UTC().Format(time.RFC3339), kind)
		}
		require.NoError(t, rows.Err())
		_ = rows.Close()
	}
}
