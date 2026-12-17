package operations

import (
	"crypto/rand"
	"database/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"net/url"
	"os"
	"testing"
)

func testDSN(t *testing.T) string {
	t.Helper()
	const key = "PRAXIS_TEST_POSTGRES_DSN"
	raw := os.Getenv(key)
	if raw == "" {
		t.Skip("set PRAXIS_TEST_POSTGRES_DSN for PostgreSQL integration tests")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("invalid test PostgreSQL URL")
	}
	db, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatal(err)
	}
	schema := "test_" + rand.Text()
	if _, err = db.Exec("CREATE SCHEMA " + schema); err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer db.Close()
		if _, err := db.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}
