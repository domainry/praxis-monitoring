package operations

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"testing"
)

func TestConcurrentTargetRevision(t *testing.T) {
	db, err := sql.Open("pgx", testDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	const writers = 16
	start := make(chan struct{})
	results := make(chan error, writers)
	for i := range writers {
		go func() {
			<-start
			_, err := store.ExecuteDataControl(context.Background(), "tenant", "admin", "cmd-"+strconv.Itoa(i), "pause", "target", 1, 0)
			results <- err
		}()
	}
	close(start)
	successes := 0
	for range writers {
		if err := <-results; err == nil {
			successes++
		} else if !errors.Is(err, ErrConflict) {
			t.Error(err)
		}
	}
	if successes != 1 {
		t.Fatalf("same revision accepted %d times", successes)
	}
}
