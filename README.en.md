# Waline Data Import Tool

A powerful data migration tool for the Waline comment system, supporting imports to **TiDB** and **Neon (PostgreSQL)** databases. Written in Go with a modular architecture, supporting cross-platform compilation.

> Only supports importing from JSON files exported by Waline to TiDB or Neon databases.

## Features

- ✅ **Multi-Database Support** — Supports TiDB/MySQL and Neon/PostgreSQL
- ✅ **Complete Data Import** — Imports all data from Users, Comments, and Counter tables
- ✅ **Intelligent Relationship Mapping** — Automatically maps Comment's `pid`/`rid` from ObjectID to auto-increment IDs
- ✅ **User Association** — Automatically associates Comments and Users through email field
- ✅ **Data Safety** — Automatically clears existing data before import, requires user confirmation
- ✅ **Transaction Support** — Uses transactions for each table to ensure data consistency
- ✅ **TLS/Encrypted Connection** — Dual support for TiDB CA certificates and Neon sslmode
- ✅ **Detailed Logging** — Separates regular logs and error logs
- ✅ **Progress Feedback** — Real-time import progress output
- ✅ **Cross-Platform Compilation** — Windows, Linux, macOS, and multi-architecture support
- ✅ **Modular Architecture** — Adapter pattern for easy extension to new databases

## Prerequisites

1. **Go Environment** — Go 1.20+
2. **Database** — TiDB or Neon PostgreSQL
3. **JSON Data** — `waline.json` exported from Waline
4. **Table Structure** — Create tables using the corresponding SQL file

| Database | Script File | Config File |
|----------|-------------|-------------|
| TiDB | `waline-tidb.sql` | `waline-tidb.ini` |
| Neon | `waline-neon.sql` | `waline-neon.ini` |

## Quick Start

### 1. Clone or Obtain Source Code

```bash
cd waline-tidb  # Project root directory
```

### 2. Install Dependencies

```bash
go mod download
```

### 3. Build the Tool

```bash
# macOS/Linux
go build -o waline-data-import-tool main.go adapter.go tidb_adapter.go neon_adapter.go

# Windows
go build -o waline-data-import-tool.exe main.go adapter.go tidb_adapter.go neon_adapter.go
```

### 4. Configure Database Connection

#### TiDB Configuration (`waline-tidb.ini`)

```ini
[tidb]
host=xxxx.eu-xxxx-1.prod.aws.tidbcloud.com
port=4000
user=xxxx.root
password=<PASSWORD>
database=waline
ca=/etc/ssl/cert.pem
```

#### Neon Configuration (`waline-neon.ini`)

```ini
[neon]
host=ep-xxxx-dew-xxxx-pooler.c-4.us-east-1.aws.neon.tech
port=5432
user=neondb_owner
password=<PASSWORD>
database=neondb
sslmode=require
```

### 5. Run Import

```bash
# TiDB import (auto-detect)
./waline-data-import-tool -f ./waline.json -c ./waline-tidb.ini

# Neon import (auto-detect)
./waline-data-import-tool -f ./waline.json -c ./waline-neon.ini

# Explicitly specify database type
./waline-data-import-tool -f ./waline.json -c ./waline-tidb.ini -d tidb
./waline-data-import-tool -f ./waline.json -c ./waline-neon.ini -d neon

# View help
./waline-data-import-tool -h

# View version
./waline-data-import-tool -v
```

After running, the program will show a confirmation prompt. Type `y` to start the import.

## Cross-Compilation

```bash
# Linux amd64
GOOS=linux GOARCH=amd64 go build -o waline-data-import-tool-linux main.go adapter.go tidb_adapter.go neon_adapter.go

# Linux arm64
GOOS=linux GOARCH=arm64 go build -o waline-data-import-tool-arm64 main.go adapter.go tidb_adapter.go neon_adapter.go

# macOS Intel
GOOS=darwin GOARCH=amd64 go build -o waline-data-import-tool-darwin-amd64 main.go adapter.go tidb_adapter.go neon_adapter.go

# macOS Apple Silicon
GOOS=darwin GOARCH=arm64 go build -o waline-data-import-tool-darwin-arm64 main.go adapter.go tidb_adapter.go neon_adapter.go

# Windows
GOOS=windows GOARCH=amd64 go build -o waline-data-import-tool.exe main.go adapter.go tidb_adapter.go neon_adapter.go
```

> Tip: You can also download compiled binary files directly from the releases page.

## Database Feature Comparison

| Feature | TiDB | Neon |
|---------|------|------|
| **Driver Package** | `github.com/go-sql-driver/mysql` | `github.com/jackc/pgx/v5` |
| **Connection String** | TCP DSN | PostgreSQL URL |
| **Auto-Increment ID** | `AUTO_INCREMENT` | `SEQUENCE` |
| **Encrypted Connection** | TLS CA Certificate | `sslmode=require` |
| **Parameter Placeholder** | `?` | `$1, $2, ...` |
| **Table Name Case** | Lowercase by default | Lowercase by default |
| **Column Name Quotes** | `` `column` `` | `"column"` |

## FAQ

### TiDB

**Q: Connection fails with "insecure transport" error**

A: TiDB Cloud only accepts secure connections. Configure the CA certificate:
1. Download the CA file from TiDB Cloud console
2. Update `ca=/path/to/ca.pem` in `waline-tidb.ini`
3. Ensure the file path is correct and readable

**Q: Import fails halfway through**

A: Check:
1. Network connection to TiDB
2. Database storage space
3. Error log: `waline-tidb-import-err.log`

### Neon

**Q: Connection fails with SCRAM-SHA-256 error**

A: Use pgx driver (v5.8.0+) instead of lib/pq. The tool automatically uses pgx now.

**Q: Authentication fails**

A: Verify:
1. Username and password are correct
2. Password doesn't contain special characters that need URL encoding
3. Consider resetting the password on Neon dashboard

### General

**Q: Will data be duplicated if import is run again?**

A: No. Before each import, the tool clears all three tables and then imports new data. No duplicates will occur.

**Q: The `like` column in Comment reports an error**

A: In PostgreSQL, `like` is a keyword and must be quoted with double quotes. The tool handles this automatically.

**Q: Import stops midway, progress freezes**

A: Check:
1. Network connectivity
2. Database storage space
3. Error log file (`waline-tidb-import-err.log` or `waline-neon-import-err.log`)

**Q: pid/rid mapping failed, both columns are NULL in Comment**

A: Normal. Some comments may have pid/rid pointing to non-existent ObjectIDs, which are set to NULL. You can manually fix these after import.

**Q: How to do incremental imports?**

A: Current version doesn't support incremental imports; it always clears and reimports all data. For incremental import, you can modify the `ClearAllTables()` function or comment out the clearing logic.

## Log File Documentation

The import process generates two log files:

- **Main Log** (e.g., `waline-tidb-import.log`)
  - INFO level messages
  - Import progress and statistics
  - Important event records

- **Error Log** (e.g., `waline-tidb-import-err.log`)
  - Detailed information for each failed import
  - Error record data (useful for debugging)

## Code Architecture

```
main.go              - Main program entry, handles CLI and data flow
adapter.go           - DatabaseAdapter interface definition
tidb_adapter.go      - TiDB/MySQL implementation
neon_adapter.go      - Neon PostgreSQL implementation
```

### Extending to New Databases

1. Create `xxx_adapter.go`
2. Implement the `DatabaseAdapter` interface
3. Add `createXxxAdapter()` function in `main.go`
4. Override `GetLogPrefix()` and `GetDatabaseType()` methods

## Performance Reference

Based on actual import results with a 260KB JSON file (TiDB):

- **Users**: 26 records, 100% success rate, ~8.6 seconds
- **Comments**: 477 records, 100% success rate, ~2m21s (including pid/rid mapping)
- **Counter**: 577 records, 100% success rate, ~2m56s
- **Total Duration**: ~5m26s

> Note: Performance likely depends on network bandwidth. Please test in your environment.

## License

MIT

## Author

- elkan1788 © 2026

## Changelog

### v2.0.0 (Current Version)
- ✨ Added Neon PostgreSQL support
- 🏗️ Refactored to modular adapter architecture
- 📝 Complete multi-database configuration documentation
- 🚀 Improved error handling and logging
- 🔧 Automatic database type detection
- 🔄 Switched to pgx driver for better SCRAM-SHA-256 support

### v1.0.0
- ✅ TiDB/MySQL import functionality
- ✅ Comment pid/rid mapping
- ✅ Email-based user association
- ✅ Data clearing and confirmation
