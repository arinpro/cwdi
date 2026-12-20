package aws

// Engine says how Performance Insights groups an engine's SQL (spec AC11)
// and which SQL statistics it reports (R1b B11).
type Engine struct {
	// Name is the RDS engine name, such as "aurora-postgresql".
	Name string
	// TopSQLGroup is the dimension group top SQL is grouped by.
	TopSQLGroup string
	// Stats names the engine's statistics.
	Stats StatNames
}

// StatNames are an engine's digest-level SQL statistics, as Performance
// Insights names them in AdditionalMetrics, without the ".avg" statistic
// function. An empty name means the engine has no such statistic.
type StatNames struct {
	// Calls is calls per second.
	Calls string
	// Rows is rows per second.
	Rows string
	// Latency is the average latency per call, in milliseconds.
	Latency string
}

// The statistics of each engine family, from AWS's per-engine SQL
// statistics pages (R1b open question 2). MySQL has no single rows
// statistic; cwdi shows rows examined, what makes a statement costly.
var (
	postgresStats = StatNames{
		Calls: "db.sql_tokenized.stats.calls_per_sec", Rows: "db.sql_tokenized.stats.rows_per_sec",
		Latency: "db.sql_tokenized.stats.avg_latency_per_call",
	}
	mysqlStats = StatNames{
		Calls: "db.sql_tokenized.stats.count_star_per_sec", Rows: "db.sql_tokenized.stats.sum_rows_examined_per_sec",
		Latency: "db.sql_tokenized.stats.sum_timer_wait_per_call",
	}
	oracleStats = StatNames{
		Calls: "db.sql_tokenized.stats.executions_per_sec", Rows: "db.sql_tokenized.stats.rows_processed_per_sec",
		Latency: "db.sql_tokenized.stats.elapsed_time_per_exec",
	}
	sqlserverStats = StatNames{
		Calls: "db.sql_tokenized.stats.execution_count_per_sec", Rows: "db.sql_tokenized.stats.total_rows_per_sec",
		Latency: "db.sql_tokenized.stats.total_elapsed_time_per_call",
	}
)

// engines lists every engine cwdi supports (spec AC3): all that
// Performance Insights supports except DocumentDB.
var engines = func() map[string]Engine {
	families := []struct {
		stats StatNames
		names []string
	}{
		{postgresStats, []string{"aurora-postgresql", "postgres"}},
		{mysqlStats, []string{"aurora-mysql", "mysql", "mariadb"}},
		{oracleStats, []string{"oracle-ee", "oracle-se2", "oracle-ee-cdb", "oracle-se2-cdb", "custom-oracle-ee", "custom-oracle-ee-cdb"}},
		{sqlserverStats, []string{
			"sqlserver-ee", "sqlserver-se", "sqlserver-ex", "sqlserver-web",
			"custom-sqlserver-ee", "custom-sqlserver-se", "custom-sqlserver-web",
		}},
	}
	m := map[string]Engine{}
	for _, f := range families {
		for _, n := range f.names {
			m[n] = Engine{Name: n, TopSQLGroup: "db.sql_tokenized", Stats: f.stats}
		}
	}
	return m
}()

// EngineFor returns the engine named by RDS, and false when cwdi doesn't
// support it.
func EngineFor(name string) (Engine, bool) {
	e, ok := engines[name]
	return e, ok
}
