package state

import (
	"database/sql"
	"testing"
)

// seedForkStateSchema reproduces a Resinat fork state.db at its own migration
// version: shared base through version 6, then the fork's 7-11 numbering
// (endpoints, endpoint enabled, regex rules, chain proxy, default routing).
func seedForkStateSchema(t *testing.T, db *sql.DB, forkVersion int) {
	t.Helper()
	for _, name := range []string{
		"000001_state_base.up.sql",
		"000002_platforms_add_empty_account_behavior.up.sql",
		"000003_platforms_add_fixed_account_header.up.sql",
		"000004_platforms_normalize_miss_action.up.sql",
		"000005_subscriptions_add_incremental_alive_nodes.up.sql",
		"000006_platforms_add_passive_circuit_breaker.up.sql",
	} {
		if err := execMigrationFile(db, stateMigrationsPath+"/"+name); err != nil {
			t.Fatal(err)
		}
	}
	if err := execMigrationFile(db, stateMigrationsPath+"/000014_endpoints.up.sql"); err != nil {
		t.Fatal(err)
	}
	if forkVersion >= 8 {
		if err := execMigrationFile(db, stateMigrationsPath+"/000015_endpoints_add_enabled.up.sql"); err != nil {
			t.Fatal(err)
		}
	}
	if forkVersion >= 9 {
		if err := execMigrationFile(db, stateMigrationsPath+"/000016_platform_regex_filter_rules.up.sql"); err != nil {
			t.Fatal(err)
		}
	}
	if forkVersion >= 10 {
		if err := execMigrationFile(db, stateMigrationsPath+"/000017_subscription_chain_proxy.up.sql"); err != nil {
			t.Fatal(err)
		}
	}
	if forkVersion >= 11 {
		if err := execMigrationFile(db, stateMigrationsPath+"/000018_subscription_default_routing.up.sql"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(
		`CREATE TABLE schema_migrations (version uint64 NOT NULL PRIMARY KEY, dirty bool NOT NULL);
		 INSERT INTO schema_migrations (version, dirty) VALUES (?, 0);`,
		forkVersion,
	); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateStateDB_RebasesForkDatabases(t *testing.T) {
	for _, forkVersion := range []int{7, 8, 9, 10, 11} {
		dir := t.TempDir()
		db, err := OpenDB(dir + "/state.db")
		if err != nil {
			t.Fatal(err)
		}
		seedForkStateSchema(t, db, forkVersion)
		if _, err := db.Exec(
			`INSERT INTO subscriptions (id, name, source_type, url, update_interval_ns, ephemeral_node_evict_delay_ns, created_at_ns, updated_at_ns)
			 VALUES ('fork', 'fork', 'remote', 'https://example.com', 60, 0, 1, 1)`,
		); err != nil {
			t.Fatal(err)
		}

		if err := MigrateStateDB(db); err != nil {
			t.Fatalf("fork version %d: MigrateStateDB: %v", forkVersion, err)
		}

		var version int
		if err := db.QueryRow("SELECT version FROM schema_migrations").Scan(&version); err != nil || version != stateLatestVersion {
			t.Fatalf("fork version %d: schema version=%d, error=%v", forkVersion, version, err)
		}
		for _, table := range []string{"export_tokens", "rule_profiles", "endpoints"} {
			if ok, err := hasTable(db, table); err != nil || !ok {
				t.Fatalf("fork version %d: table %s exists=%v error=%v", forkVersion, table, ok, err)
			}
		}
		for _, column := range []struct{ table, name string }{
			{"platforms", "protocol_filters_json"},
			{"platforms", "exclude_protocol_filters_json"},
			{"platforms", "quality_grade"},
			{"platforms", "quality_cloudflare_statuses_json"},
			{"subscriptions", "clash_fingerprint_policy"},
			{"subscriptions", "update_mode"},
			{"subscriptions", "last_checked_ns"},
			{"subscriptions", "chain_proxy"},
			{"subscriptions", "chain_relay"},
			{"subscriptions", "default_routing_disabled"},
			{"endpoints", "enabled"},
		} {
			if ok, err := hasTableColumn(db, column.table, column.name); err != nil || !ok {
				t.Fatalf("fork version %d: column %s.%s exists=%v error=%v", forkVersion, column.table, column.name, ok, err)
			}
		}

		repo := newStateRepo(db)
		subs, err := repo.ListSubscriptions()
		if err != nil || len(subs) != 1 || subs[0].ChainProxy || subs[0].ChainRelay || subs[0].DefaultRoutingDisabled {
			t.Fatalf("fork version %d: subscriptions=%v error=%v", forkVersion, subs, err)
		}
		if subs[0].ClashFingerprintPolicy == "" || subs[0].UpdateMode == "" {
			t.Fatalf("fork version %d: defaults not backfilled: %+v", forkVersion, subs[0])
		}
		db.Close()
	}
}

func TestMigrateStateDB_DoesNotMistakeMasterDatabaseForFork(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenDB(dir + "/state.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, name := range []string{
		"000001_state_base.up.sql",
		"000002_platforms_add_empty_account_behavior.up.sql",
		"000003_platforms_add_fixed_account_header.up.sql",
		"000004_platforms_normalize_miss_action.up.sql",
		"000005_subscriptions_add_incremental_alive_nodes.up.sql",
		"000006_platforms_add_passive_circuit_breaker.up.sql",
		"000007_export_tokens.up.sql",
		"000008_platforms_add_protocol_filters.up.sql",
		"000009_subscriptions_add_clash_fingerprint_policy.up.sql",
		"000010_platforms_add_quality_filters.up.sql",
		"000011_platforms_add_quality_cloudflare_statuses.up.sql",
	} {
		if err := execMigrationFile(db, stateMigrationsPath+"/"+name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(
		`CREATE TABLE schema_migrations (version uint64 NOT NULL PRIMARY KEY, dirty bool NOT NULL);
		 INSERT INTO schema_migrations (version, dirty) VALUES (11, 0);`,
	); err != nil {
		t.Fatal(err)
	}

	if err := MigrateStateDB(db); err != nil {
		t.Fatalf("MigrateStateDB: %v", err)
	}
	var version int
	if err := db.QueryRow("SELECT version FROM schema_migrations").Scan(&version); err != nil || version != stateLatestVersion {
		t.Fatalf("schema version=%d, error=%v", version, err)
	}
	// Migrations 12-18 must have run, not been skipped by fork detection.
	for _, table := range []string{"rule_profiles", "endpoints"} {
		if ok, err := hasTable(db, table); err != nil || !ok {
			t.Fatalf("table %s exists=%v error=%v", table, ok, err)
		}
	}
	if ok, err := hasTableColumn(db, "subscriptions", "chain_proxy"); err != nil || !ok {
		t.Fatalf("subscriptions.chain_proxy exists=%v error=%v", ok, err)
	}
}

func TestMigrateCacheDB_RebasesForkDatabase(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenDB(dir + "/cache.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, name := range []string{
		"000001_cache_base.up.sql",
		"000002_subscription_nodes_evicted.up.sql",
	} {
		if err := execMigrationFile(db, cacheMigrationsPath+"/"+name); err != nil {
			t.Fatal(err)
		}
	}
	// Fork cache version 3 added chain_proxy instead of creating node_quality.
	if err := execMigrationFile(db, cacheMigrationsPath+"/000005_nodes_dynamic_chain_proxy.up.sql"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`CREATE TABLE schema_migrations (version uint64 NOT NULL PRIMARY KEY, dirty bool NOT NULL);
		 INSERT INTO schema_migrations (version, dirty) VALUES (3, 0);
		 INSERT INTO nodes_dynamic (hash, egress_ip, chain_proxy) VALUES ('node', '203.0.113.1', 1);`,
	); err != nil {
		t.Fatal(err)
	}

	if err := MigrateCacheDB(db); err != nil {
		t.Fatalf("MigrateCacheDB: %v", err)
	}
	var version int
	if err := db.QueryRow("SELECT version FROM schema_migrations").Scan(&version); err != nil || version != cacheLatestVersion {
		t.Fatalf("cache version=%d, error=%v", version, err)
	}
	if ok, err := hasTable(db, "node_quality"); err != nil || !ok {
		t.Fatalf("node_quality exists=%v error=%v", ok, err)
	}
	if ok, err := hasTableColumn(db, "node_quality", "score_breakdown"); err != nil || !ok {
		t.Fatalf("node_quality.score_breakdown exists=%v error=%v", ok, err)
	}
	repo := newCacheRepo(db)
	nodes, err := repo.LoadAllNodesDynamic()
	if err != nil || len(nodes) != 1 || !nodes[0].ChainProxy || nodes[0].EgressIP != "203.0.113.1" {
		t.Fatalf("fork cache rows: %v, error=%v", nodes, err)
	}
}

func TestApplyMigrationBatch_RollsBackSchemaAndVersionOnFailure(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenDB(dir + "/state.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := ensureStateBaseSchema(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`CREATE TABLE schema_migrations (version uint64 NOT NULL PRIMARY KEY, dirty bool NOT NULL);
		 INSERT INTO schema_migrations (version, dirty) VALUES (6, 0);`,
	); err != nil {
		t.Fatal(err)
	}

	// The first migration is valid and the second cannot be read. Neither its
	// DDL nor the version stamp may survive the failed batch.
	err = applyMigrationBatch(db, []string{
		stateMigrationsPath + "/000007_export_tokens.up.sql",
		stateMigrationsPath + "/999999_missing.up.sql",
	}, stateLatestVersion)
	if err == nil {
		t.Fatal("expected migration batch to fail on the missing migration")
	}
	if exists, inspectErr := hasTable(db, "export_tokens"); inspectErr != nil || exists {
		t.Fatalf("export_tokens survived a failed batch: exists=%v error=%v", exists, inspectErr)
	}
	var version int
	if err := db.QueryRow("SELECT version FROM schema_migrations").Scan(&version); err != nil || version != 6 {
		t.Fatalf("schema version changed after failed batch: version=%d error=%v", version, err)
	}

	// With the bad entry removed, the retry starts from the untouched v6 schema.
	if err := applyMigrationBatch(db, []string{
		stateMigrationsPath + "/000007_export_tokens.up.sql",
	}, stateVersionAddExportTokens); err != nil {
		t.Fatalf("retry migration batch: %v", err)
	}
	if exists, err := hasTable(db, "export_tokens"); err != nil || !exists {
		t.Fatalf("export_tokens exists=%v error=%v after retry", exists, err)
	}
	if err := db.QueryRow("SELECT version FROM schema_migrations").Scan(&version); err != nil || version != stateVersionAddExportTokens {
		t.Fatalf("schema version after retry=%d error=%v", version, err)
	}
}
