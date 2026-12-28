package aws

// The engine table (R3 spec §4, Appendix A): each family's default
// Telemetry widgets in the console's order, as Database Insights showed
// them on 2026-12-28 and as each widget's "View in metrics" query named
// them. Every Performance Insights name was sent to a real instance of
// its family and accepted (testdata/pi/table-<family>.json).

// cpuLinux is the console's CPU widget on every engine but SQL Server:
// these seven, without total or idle.
var cpuLinux = widget("CPU Utilization", UnitPercent, counters("os.cpuUtilization.steal", "os.cpuUtilization.guest", "os.cpuUtilization.irq",
	"os.cpuUtilization.wait", "os.cpuUtilization.user", "os.cpuUtilization.system",
	"os.cpuUtilization.nice")...)

var (
	freeMemory   = widget("Free Memory", UnitBytes, metric("FreeableMemory", "Average"))
	ioLatency    = widget("IO latency", UnitSeconds, metrics("ReadLatency", "WriteLatency")...)
	ioThroughput = widget("IO throughput", UnitBytesPerSecond,
		metrics("ReadThroughput", "WriteThroughput")...)
	freeStorage = widget("Free storage space", UnitBytes, metric("FreeStorageSpace", "Minimum"))
	network     = widget("Network throughput", UnitBytesPerSecond, counters("os.network.tx", "os.network.rx")...)
	// The console names fixed volumes here that vary by engine and don't
	// follow the instance's; cwdi draws the volumes the instance lists
	// (R3 spec T9).
	readByVolume  = widget("EBS IO read operations by volume", UnitPerSecond, counter("os.diskIO."+volume+".readIOsPS", "avg"))
	writeByVolume = widget("EBS IO write operations by volume", UnitPerSecond, counter("os.diskIO."+volume+".writeIOsPS", "avg"))
)

// rdsStorage is the first eight widgets of RDS PostgreSQL, MySQL and
// MariaDB.
var rdsStorage = []Widget{
	cpuLinux, freeMemory, ioLatency,
	widget("EBS I/O operations", UnitPerSecond, metrics("ReadIOPS", "WriteIOPS")...),
	readByVolume, writeByVolume, ioThroughput, freeStorage,
}

// auroraStorage is Aurora's IO operations, throughput and queue depth.
var auroraStorage = []Widget{
	widget("IO operations", UnitPerSecond, counters("os.diskIO.auroraStorage.readIOsPS", "os.diskIO.auroraStorage.writeIOsPS",
		"os.diskIO.rdstemp.readIOsPS", "os.diskIO.rdstemp.writeIOsPS")...),
	widget("IO throughput", UnitBytesPerSecond, append(counters(
		"os.diskIO.auroraStorage.readThroughput", "os.diskIO.auroraStorage.writeThroughput"),
		kilobytes("os.diskIO.rdstemp.readKbPS", "os.diskIO.rdstemp.writeKbPS")...)...),
	widget("IO disk queue depth", UnitCount, counters("os.diskIO.auroraStorage.diskQueueDepth", "os.diskIO.rdstemp.avgQueueLen")...),
}

// PostgreSQL's widgets, shared by RDS and Aurora.
var (
	pgMaxXactIDs = widget("Vacuum: Max used transaction IDs", UnitCount,
		counter("db.Transactions.max_used_xact_ids", "max"))
	pgIdleInXact = widget("Max time idle in transaction", UnitSeconds,
		counter("db.state.idle_in_transaction_max_time", "max"))
	pgTail = []Widget{
		widget("Tuples: DML", UnitPerSecond, counters("db.SQL.tup_deleted", "db.SQL.tup_updated", "db.SQL.tup_inserted")...),
		widget("Tuples: Reads", UnitPerSecond, counters("db.SQL.tup_returned", "db.SQL.tup_fetched")...),
		widget("Transactions", UnitPerSecond, counters("db.Transactions.xact_commit", "db.Transactions.xact_rollback")...),
		widget("Transaction in progress", UnitCount, counters("db.Transactions.blocked_transactions", "db.Transactions.active_transactions")...),
		widget("IO cache vs. disk reads", UnitPerSecond, counters("db.IO.blks_read", "db.Cache.blks_hit")...),
		widget("Deadlocks", UnitPerMinute, counter("db.Concurrency.deadlocks", "avg")),
	}
)

// MySQL's widgets, shared by RDS MySQL, MariaDB and Aurora MySQL.
var (
	myConnections = widget("Connection Utilization", UnitCount, counter("db.Users.Threads_connected", "avg"))
	mySessions    = widget("Sessions", UnitCount, metric("DBLoad", "Average"),
		counter("db.Users.Threads_running", "avg"), counter("db.Users.Aborted_clients", "avg"))
	myLogins  = widget("Logins", UnitCount, counters("db.Users.Connections", "db.Users.Aborted_connects")...)
	myHistory = widget("InnoDB history list length", UnitCount,
		counter("db.Transactions.trx_rseg_history_len", "avg"))
	myQueries = widget("Queries", UnitPerSecond, counter("db.SQL.Queries", "avg"))
	myDML     = widget("DML", UnitPerSecond, counters("db.SQL.Innodb_rows_deleted", "db.SQL.Innodb_rows_updated", "db.SQL.Innodb_rows_inserted")...)
	mySelect  = widget("Select throughput", UnitPerSecond, counter("db.SQL.Com_select", "avg"))
	myLocks   = []Widget{
		widget("Active transactions vs. locks", UnitCount, counters("db.Transactions.active_transactions", "db.Locks.innodb_row_lock_waits")...),
		widget("Buffer pool hit ratio", UnitPercent, counter("db.Cache.innoDB_buffer_pool_hit_rate", "avg")),
		widget("IO cache vs. disk reads", UnitCount, counters("db.Cache.Innodb_buffer_pool_reads", "db.Cache.innoDB_buffer_pool_hits")...),
		widget("Row lock time", UnitMilliseconds, counter("db.Locks.Innodb_row_lock_time", "avg")),
		widget("Deadlocks", UnitPerMinute, counter("db.Locks.innodb_deadlocks", "avg")),
	}
)

// mysqlWidgets is RDS MySQL's and MariaDB's.
var mysqlWidgets = join(rdsStorage, []Widget{
	network, myConnections, mySessions, myLogins, myHistory, myQueries, myDML, mySelect,
}, myLocks, []Widget{
	widget("Swap space usage", UnitBytes, metric("SwapUsage", "Average")),
	widget("Bin log disk usage", UnitBytes, metric("BinLogDiskUsage", "Average")),
})

// engineWidgets is the engine table, by telemetryFamily.
var engineWidgets = map[string][]Widget{
	"postgres": join(rdsStorage, []Widget{
		pgMaxXactIDs, pgIdleInXact, network,
		widget("Connection Utilization", UnitCount, counter("db.User.numbackends", "avg")),
		widget("Sessions", UnitCount, counters("db.state.idle_in_transaction_aborted_count", "db.state.idle_in_transaction_count",
			"db.state.idle_count", "db.state.active_count")...),
	}, pgTail),
	"aurora-postgresql": join([]Widget{
		cpuLinux, freeMemory,
		widget("I/O Latency", UnitMilliseconds, append([]SeriesSpec{metric("CommitLatency", "Average")},
			counters("os.diskIO.readLatency", "os.diskIO.writeLatency", "os.diskIO.await")...)...),
	}, auroraStorage, []Widget{
		pgMaxXactIDs, pgIdleInXact, network,
		widget("Connection Utilization", UnitCount, counter("db.User.numbackends", "max")),
		widget("Sessions", UnitCount, metric("DBLoad", "Average"),
			counter("db.state.idle_in_transaction_aborted_count", "avg"),
			counter("db.state.idle_in_transaction_count", "avg")),
		widget("Queries", UnitPerSecond, counters("db.SQL.queries_started", "db.SQL.queries_finished")...),
	}, pgTail),
	"mysql":   mysqlWidgets,
	"mariadb": mysqlWidgets,
	"aurora-mysql": join([]Widget{
		cpuLinux, freeMemory,
		widget("Out of Memory Kills", UnitCount, counter("os.memory.outOfMemoryKillCount", "avg")),
		widget("I/O Latency", UnitMilliseconds, counters("os.diskIO.auroraStorage.readLatency", "os.diskIO.auroraStorage.writeLatency",
			"os.diskIO.rdstemp.await")...),
	}, auroraStorage, []Widget{
		network, myConnections, mySessions, myLogins, myHistory, myQueries,
		widget("Query latency", UnitMilliseconds, metrics("SelectLatency", "InsertLatency", "UpdateLatency", "DeleteLatency",
			"CommitLatency", "DMLLatency", "DDLLatency")...),
		widget("Query throughput", UnitPerSecond, metrics("SelectThroughput", "InsertThroughput", "UpdateThroughput", "DeleteThroughput",
			"CommitThroughput", "DMLThroughput", "DDLThroughput")...),
		myDML,
	}, myLocks),
	"oracle": {
		cpuLinux, freeMemory, ioLatency,
		// Oracle's, unlike the others', reads Performance Insights, with no
		// volume part; the instance doesn't list these names, and AWS
		// answers them.
		widget("EBS I/O operations", UnitPerSecond, counters("os.diskIO.readIOsPS", "os.diskIO.writeIOsPS")...),
		readByVolume, writeByVolume, ioThroughput, freeStorage, network,
		widget("Connections", UnitCount, metric("DatabaseConnections", "Average")),
		widget("Logons", UnitPerSecond, counter("db.User.logons cumulative", "avg")),
		widget("Redo size", UnitBytesPerSecond, counter("db.Redo.redo size", "avg")),
		widget("Swap space usage", UnitBytes, kilobytes("os.swap.total", "os.swap.free", "os.swap.cached")...),
		widget("Swapping", UnitBytes, kilobytes("os.swap.in", "os.swap.out")...),
	},
	"sqlserver": {
		widget("CPU Utilization", UnitPercent, counters("os.cpuUtilization.kern", "os.cpuUtilization.user")...),
		widget("Free memory available", UnitBytes, kilobytes("os.memory.physAvailKb")...),
		ioLatency,
		widget("IO operations", UnitPerSecond, counters("os.disks.rdCountPS", "os.disks.wrCountPS")...),
		widget("IO throughput", UnitBytesPerSecond, counters("os.disks.rdBytesPS", "os.disks.wrBytesPS")...),
		freeStorage,
		widget("Network throughput", UnitBytesPerSecond, counters("os.network.rdBytesPS", "os.network.wrBytesPS")...),
		widget("Connection Utilization", UnitCount, counter("db.General Statistics.User Connections", "avg")),
		widget("Batch requests", UnitPerSecond, counter("db.SQL Statistics.Batch Requests", "avg")),
		widget("Stored procedure compilations", UnitPerSecond, counters("db.SQL Statistics.SQL Re-Compilations", "db.SQL Statistics.SQL Compilations")...),
		widget("Transaction in progress", UnitCount, counter("db.Databases.Active Transactions (_Total)", "avg")),
		widget("Processes blocked", UnitCount, counter("db.General Statistics.Processes blocked", "avg")),
		widget("Deadlocks", UnitPerSecond, counter("db.Locks.Number of Deadlocks (_Total)", "avg")),
	},
}

// join is the table's lists one after another, in a new slice.
func join(lists ...[]Widget) []Widget {
	var out []Widget
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}
