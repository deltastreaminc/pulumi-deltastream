//go:build go || all
// +build go all

package examples

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pulumi/pulumi/pkg/v3/testing/integration"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestBasicGo(t *testing.T) {
	apiKey, server := getCredentials(t)

	opts := getGoBaseOptions(t).With(integration.ProgramTestOptions{
		Dir:                      filepath.Join(getCwd(t), "database-namespace-go"),
		DestroyOnCleanup:         true,
		AllowEmptyPreviewChanges: true,
		AllowEmptyUpdateChanges:  true,
		Env: []string{
			"DELTASTREAM_API_KEY=" + apiKey,
			"DELTASTREAM_SERVER=" + server,
		},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			require.NotEmpty(t, stackInfo.Outputs["db_createdAt"])
			// The listing must include the database this test created; a bare
			// count would depend on whatever else exists in the org.
			require.Equal(t, true, stackInfo.Outputs["dbs_contains_created"], "GetDatabases should list the created database")
			require.GreaterOrEqual(t, stackInfo.Outputs["dbs_count"].(float64), float64(1))
			require.NotEmpty(t, stackInfo.Outputs["ns_createdAt"])
			if v, ok := stackInfo.Outputs["namespaces_count"]; ok {
				require.GreaterOrEqual(t, v.(float64), float64(1))
			}
		},
	})
	integration.ProgramTest(t, &opts)
}

func TestKafkaStoreUpdateGo(t *testing.T) {
	apiKey, server := getCredentials(t)

	data, err := os.ReadFile("credentials.yaml")
	require.NoError(t, err)

	var creds KafkaCreds
	err = yaml.Unmarshal(data, &creds)
	require.NoError(t, err)

	if creds.SaslKafkaUris == "" || creds.SaslUser == "" || creds.SaslPass == "" {
		t.Skip("Skipping Kafka store update test: missing required Kafka SASL env vars")
	}
	base := getGoBaseOptions(t)
	step1Dir := filepath.Join(getCwd(t), "kafka-store-go", "step1")
	step2Dir := filepath.Join(getCwd(t), "kafka-store-go", "step2")
	opts := base.With(integration.ProgramTestOptions{
		Dir:                      step1Dir,
		DestroyOnCleanup:         true,
		AllowEmptyPreviewChanges: true,
		AllowEmptyUpdateChanges:  true,
		Env: []string{
			"DELTASTREAM_API_KEY=" + apiKey,
			"DELTASTREAM_SERVER=" + server,
			"KAFKA_SASL_URIS=" + creds.SaslKafkaUris,
			"KAFKA_SASL_USERNAME=" + creds.SaslUser,
			"KAFKA_SASL_PASSWORD=" + creds.SaslPass,
		},
		EditDirs: []integration.EditDir{{
			Dir:      step2Dir,
			Additive: true,
			ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
				// After update, hostname verification is disabled
				if mode, ok := stackInfo.Outputs["store_auth_mode"]; ok {
					require.Equal(t, "SHA512_NO_VERIFY_HOSTNAME", mode.(string))
				}
				if st, ok := stackInfo.Outputs["store_state"]; ok {
					require.NotEmpty(t, st)
				}
			},
		}},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			// Initial deployment should export SCRAM
			if mode, ok := stackInfo.Outputs["store_auth_mode"]; ok {
				require.Equal(t, "SHA512", mode.(string))
			}
		},
	})
	integration.ProgramTest(t, &opts)
}

func TestKafkaStoreWithCaCertGo(t *testing.T) {
	apiKey, server := getCredentials(t)

	data, err := os.ReadFile("credentials.yaml")
	require.NoError(t, err)

	var creds KafkaCreds
	err = yaml.Unmarshal(data, &creds)
	require.NoError(t, err)

	if creds.KafkaWithCaUris == "" || creds.KafkaWithCaScramUser == "" || creds.KafkaWithCaScramPass == "" || creds.KafkaWithCaCert == "" {
		t.Skip("Skipping Kafka SASL+CA-cert store test: missing required credentials")
	}
	base := getGoBaseOptions(t)
	step3Dir := filepath.Join(getCwd(t), "kafka-store-go", "step3")
	step4Dir := filepath.Join(getCwd(t), "kafka-store-go", "step4")
	opts := base.With(integration.ProgramTestOptions{
		Dir:                      step3Dir,
		DestroyOnCleanup:         true,
		AllowEmptyPreviewChanges: true,
		AllowEmptyUpdateChanges:  true,
		Env: []string{
			"DELTASTREAM_API_KEY=" + apiKey,
			"DELTASTREAM_SERVER=" + server,
			"KAFKA_WITH_CA_URIS=" + creds.KafkaWithCaUris,
			"KAFKA_WITH_CA_SCRAM_USER=" + creds.KafkaWithCaScramUser,
			"KAFKA_WITH_CA_SCRAM_PASS=" + creds.KafkaWithCaScramPass,
			"KAFKA_WITH_CA_CERT=" + creds.KafkaWithCaCert,
		},
		EditDirs: []integration.EditDir{{
			Dir:      step4Dir,
			Additive: true,
			ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
				// After update (CA cert re-supplied via a different local file path),
				// the store should still be healthy and report the same auth mode.
				if mode, ok := stackInfo.Outputs["store_auth_mode"]; ok {
					require.Equal(t, "SHA512_CA", mode.(string))
				}
				if st, ok := stackInfo.Outputs["store_state"]; ok {
					require.NotEmpty(t, st)
				}
				// Give the backend a moment to settle after the UPDATE STORE
				// before ProgramTest proceeds to destroy the stack. Destroying
				// immediately after an update has occasionally raced with the
				// backend and surfaced a transient "internal error" during
				// store deletion.
				time.Sleep(10 * time.Second)
			},
		}},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			// Initial creation with SASL SCRAM + TLS CA cert should succeed.
			if mode, ok := stackInfo.Outputs["store_auth_mode"]; ok {
				require.Equal(t, "SHA512_CA", mode.(string))
			}
			if st, ok := stackInfo.Outputs["store_state"]; ok {
				require.NotEmpty(t, st)
			}
		},
	})
	integration.ProgramTest(t, &opts)
}

func TestSnowflakeStoreUpdateGo(t *testing.T) {
	apiKey, server := getCredentials(t)
	data, err := os.ReadFile("credentials.yaml")
	require.NoError(t, err)

	var creds SnowflakeCreds
	err = yaml.Unmarshal(data, &creds)
	require.NoError(t, err)
	if creds.SnowflakeUris == "" || creds.SnowflakeAccountId == "" || creds.SnowflakeRoleName == "" || creds.SnowflakeUsername == "" || creds.SnowflakeWarehouseName == "" || creds.SnowflakeCloudRegion == "" || creds.SnowflakeClientKey == "" {
		t.Skip("Skipping Snowflake store update test: missing required snowflake credentials")
	}

	step1Dir := filepath.Join(getCwd(t), "snowflake-store-go", "step1")
	step2Dir := filepath.Join(getCwd(t), "snowflake-store-go", "step2")
	warehouse2 := creds.SnowflakeWarehouseName + "_ALT"
	opts := getGoBaseOptions(t).With(integration.ProgramTestOptions{
		Dir:                      step1Dir,
		DestroyOnCleanup:         true,
		AllowEmptyPreviewChanges: true,
		AllowEmptyUpdateChanges:  true,
		Env: []string{
			"DELTASTREAM_API_KEY=" + apiKey,
			"DELTASTREAM_SERVER=" + server,
			"SNOWFLAKE_URIS=" + creds.SnowflakeUris,
			"SNOWFLAKE_ACCOUNT_ID=" + creds.SnowflakeAccountId,
			"SNOWFLAKE_ROLE_NAME=" + creds.SnowflakeRoleName,
			"SNOWFLAKE_USERNAME=" + creds.SnowflakeUsername,
			"SNOWFLAKE_WAREHOUSE_NAME=" + creds.SnowflakeWarehouseName,
			"SNOWFLAKE_CLOUD_REGION=" + creds.SnowflakeCloudRegion,
			"SNOWFLAKE_CLIENT_KEY=" + creds.SnowflakeClientKey,
			"SNOWFLAKE_WAREHOUSE_NAME_STEP2=" + warehouse2,
		},
		EditDirs: []integration.EditDir{{
			Dir:      step2Dir,
			Additive: true,
			ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
				if wt, ok := stackInfo.Outputs["warehouse_name"]; ok {
					switch v := wt.(type) {
					case string:
						require.Equal(t, warehouse2, v)
					case map[string]interface{}:
						// Secret-wrapped: ensure ciphertext exists; cannot assert plaintext
						if _, hasCipher := v["ciphertext"]; !hasCipher {
							// attempt best-effort extraction, else fail
							for _, maybe := range []string{"warehouse_name", "warehouse", "name", "value"} {
								if alt, ok := v[maybe].(string); ok {
									require.NotEmpty(t, alt)
									return
								}
							}
							t.Fatalf("secret map missing ciphertext and value for warehouse_name: %#v", v)
						}
						// Ciphertext present: accept as indication of non-empty secret
						require.NotEmpty(t, v["ciphertext"])
					default:
						// Provide diagnostic instead of panic
						t.Fatalf("unexpected type for warehouse_name: %T (%#v)", wt, wt)
					}
				}
			},
		}},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			if st, ok := stackInfo.Outputs["store_type"]; ok {
				switch v := st.(type) {
				case string:
					require.Equal(t, "snowflake", strings.ToLower(v))
				case map[string]interface{}:
					// Secret wrapped type shouldn't normally happen, but tolerate by ensuring ciphertext present
					if _, hasCipher := v["ciphertext"]; hasCipher {
						require.NotEmpty(t, v["ciphertext"])
					} else {
						for _, maybe := range []string{"store_type", "type", "t", "value"} {
							if alt, ok := v[maybe].(string); ok {
								require.Equal(t, "snowflake", strings.ToLower(alt))
								return
							}
						}
						t.Fatalf("unexpected map structure for store_type: %#v", v)
					}
				default:
					t.Fatalf("unexpected type for store_type: %T (%#v)", st, st)
				}
			}
		},
	})
	integration.ProgramTest(t, &opts)
}

func TestPostgresStoreUpdateGo(t *testing.T) {
	apiKey, server := getCredentials(t)
	data, err := os.ReadFile("credentials.yaml")
	require.NoError(t, err)

	var creds PostgresCreds
	err = yaml.Unmarshal(data, &creds)
	require.NoError(t, err)
	if creds.PostgresUris == "" || creds.PostgresUsername == "" || creds.PostgresPassword == "" {
		t.Skip("Skipping Postgres store update test: missing required postgres credentials")
	}

	step1Dir := filepath.Join(getCwd(t), "postgres-store-go", "step1")
	step2Dir := filepath.Join(getCwd(t), "postgres-store-go", "step2")
	opts := getGoBaseOptions(t).With(integration.ProgramTestOptions{
		Dir:                      step1Dir,
		DestroyOnCleanup:         true,
		AllowEmptyPreviewChanges: true,
		AllowEmptyUpdateChanges:  true,
		Env: []string{
			"DELTASTREAM_API_KEY=" + apiKey,
			"DELTASTREAM_SERVER=" + server,
			"POSTGRES_URIS=" + creds.PostgresUris,
			"POSTGRES_USERNAME=" + creds.PostgresUsername,
			"POSTGRES_PASSWORD=" + creds.PostgresPassword,
		},
		EditDirs: []integration.EditDir{{
			Dir:      step2Dir,
			Additive: true,
			ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
				if raw, ok := stackInfo.Outputs["postgres_uris_plain"]; ok {
					uris := extractPostgresUris(t, raw)
					require.Contains(t, uris, "param1=test")
				}
			},
		}},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			if raw, ok := stackInfo.Outputs["postgres_uris_plain"]; ok {
				uris := extractPostgresUris(t, raw)
				require.NotContains(t, uris, "param1=test")
			}
		},
	})
	integration.ProgramTest(t, &opts)
}

func TestObjectGo(t *testing.T) {
	apiKey, server := getCredentials(t)
	baseDir := filepath.Join(getCwd(t), "object-go")
	step1 := filepath.Join(baseDir, "step1")
	step2 := filepath.Join(baseDir, "step2")
	opts := getGoBaseOptions(t).With(integration.ProgramTestOptions{
		Dir:              step1,
		DestroyOnCleanup: true,
		Env: []string{
			"DELTASTREAM_API_KEY=" + apiKey,
			"DELTASTREAM_SERVER=" + server,
			"KAFKA_SASL_URIS=" + os.Getenv("KAFKA_SASL_URIS"),
			"KAFKA_SASL_USERNAME=" + os.Getenv("KAFKA_SASL_USERNAME"),
			"KAFKA_SASL_PASSWORD=" + os.Getenv("KAFKA_SASL_PASSWORD"),
		},
		EditDirs: []integration.EditDir{{
			Dir:      step2,
			Additive: true,
			ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
				if owner, ok := stackInfo.Outputs["object_owner"]; ok {
					require.Equal(t, "public", owner.(string))
				}
			},
		}},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			if st, ok := stackInfo.Outputs["object_state"]; ok {
				require.NotEmpty(t, st)
			}
			if typ, ok := stackInfo.Outputs["object_type"]; ok {
				require.Equal(t, "stream", strings.ToLower(typ.(string)))
			}
		},
	})
	integration.ProgramTest(t, &opts)
}

func TestQueryGo(t *testing.T) {
	apiKey, server := getCredentials(t)

	var creds KafkaCreds
	data, err := os.ReadFile("credentials.yaml")
	require.NoError(t, err)
	err = yaml.Unmarshal(data, &creds)
	require.NoError(t, err)

	if creds.SaslKafkaUris == "" || creds.SaslUser == "" || creds.SaslPass == "" {
		t.Skip("Skipping Query test: missing Kafka SASL credentials")
	}
	EnsureFixtures(t, QueryFixtures)
	opts := getGoBaseOptions(t).With(integration.ProgramTestOptions{
		Dir:                      filepath.Join(getCwd(t), "query-go"),
		DestroyOnCleanup:         true,
		SkipPreview:              true,
		AllowEmptyPreviewChanges: true,
		AllowEmptyUpdateChanges:  true,
		Env: []string{
			"DELTASTREAM_API_KEY=" + apiKey,
			"DELTASTREAM_SERVER=" + server,
			"KAFKA_SASL_URIS=" + creds.SaslKafkaUris,
			"KAFKA_SASL_USERNAME=" + creds.SaslUser,
			"KAFKA_SASL_PASSWORD=" + creds.SaslPass,
		},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			if pv, ok := stackInfo.Outputs["pageviews_fqn"]; ok {
				require.NotEmpty(t, pv)
			}
			if sink, ok := stackInfo.Outputs["pageviews_6_fqn"]; ok {
				require.NotEmpty(t, sink)
			}
			if qid, ok := stackInfo.Outputs["query_id"]; ok {
				require.NotEmpty(t, qid)
			}
			if qsql, ok := stackInfo.Outputs["query_sql"]; ok {
				require.Contains(t, strings.ToUpper(qsql.(string)), "INSERT INTO")
			}
			if qstate, ok := stackInfo.Outputs["query_state"]; ok {
				require.NotEmpty(t, qstate)
			}
		},
	})
	integration.ProgramTest(t, &opts)
}

func TestApplicationGo(t *testing.T) {
	apiKey, server := getCredentials(t)

	var creds struct {
		KafkaCreds     `yaml:",inline"`
		SnowflakeCreds `yaml:",inline"`
		PostgresCreds  `yaml:",inline"`
	}
	data, err := os.ReadFile("credentials.yaml")
	require.NoError(t, err)
	err = yaml.Unmarshal(data, &creds)
	require.NoError(t, err)

	if creds.SaslKafkaUris == "" || creds.SaslUser == "" || creds.SaslPass == "" {
		t.Skip("Skipping Application test: missing Kafka SASL credentials")
	}
	EnsureFixtures(t, AppFixtures)
	opts := getGoBaseOptions(t).With(integration.ProgramTestOptions{
		Dir:                      filepath.Join(getCwd(t), "application-go"),
		DestroyOnCleanup:         true,
		SkipPreview:              true,
		AllowEmptyPreviewChanges: true,
		AllowEmptyUpdateChanges:  true,
		Env: []string{
			"DELTASTREAM_API_KEY=" + apiKey,
			"DELTASTREAM_SERVER=" + server,
			"KAFKA_SASL_URIS=" + creds.SaslKafkaUris,
			"KAFKA_SASL_USERNAME=" + creds.SaslUser,
			"KAFKA_SASL_PASSWORD=" + creds.SaslPass,

			"SNOWFLAKE_URIS=" + creds.SnowflakeUris,
			"SNOWFLAKE_ACCOUNT_ID=" + creds.SnowflakeAccountId,
			"SNOWFLAKE_ROLE_NAME=" + creds.SnowflakeRoleName,
			"SNOWFLAKE_USERNAME=" + creds.SnowflakeUsername,
			"SNOWFLAKE_WAREHOUSE_NAME=" + creds.SnowflakeWarehouseName,
			"SNOWFLAKE_CLOUD_REGION=" + creds.SnowflakeCloudRegion,
			"SNOWFLAKE_CLIENT_KEY=" + creds.SnowflakeClientKey,

			"POSTGRES_URIS=" + creds.PostgresUris,
			"POSTGRES_USERNAME=" + creds.PostgresUsername,
			"POSTGRES_PASSWORD=" + creds.PostgresPassword,
			"POSTGRES_DATABASE=" + creds.PostgresDatabase,
			"POSTGRES_CDC_SLOT=" + creds.PostgresCdcSlotName,
		},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			// Validate APPLICATION outputs
			if appFqn, ok := stackInfo.Outputs["app_fqn"]; ok {
				require.NotEmpty(t, appFqn)
			}
			if appType, ok := stackInfo.Outputs["app_type"]; ok {
				require.NotEmpty(t, appType)
				// APPLICATION type should be "application"
				require.Equal(t, "application", strings.ToLower(appType.(string)))
			}
			if appState, ok := stackInfo.Outputs["app_state"]; ok {
				require.NotEmpty(t, appState)
			}
			// Validate physical source relations (created OUTSIDE APPLICATION)
			if pageviewsFqn, ok := stackInfo.Outputs["pageviews_fqn"]; ok {
				require.NotEmpty(t, pageviewsFqn)
			}
			if pgTableFqn, ok := stackInfo.Outputs["pg_table_fqn"]; ok {
				require.NotEmpty(t, pgTableFqn)
			}
			// Validate physical sink relations (created OUTSIDE APPLICATION)
			if pgCdcFqn, ok := stackInfo.Outputs["pg_cdc_fqn"]; ok {
				require.NotEmpty(t, pgCdcFqn)
			}
			if sfTableFqn, ok := stackInfo.Outputs["sf_table_fqn"]; ok {
				require.NotEmpty(t, sfTableFqn)
			}
		},
	})
	integration.ProgramTest(t, &opts)
}

// extractPostgresUris tolerates export as either string or nested map structure
func extractPostgresUris(t *testing.T, v interface{}) string {
	switch val := v.(type) {
	case string:
		return val
	case map[string]interface{}:
		if u, ok := val["uris"].(string); ok {
			return u
		}
		t.Fatalf("postgres_uris map missing 'uris' key or not a string: %#v", val)
	}
	t.Fatalf("unexpected type for postgres_uris: %T", v)
	return ""
}
