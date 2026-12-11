package examples

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	ds "github.com/deltastreaminc/go-deltastream"
)

// Fixtures names long-lived integration test resources that tests reuse. They are
// created on first use and updated in place afterwards. They are intentionally NOT
// managed by any Pulumi stack, so tests that only need a database or store as an
// input never create or destroy them. Tests that validate create/update/delete
// keep their own resources. An empty name means the resource is not needed.
type Fixtures struct {
	Database, KafkaStore, PostgresStore, SnowflakeStore string
}

// The names are the ones these tests already used, minus the random per-run suffix.
var (
	QueryFixtures = Fixtures{Database: "pulumi_query_db", KafkaStore: "pulumi_query_kafka"}
	AppFixtures   = Fixtures{
		Database: "pulumi_app_db", KafkaStore: "pulumi_app_kafka",
		PostgresStore: "pulumi_app_postgres", SnowflakeStore: "pulumi_app_snowflake",
	}
)

var fixtureMu sync.Mutex

func openFixtureDB(ctx context.Context, apiKey, server string) (*sql.DB, error) {
	connector, err := ds.ConnectorWithOptions(ctx, ds.WithStaticToken(apiKey), ds.WithServer(server))
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func quoteIdent(s string) string  { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
func quoteString(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func exists(ctx context.Context, db *sql.DB, table, name string) (bool, error) {
	var n int
	q := fmt.Sprintf(`SELECT COUNT(*) FROM deltastream.sys."%s" WHERE name = %s;`, table, quoteString(name))
	if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func waitStoreReady(ctx context.Context, db *sql.DB, name string) error {
	deadline := time.Now().Add(5 * time.Minute)
	for {
		var state string
		q := fmt.Sprintf(`SELECT status FROM deltastream.sys."stores" WHERE name = %s;`, quoteString(name))
		if err := db.QueryRowContext(ctx, q).Scan(&state); err != nil {
			return err
		}
		switch strings.ToLower(state) {
		case "ready":
			return nil
		case "errored":
			return fmt.Errorf("store %s is errored", name)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timeout waiting for store %s (state=%s)", name, state)
		}
		time.Sleep(3 * time.Second)
	}
}

// ensureStore creates the store when missing, otherwise updates it in place so
// rotated credentials are picked up without recreating (and re-registering) it.
// params are the shared WITH parameters; 'type' is only valid on create.
func ensureStore(ctx context.Context, db *sql.DB, name, typ string, params []string, attach map[string]string) error {
	found, err := exists(ctx, db, "stores", name)
	if err != nil {
		return err
	}
	for k, v := range attach {
		ctx = ds.WithAttachment(ctx, k, io.NopCloser(strings.NewReader(v)))
	}
	var stmt string
	if found {
		stmt = fmt.Sprintf("UPDATE STORE %s WITH ( %s );", quoteIdent(name), strings.Join(params, ", "))
	} else {
		stmt = fmt.Sprintf("CREATE STORE %s WITH ( 'type' = %s, %s );", quoteIdent(name), typ, strings.Join(params, ", "))
	}
	if _, err := db.ExecContext(ctx, stmt); err != nil {
		return fmt.Errorf("ensure store %s: %w", name, err)
	}
	return waitStoreReady(ctx, db, name)
}

// EnsureFixtures makes sure the named database and stores exist and are current. Safe to call from many tests.
func EnsureFixtures(t *testing.T, f Fixtures) {
	t.Helper()
	apiKey, server := getCredentials(t)
	var creds struct {
		KafkaCreds     `yaml:",inline"`
		SnowflakeCreds `yaml:",inline"`
		PostgresCreds  `yaml:",inline"`
	}
	readCreds(t, &creds)

	fixtureMu.Lock()
	defer fixtureMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	db, err := openFixtureDB(ctx, apiKey, server)
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck

	if ok, err := exists(ctx, db, "databases", f.Database); err != nil {
		require.NoError(t, err)
	} else if !ok {
		_, err := db.ExecContext(ctx, fmt.Sprintf("CREATE DATABASE %s;", quoteIdent(f.Database)))
		require.NoError(t, err)
	}

	if f.KafkaStore != "" && creds.SaslKafkaUris != "" && creds.SaslUser != "" && creds.SaslPass != "" {
		require.NoError(t, ensureStore(ctx, db, f.KafkaStore, "KAFKA", []string{
			"'kafka.sasl.hash_function' = SHA512",
			"'uris' = " + quoteString(creds.SaslKafkaUris),
			"'tls.verify_server_hostname' = TRUE",
			"'kafka.sasl.username' = " + quoteString(creds.SaslUser),
			"'kafka.sasl.password' = " + quoteString(creds.SaslPass),
		}, nil))
	}
	if f.PostgresStore != "" && creds.PostgresUris != "" && creds.PostgresUsername != "" && creds.PostgresPassword != "" {
		require.NoError(t, ensureStore(ctx, db, f.PostgresStore, "POSTGRESQL", []string{
			"'postgres.username' = " + quoteString(creds.PostgresUsername),
			"'postgres.password' = " + quoteString(creds.PostgresPassword),
			"'uris' = " + quoteString(creds.PostgresUris),
			"'tls.disabled' = FALSE",
		}, nil))
	}
	if f.SnowflakeStore != "" && creds.SnowflakeUris != "" && creds.SnowflakeClientKey != "" {
		key, err := base64.StdEncoding.DecodeString(creds.SnowflakeClientKey)
		require.NoError(t, err)
		require.NoError(t, ensureStore(ctx, db, f.SnowflakeStore, "SNOWFLAKE", []string{
			"'uris' = " + quoteString(creds.SnowflakeUris),
			"'snowflake.account_id' = " + quoteString(creds.SnowflakeAccountId),
			"'snowflake.role_name' = " + quoteString(creds.SnowflakeRoleName),
			"'snowflake.username' = " + quoteString(creds.SnowflakeUsername),
			"'snowflake.warehouse_name' = " + quoteString(creds.SnowflakeWarehouseName),
			"'snowflake.cloud.region' = " + quoteString(creds.SnowflakeCloudRegion),
			"'snowflake.client.key_file' = '@keyfile'",
		}, map[string]string{"@keyfile": string(key)}))
	}
}
