package databasehost

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	ormdialect "github.com/domainry/domainry-orm/dialect"
	ormdriver "github.com/domainry/domainry-orm/driver"
	ormmysql "github.com/domainry/domainry-orm/mysql"
	ormpostgres "github.com/domainry/domainry-orm/postgres"
	ormsqlite "github.com/domainry/domainry-orm/sqlite"
	mysqldriver "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

type Config struct {
	Driver     string
	DSN        string
	Schema     string
	SQLitePath string
}

func ConfigFromEnvironment() (Config, error) {
	if strings.ToLower(environment("DATABASE_DRIVER", "postgres")) != "postgres" {
		return Config{}, errors.New("DATABASE_DRIVER must be postgres")
	}
	if strings.TrimSpace(os.Getenv("APP_DB_PATH")) != "" {
		return Config{}, errors.New("APP_DB_PATH is unsupported; configure DATABASE_DSN")
	}
	config := Config{
		Driver: "postgres",
		DSN:    strings.TrimSpace(os.Getenv("DATABASE_DSN")),
		Schema: environment("DATABASE_SCHEMA", "public"),
	}
	if config.DSN == "" {
		return Config{}, errors.New("DATABASE_DSN is required for PostgreSQL")
	}
	return config, nil
}

type Host struct {
	database *sql.DB
	profile  ormdriver.Profile
	renderer ormdialect.Renderer
	driver   string
	schema   string
}

func Open(ctx context.Context, config Config) (*Host, error) {
	profile, sqlDriver, dsn, filePath, err := resolveConnection(config)
	if ctx == nil || err != nil {
		return nil, errors.New("database configuration is invalid")
	}
	rendererDriver := config.Driver
	if rendererDriver == "tidb" {
		rendererDriver = "mysql"
	}
	renderer, err := ormdialect.ParseRenderer(rendererDriver, config.Schema, "")
	if err != nil {
		return nil, errors.New("database dialect is invalid")
	}
	database, err := sql.Open(sqlDriver, dsn)
	if err != nil {
		return nil, errors.New("open database")
	}
	if config.Driver == "sqlite" {
		database.SetMaxOpenConns(1)
	} else {
		database.SetMaxOpenConns(20)
		database.SetMaxIdleConns(5)
		database.SetConnMaxLifetime(30 * time.Minute)
	}
	pingContext, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if database.PingContext(pingContext) != nil || verifyDatabaseEngine(pingContext, database, config.Driver) != nil {
		_ = database.Close()
		return nil, errors.New("connect database")
	}
	if filePath != "" && os.Chmod(filePath, 0o600) != nil {
		_ = database.Close()
		return nil, errors.New("secure SQLite database")
	}
	return &Host{database: database, profile: profile, renderer: renderer, driver: config.Driver, schema: config.Schema}, nil
}

func (host *Host) Close() error {
	if host == nil || host.database == nil {
		return nil
	}
	return host.database.Close()
}

func (host *Host) Ping(ctx context.Context) error {
	if host == nil || host.database == nil || ctx == nil {
		return errors.New("database is unavailable")
	}
	if err := host.database.PingContext(ctx); err != nil {
		return errors.New("database is unavailable")
	}
	return nil
}

func (host *Host) Database() *sql.DB             { return host.database }
func (host *Host) Profile() ormdriver.Profile    { return host.profile }
func (host *Host) Renderer() ormdialect.Renderer { return host.renderer }
func (host *Host) Driver() string                { return host.driver }
func (host *Host) Schema() string                { return host.schema }

func resolveConnection(config Config) (ormdriver.Profile, string, string, string, error) {
	switch config.Driver {
	case "sqlite":
		absolute, err := secureSQLitePath(config.SQLitePath)
		if err != nil {
			return nil, "", "", "", err
		}
		dsn := (&url.URL{Scheme: "file", Path: absolute}).String() + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
		return ormsqlite.NewProfile(), "sqlite", dsn, absolute, nil
	case "postgres":
		return ormpostgres.NewProfile(), "pgx", config.DSN, "", nil
	case "mysql":
		return ormmysql.NewProfile(), "mysql", config.DSN, "", nil
	case "tidb":
		dsn, err := tiDBDSN(config.DSN)
		if err != nil {
			return nil, "", "", "", err
		}
		return newTiDBProfile(), "mysql", dsn, "", nil
	default:
		return nil, "", "", "", errors.New("database driver is unsupported")
	}
}

type tidbProfile struct{ ormmysql.Profile }

func newTiDBProfile() tidbProfile { return tidbProfile{Profile: ormmysql.NewProfile()} }

func (tidbProfile) BeginWrite(ctx context.Context, database *sql.DB) (ormdriver.Transaction, error) {
	transaction, err := database.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	return ormdriver.StandardTransaction{Tx: transaction}, nil
}

func tiDBDSN(value string) (string, error) {
	config, err := mysqldriver.ParseDSN(strings.TrimSpace(value))
	if err != nil {
		return "", errors.New("DATABASE_DSN is not a valid TiDB DSN")
	}
	if config.Params == nil {
		config.Params = make(map[string]string)
	}
	for key := range config.Params {
		if strings.EqualFold(key, "tidb_skip_isolation_level_check") {
			return "", errors.New("TiDB isolation checks cannot be disabled")
		}
		if strings.EqualFold(key, "tidb_txn_mode") {
			delete(config.Params, key)
		}
	}
	config.Params["tidb_txn_mode"] = "'pessimistic'"
	return config.FormatDSN(), nil
}

func verifyDatabaseEngine(ctx context.Context, database *sql.DB, driver string) error {
	if driver != "mysql" && driver != "tidb" {
		return nil
	}
	var version string
	if database.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version) != nil {
		return errors.New("verify database engine")
	}
	isTiDB := strings.Contains(strings.ToLower(version), "tidb")
	if driver == "tidb" && !isTiDB || driver == "mysql" && isTiDB {
		return errors.New("database engine does not match DATABASE_DRIVER")
	}
	return nil
}

func secureSQLitePath(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", errors.New("APP_DB_PATH is required")
	}
	absolute, err := filepath.Abs(value)
	if err != nil {
		return "", errors.New("APP_DB_PATH is invalid")
	}
	parent := filepath.Dir(absolute)
	if err = os.MkdirAll(parent, 0o700); err != nil {
		return "", errors.New("create SQLite directory")
	}
	parentInfo, err := os.Lstat(parent)
	if err != nil || !parentInfo.IsDir() || parentInfo.Mode()&os.ModeSymlink != 0 || parentInfo.Mode().Perm()&0o022 != 0 {
		return "", errors.New("SQLite directory is unsafe")
	}
	info, err := os.Lstat(absolute)
	if errors.Is(err, os.ErrNotExist) {
		file, createErr := os.OpenFile(absolute, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if createErr != nil {
			return "", errors.New("create SQLite database")
		}
		_ = file.Close()
		info, err = os.Lstat(absolute)
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o077 != 0 {
		return "", errors.New("SQLite database is unsafe")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Nlink != 1 {
		return "", errors.New("SQLite database must have exactly one link")
	}
	return absolute, nil
}

func environment(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
