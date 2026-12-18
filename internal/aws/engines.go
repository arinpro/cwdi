package aws

// Engine says how Performance Insights groups an engine's SQL (spec AC11).
type Engine struct {
	// Name is the RDS engine name, such as "aurora-postgresql".
	Name string
	// TopSQLGroup is the dimension group top SQL is grouped by.
	TopSQLGroup string
	// TextGroup is the dimension group GetDimensionKeyDetails serves full
	// SQL text for (the M2 spike confirmed only db.sql works).
	TextGroup string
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
		m[n] = Engine{Name: n, TopSQLGroup: "db.sql_tokenized", TextGroup: "db.sql"}
	}
	return m
}()

// EngineFor returns the engine named by RDS, and false when cwdi doesn't
// support it.
func EngineFor(name string) (Engine, bool) {
	e, ok := engines[name]
	return e, ok
}
