package httputil

import (
	"sync"
	"testing"
)

func TestBodyMemoryBudgetConcurrentReservations(t *testing.T) {
	budget := NewBodyMemoryBudget(10)
	release1, ok := budget.TryReserve(6)
	if !ok {
		t.Fatal("first reservation should succeed")
	}
	if _, ok := budget.TryReserve(5); ok {
		t.Fatal("over-limit reservation should fail")
	}

	var wg sync.WaitGroup
	results := make(chan func(), 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if release, ok := budget.TryReserve(4); ok {
				results <- release
			}
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	for release := range results {
		successes++
		release()
	}
	if successes != 1 {
		t.Fatalf("expected exactly one 4-byte reservation while 6 bytes held, got %d", successes)
	}
	if budget.Used() != 6 {
		t.Fatalf("expected 6 bytes held, got %d", budget.Used())
	}

	release1()
	release1()
	if budget.Used() != 0 {
		t.Fatalf("expected all bytes released, got %d", budget.Used())
	}
}
