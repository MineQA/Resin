package state

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	migratedb "github.com/golang-migrate/migrate/v4/database"
	migratesqlite "github.com/golang-migrate/migrate/v4/database/sqlite"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

const (
	stateMigrationsPath = "migrations/state"
	cacheMigrationsPath = "migrations/cache"

	// Keep these version markers in sync with SQL files under migrations/state/.
	// stateLegacyBaselineVersion must remain fixed to the highest migration
	// version covered by compatibility detection for pre-migrate databases.
	stateVersionBaseSchema                       = 1
	stateVersionAddEmptyAccountBehavior          = 2
	stateVersionAddFixedAccountHeader            = 3
	stateVersionNormalizeMissAction              = 4
	stateVersionAddIncrementalAliveNodes         = 5
	stateVersionAddPassiveCircuitBreakerDisabled = 6
	stateVersionAddExportTokens                  = 7
	stateVersionAddProtocolFilters               = 8
	stateVersionAddClashFingerprintPolicy        = 9
	stateVersionAddPlatformQualityFilters        = 10
	stateVersionAddQualityCloudflareStatuses     = 11
	stateVersionAddRuleProfiles                  = 12
	stateVersionAddUpdateSchedule                = 13
	stateVersionAddEndpoints                     = 14
	stateVersionAddEndpointEnabled               = 15
	stateVersionPlatformRegexFilterRules         = 16
	stateVersionSubscriptionChainProxy           = 17
	stateVersionSubscriptionDefaultRouting       = 18
	stateLatestVersion                           = stateVersionSubscriptionDefaultRouting

	// Cache database versions, kept in sync with migrations/cache/.
	cacheVersionBaseSchema                 = 1
	cacheVersionSubscriptionNodesEvicted   = 2
	cacheVersionNodeQuality                = 3
	cacheVersionNodeQualityScoringMetadata = 4
	cacheVersionNodesDynamicChainProxy     = 5
	cacheLatestVersion                     = cacheVersionNodesDynamicChainProxy

	// Highest schema_migrations version written by the Resinat fork releases
	// before its numbering was rebased onto this branch's migration sequence.
	forkStateLatestVersion     = 11
	stateLegacyBaselineVersion = stateVersionAddFixedAccountHeader

	stateBaseSchemaMigration = stateMigrationsPath + "/000001_state_base.up.sql"
)

//go:embed migrations/state/*.sql migrations/cache/*.sql
var migrationsFS embed.FS

type preMigrateHook func(db *sql.DB, driver migratedb.Driver) error

// MigrateStateDB applies state.db migrations.
func MigrateStateDB(db *sql.DB) error {
	return migrateSQLiteDB(db, stateMigrationsPath, migrateDefaultTable, prepareLegacyStateBaseline)
}

// MigrateCacheDB applies cache.db migrations.
func MigrateCacheDB(db *sql.DB) error {
	return migrateSQLiteDB(db, cacheMigrationsPath, migrateDefaultTable, prepareLegacyCacheBaseline)
}

const migrateDefaultTable = "schema_migrations"

func migrateSQLiteDB(db *sql.DB, fsPath, migrationsTable string, preHook preMigrateHook) error {
	if db == nil {
		return fmt.Errorf("migrate %s: nil db", fsPath)
	}

	sourceDriver, err := iofs.New(migrationsFS, fsPath)
	if err != nil {
		return fmt.Errorf("migrate %s: init source: %w", fsPath, err)
	}

	dbDriver, err := migratesqlite.WithInstance(db, &migratesqlite.Config{
		MigrationsTable: migrationsTable,
	})
	if err != nil {
		return fmt.Errorf("migrate %s: init db driver: %w", fsPath, err)
	}

	if preHook != nil {
		if err := preHook(db, dbDriver); err != nil {
			return fmt.Errorf("migrate %s: prehook: %w", fsPath, err)
		}
	}

	m, err := migrate.NewWithInstance("iofs", sourceDriver, "sqlite", dbDriver)
	if err != nil {
		return fmt.Errorf("migrate %s: init migrator: %w", fsPath, err)
	}

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate %s: up: %w", fsPath, err)
	}
	return nil
}

// prepareLegacyStateBaseline aligns migration version metadata for databases
// created before golang-migrate was introduced.
func prepareLegacyStateBaseline(db *sql.DB, driver migratedb.Driver) error {
	hasVersion, err := hasMigrationVersion(db, migrateDefaultTable)
	if err != nil {
		return err
	}
	if hasVersion {
		return prepareForkStateBaseline(db, driver)
	}

	hasPlatforms, err := hasTable(db, "platforms")
	if err != nil {
		return err
	}
	if !hasPlatforms {
		return nil
	}

	hasEmptyBehavior, err := hasTableColumn(db, "platforms", "reverse_proxy_empty_account_behavior")
	if err != nil {
		return err
	}
	hasFixedHeader, err := hasTableColumn(db, "platforms", "reverse_proxy_fixed_account_header")
	if err != nil {
		return err
	}
	hasPassiveCircuitBreakerDisabled, err := hasTableColumn(db, "platforms", "passive_circuit_breaker_disabled")
	if err != nil {
		return err
	}
	hasIncrementalAliveNodes, err := hasTableColumn(db, "subscriptions", "incremental_alive_nodes")
	if err != nil {
		return err
	}
	hasClashFingerprintPolicy, err := hasTableColumn(db, "subscriptions", "clash_fingerprint_policy")
	if err != nil {
		return err
	}
	hasProtocolFilters, err := hasTableColumn(db, "platforms", "protocol_filters_json")
	if err != nil {
		return err
	}
	hasExcludeProtocolFilters, err := hasTableColumn(db, "platforms", "exclude_protocol_filters_json")
	if err != nil {
		return err
	}
	hasQualityGrade, err := hasTableColumn(db, "platforms", "quality_grade")
	if err != nil {
		return err
	}
	hasQualityCFStatuses, err := hasTableColumn(db, "platforms", "quality_cloudflare_statuses_json")
	if err != nil {
		return err
	}
	hasRuleProfiles, err := hasTable(db, "rule_profiles")
	if err != nil {
		return err
	}
	hasUpdateMode, err := hasTableColumn(db, "subscriptions", "update_mode")
	if err != nil {
		return err
	}
	hasUpdateTime, err := hasTableColumn(db, "subscriptions", "update_time")
	if err != nil {
		return err
	}
	hasUpdateTimezone, err := hasTableColumn(db, "subscriptions", "update_timezone")
	if err != nil {
		return err
	}
	hasLastCheckedNs, err := hasTableColumn(db, "subscriptions", "last_checked_ns")
	if err != nil {
		return err
	}
	hasEndpoints, err := hasTable(db, "endpoints")
	if err != nil {
		return err
	}
	hasEndpointsEnabled, err := hasTableColumn(db, "endpoints", "enabled")
	if err != nil {
		return err
	}

	switch {
	case hasEndpoints && hasEndpointsEnabled:
		return setLegacyMigrationVersion(db, driver, stateVersionAddEndpointEnabled)
	case hasEndpoints:
		return setLegacyMigrationVersion(db, driver, stateVersionAddEndpoints)
	case hasEmptyBehavior && hasFixedHeader && hasIncrementalAliveNodes && hasPassiveCircuitBreakerDisabled && hasClashFingerprintPolicy && hasProtocolFilters && hasExcludeProtocolFilters && hasQualityGrade && hasQualityCFStatuses && hasRuleProfiles && hasUpdateMode && hasUpdateTime && hasUpdateTimezone && hasLastCheckedNs:
		return setLegacyMigrationVersion(db, driver, stateVersionAddUpdateSchedule)
	case hasEmptyBehavior && hasFixedHeader && hasIncrementalAliveNodes && hasPassiveCircuitBreakerDisabled && hasClashFingerprintPolicy && hasProtocolFilters && hasExcludeProtocolFilters && hasQualityGrade && hasQualityCFStatuses && hasRuleProfiles:
		return setLegacyMigrationVersion(db, driver, stateVersionAddRuleProfiles)
	case hasEmptyBehavior && hasFixedHeader && hasIncrementalAliveNodes && hasPassiveCircuitBreakerDisabled && hasClashFingerprintPolicy && hasProtocolFilters && hasExcludeProtocolFilters && hasQualityGrade && hasQualityCFStatuses:
		return setLegacyMigrationVersion(db, driver, stateVersionAddQualityCloudflareStatuses)
	case hasEmptyBehavior && hasFixedHeader && hasIncrementalAliveNodes && hasPassiveCircuitBreakerDisabled && hasClashFingerprintPolicy && hasProtocolFilters && hasExcludeProtocolFilters && hasQualityGrade:
		return setLegacyMigrationVersion(db, driver, stateVersionAddPlatformQualityFilters)
	case hasEmptyBehavior && hasFixedHeader && hasIncrementalAliveNodes && hasPassiveCircuitBreakerDisabled && hasClashFingerprintPolicy && hasProtocolFilters && hasExcludeProtocolFilters:
		return setLegacyMigrationVersion(db, driver, stateVersionAddClashFingerprintPolicy)
	case hasEmptyBehavior && hasFixedHeader && hasIncrementalAliveNodes && hasPassiveCircuitBreakerDisabled && hasProtocolFilters && hasExcludeProtocolFilters:
		return setLegacyMigrationVersion(db, driver, stateVersionAddProtocolFilters)
	case hasEmptyBehavior && hasFixedHeader && hasIncrementalAliveNodes && hasPassiveCircuitBreakerDisabled:
		return setLegacyMigrationVersion(db, driver, stateVersionAddPassiveCircuitBreakerDisabled)
	case hasEmptyBehavior && hasFixedHeader && hasIncrementalAliveNodes:
		return setLegacyMigrationVersion(db, driver, stateVersionAddIncrementalAliveNodes)
	case hasEmptyBehavior && hasFixedHeader:
		return setLegacyMigrationVersion(db, driver, stateLegacyBaselineVersion)
	case hasEmptyBehavior && !hasFixedHeader:
		return setLegacyMigrationVersion(db, driver, stateVersionAddEmptyAccountBehavior)
	case !hasEmptyBehavior && hasFixedHeader:
		// This mixed state should not happen in normal upgrades. Repair it once.
		if err := ensureTableColumn(
			db,
			"platforms",
			"reverse_proxy_empty_account_behavior",
			`reverse_proxy_empty_account_behavior TEXT NOT NULL DEFAULT 'RANDOM'`,
		); err != nil {
			return err
		}
		return setLegacyMigrationVersion(db, driver, stateLegacyBaselineVersion)
	default:
		// No baseline metadata: migrate from base schema.
		return nil
	}
}

func hasMigrationVersion(db *sql.DB, table string) (bool, error) {
	var count int
	if err := db.QueryRow(fmt.Sprintf("SELECT COUNT(*) FROM %s", table)).Scan(&count); err != nil {
		return false, fmt.Errorf("read %s: %w", table, err)
	}
	return count > 0, nil
}

func setMigrationVersion(driver migratedb.Driver, version int) error {
	if err := driver.SetVersion(version, false); err != nil {
		return fmt.Errorf("set migration version=%d: %w", version, err)
	}
	return nil
}

func setLegacyMigrationVersion(db *sql.DB, driver migratedb.Driver, version int) error {
	if err := ensureStateBaseSchema(db); err != nil {
		return err
	}
	return setMigrationVersion(driver, version)
}

func ensureStateBaseSchema(db *sql.DB) error {
	schema, err := migrationsFS.ReadFile(stateBaseSchemaMigration)
	if err != nil {
		return fmt.Errorf("read state base schema: %w", err)
	}
	if _, err := db.Exec(string(schema)); err != nil {
		return fmt.Errorf("ensure state base schema: %w", err)
	}
	return nil
}

func hasTable(db *sql.DB, table string) (bool, error) {
	var name string
	err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lookup table %s: %w", table, err)
	}
	return true, nil
}

// prepareForkStateBaseline rebases databases created by Resinat fork releases
// onto this branch's migration numbering. The fork numbered endpoints, regex
// filter rules, proxy chaining and default routing as versions 7-11, while
// this branch uses 7-16 for other features and 17-18 for proxy chaining and
// default routing. Such a database would otherwise re-run migrations against
// columns and tables that already exist. Every step is applied once, in order,
// and the version is stamped at the latest so nothing runs twice.
func prepareForkStateBaseline(db *sql.DB, driver migratedb.Driver) error {
	version, dirty, err := driver.Version()
	if err != nil {
		return err
	}
	if dirty || version < stateVersionAddExportTokens || version > forkStateLatestVersion {
		return nil
	}
	// This branch's version 7 creates export_tokens; the fork never had it,
	// and every fork database at version 7+ has the endpoints table.
	hasExportTokens, err := hasTable(db, "export_tokens")
	if err != nil {
		return err
	}
	if hasExportTokens {
		return nil
	}
	hasEndpoints, err := hasTable(db, "endpoints")
	if err != nil {
		return err
	}
	if !hasEndpoints {
		return nil
	}

	// Build the complete rebase plan before touching the database so every
	// step, including the version stamp, commits or rolls back as one unit.
	paths := []string{
		// Versions 7-13 of this branch never shipped in the fork.
		stateMigrationsPath + "/000007_export_tokens.up.sql",
		stateMigrationsPath + "/000008_platforms_add_protocol_filters.up.sql",
		stateMigrationsPath + "/000009_subscriptions_add_clash_fingerprint_policy.up.sql",
		stateMigrationsPath + "/000010_platforms_add_quality_filters.up.sql",
		stateMigrationsPath + "/000011_platforms_add_quality_cloudflare_statuses.up.sql",
		stateMigrationsPath + "/000012_rule_profiles.up.sql",
		stateMigrationsPath + "/000013_subscriptions_add_update_schedule.up.sql",
	}

	// Finish the fork's own steps that the recorded version predates.
	hasEndpointsEnabled, err := hasTableColumn(db, "endpoints", "enabled")
	if err != nil {
		return err
	}
	if !hasEndpointsEnabled {
		paths = append(paths, stateMigrationsPath+"/000015_endpoints_add_enabled.up.sql")
	}
	// Fork version 9 converted legacy regex filters; version 8 and earlier
	// have not run it yet.
	if version < 9 {
		paths = append(paths, stateMigrationsPath+"/000016_platform_regex_filter_rules.up.sql")
	}
	hasChainProxy, err := hasTableColumn(db, "subscriptions", "chain_proxy")
	if err != nil {
		return err
	}
	if !hasChainProxy {
		paths = append(paths, stateMigrationsPath+"/000017_subscription_chain_proxy.up.sql")
	}
	hasDefaultRoutingDisabled, err := hasTableColumn(db, "subscriptions", "default_routing_disabled")
	if err != nil {
		return err
	}
	if !hasDefaultRoutingDisabled {
		paths = append(paths, stateMigrationsPath+"/000018_subscription_default_routing.up.sql")
	}
	return applyMigrationBatch(db, paths, stateLatestVersion)
}

// prepareLegacyCacheBaseline rebases cache databases created by Resinat fork
// releases, where version 3 added chain_proxy to nodes_dynamic and node_latency
// instead of creating node_quality.
func prepareLegacyCacheBaseline(db *sql.DB, driver migratedb.Driver) error {
	version, dirty, err := driver.Version()
	if err != nil {
		return err
	}
	if dirty || version != cacheVersionNodeQuality {
		return nil
	}
	hasNodeQuality, err := hasTable(db, "node_quality")
	if err != nil {
		return err
	}
	if hasNodeQuality {
		return nil
	}
	hasChainProxy, err := hasTableColumn(db, "nodes_dynamic", "chain_proxy")
	if err != nil {
		return err
	}
	if !hasChainProxy {
		return nil
	}
	return applyMigrationBatch(db, []string{
		cacheMigrationsPath + "/000003_node_quality.up.sql",
		cacheMigrationsPath + "/000004_node_quality_scoring_metadata.up.sql",
	}, cacheLatestVersion)
}

type sqlExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func execMigrationFile(db sqlExecer, path string) error {
	stmt, err := migrationsFS.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read migration %s: %w", path, err)
	}
	if _, err := db.Exec(string(stmt)); err != nil {
		return fmt.Errorf("apply migration %s: %w", path, err)
	}
	return nil
}

// applyMigrationBatch applies pre-rebased migrations and stamps the resulting
// version in one SQLite transaction. A failure at any step leaves both the
// schema and schema_migrations untouched, so the next startup can retry from
// the old version instead of encountering half-applied ALTER TABLEs.
func applyMigrationBatch(db *sql.DB, paths []string, version int) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin migration batch version=%d: %w", version, err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, path := range paths {
		if err := execMigrationFile(tx, path); err != nil {
			return err
		}
	}
	// Write the version through the transaction rather than driver.SetVersion:
	// the driver has its own connection, so calling it here would commit the
	// stamp outside this transaction.
	if _, err := tx.Exec(`DELETE FROM schema_migrations`); err != nil {
		return fmt.Errorf("reset migration version: %w", err)
	}
	if _, err := tx.Exec(
		`INSERT INTO schema_migrations (version, dirty) VALUES (?, 0)`,
		version,
	); err != nil {
		return fmt.Errorf("stamp migration version=%d: %w", version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration batch version=%d: %w", version, err)
	}
	return nil
}
