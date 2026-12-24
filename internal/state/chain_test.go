package state

import (
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/model"
)

func TestSubscriptionChainMigrationAndConstraints(t *testing.T) {
	repo := newTestStateRepo(t)
	sub := model.Subscription{ID: "chain", Name: "chain", URL: "https://example.com", UpdateIntervalNs: int64(time.Minute)}
	if err := repo.UpsertSubscription(sub); err != nil {
		t.Fatal(err)
	}
	// Recreate a real pre-feature version and upgrade its existing row.
	for _, name := range []string{
		"000018_subscription_default_routing.down.sql",
		"000017_subscription_chain_proxy.down.sql",
	} {
		down, err := migrationsFS.ReadFile("migrations/state/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.db.Exec(string(down)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.db.Exec("UPDATE schema_migrations SET version = 16"); err != nil {
		t.Fatal(err)
	}
	if err := MigrateStateDB(repo.db); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListSubscriptions()
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%v error=%v", rows, err)
	}
	if rows[0].ChainProxy || rows[0].ChainRelay {
		t.Fatal("migrated flags must default to false")
	}
	sub.ChainRelay = true
	if err := repo.UpsertSubscription(sub); err != nil {
		t.Fatal(err)
	}
	rows, err = repo.ListSubscriptions()
	if err != nil || !rows[0].ChainRelay || rows[0].ChainProxy {
		t.Fatalf("persisted flags: %v %v", rows, err)
	}
	sub.ChainProxy = true
	if err := repo.UpsertSubscription(sub); err == nil {
		t.Fatal("repository accepted conflicting flags")
	}
	if _, err := repo.db.Exec("UPDATE subscriptions SET chain_proxy = 1, chain_relay = 1"); err == nil {
		t.Fatal("database accepted conflicting flags")
	}
}

func TestCachedNodeRetainsOutboundMode(t *testing.T) {
	repo := newTestCacheRepo(t)
	if err := repo.BulkUpsertNodesDynamic([]model.NodeDynamic{{Hash: "chain", ChainProxy: true}}); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.LoadAllNodesDynamic()
	if err != nil || len(rows) != 1 || !rows[0].ChainProxy {
		t.Fatalf("mode round trip: %v %v", rows, err)
	}
}

func TestCacheChainMigrationPreservesMeasurements(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenDB(dir + "/cache.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Recreate cache version 4 (before chain_proxy existed) with real measurements.
	for _, name := range []string{
		"000001_cache_base.up.sql",
		"000002_subscription_nodes_evicted.up.sql",
		"000003_node_quality.up.sql",
		"000004_node_quality_scoring_metadata.up.sql",
	} {
		if err := execMigrationFile(db, cacheMigrationsPath+"/"+name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`
		CREATE TABLE schema_migrations (version uint64 NOT NULL PRIMARY KEY, dirty bool NOT NULL);
		INSERT INTO schema_migrations (version, dirty) VALUES (4, 0);
		INSERT INTO nodes_dynamic (hash, egress_ip) VALUES ('node', '203.0.113.1');
		INSERT INTO node_latency (node_hash, domain, ewma_ns, last_updated_ns)
		VALUES ('node', 'example.com', 7000000, 123);
	`); err != nil {
		t.Fatal(err)
	}
	repo := newCacheRepo(db)
	if err := MigrateCacheDB(db); err != nil {
		t.Fatal(err)
	}
	nodes, err := repo.LoadAllNodesDynamic()
	if err != nil || len(nodes) != 1 || nodes[0].ChainProxy || nodes[0].EgressIP != "203.0.113.1" {
		t.Fatalf("migrated node: %v, error=%v", nodes, err)
	}
	latencies, err := repo.LoadAllNodeLatency()
	if err != nil || len(latencies) != 1 || latencies[0].ChainProxy || latencies[0].EwmaNs != 7000000 {
		t.Fatalf("migrated latency: %v, error=%v", latencies, err)
	}
	var version int
	if err := db.QueryRow("SELECT version FROM schema_migrations").Scan(&version); err != nil || version != cacheLatestVersion {
		t.Fatalf("cache version=%d, error=%v", version, err)
	}
	down, err := migrationsFS.ReadFile("migrations/cache/000005_nodes_dynamic_chain_proxy.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(down)); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"nodes_dynamic", "node_latency"} {
		if exists, err := hasTableColumn(db, table, "chain_proxy"); err != nil || exists {
			t.Fatalf("rollback %s.chain_proxy: exists=%v, error=%v", table, exists, err)
		}
	}
	var latency int64
	if err := db.QueryRow("SELECT ewma_ns FROM node_latency WHERE node_hash = 'node'").Scan(&latency); err != nil || latency != 7000000 {
		t.Fatalf("rollback lost measurement: %d, error=%v", latency, err)
	}
}
