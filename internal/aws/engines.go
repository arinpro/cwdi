package aws

// Engine says how Performance Insights groups an engine's SQL (spec AC11).
type Engine struct {
	// Name is the RDS engine name, such as "aurora-postgresql".
	Name string
	// TopSQLGroup is the dimension group top SQL is grouped by.
	TopSQLGroup string
	// SQLTextLimit is the most bytes of a statement Performance Insights
	// keeps for this engine, or 0 when it isn't fixed or not documented. A
	// text that ends at this limit, or within a multibyte character of it,
	// is marked truncated (spec AC13).
	SQLTextLimit int
}

// sqlTextLimits are the fixed limits AWS gives on "Accessing more SQL text
// in the Performance Insights dashboard":
// https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/USER_PerfInsights.UsingDashboard.SQLTextSize.html
// Oracle 1,000 bytes and MySQL 4,096. These figures were taken from
// search summaries of that page, which didn't load here; confirm them
// against the page when it changes. PostgreSQL's limit is
// track_activity_query_size, set per instance, so it isn't fixed, and no
// fixed figure was found for SQL Server or MariaDB: those engines rely on
// Performance Insights reporting AVAILABLE_PARTIAL_DATA.
var sqlTextLimits = map[string]int{
	"mysql": 4096, "aurora-mysql": 4096,
	"oracle-ee": 1000, "oracle-se2": 1000, "oracle-ee-cdb": 1000, "oracle-se2-cdb": 1000,
	"custom-oracle-ee": 1000, "custom-oracle-ee-cdb": 1000,
}

// engines lists every engine cwdi supports (spec AC3): all that
// Performance Insights supports except DocumentDB.
var engines = func() map[string]Engine {
	names := []string{
		"aurora-postgresql", "aurora-mysql", "postgres", "mysql", "mariadb",
		"oracle-ee", "oracle-se2", "oracle-ee-cdb", "oracle-se2-cdb",
		"sqlserver-ee", "sqlserver-se", "sqlserver-ex", "sqlserver-web",
		"custom-oracle-ee", "custom-oracle-ee-cdb", "custom-sqlserver-ee", "custom-sqlserver-se", "custom-sqlserver-web",
	}
	m := make(map[string]Engine, len(names))
	for _, n := range names {
		m[n] = Engine{Name: n, TopSQLGroup: "db.sql_tokenized", SQLTextLimit: sqlTextLimits[n]}
	}
	return m
}()

// EngineFor returns the engine named by RDS, and false when cwdi doesn't
// support it.
func EngineFor(name string) (Engine, bool) {
	e, ok := engines[name]
	return e, ok
}
