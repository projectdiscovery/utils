package batcher

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Append must not block forever when other Append calls fill the buffer again
// before it can use the space of the flush it asked for. There is no flush
// interval here, so nothing but Append can ask for a flush.
func TestBatcherConcurrentAppend(t *testing.T) {
	const workers, perWorker = 8, 500

	tests := map[string][]BatcherOption[int]{
		"capacity 1":        {WithMaxCapacity[int](1)},
		"capacity 10":       {WithMaxCapacity[int](10)},
		"with a size limit": {WithMaxCapacity[int](1), WithMaxSize[int](8)}, // one int
	}
	for name, options := range tests {
		t.Run(name, func(t *testing.T) {
			seen := make(map[int]int) // only the batcher goroutine writes it
			b := New(append(options, WithFlushCallback(func(items []int) {
				for _, item := range items {
					seen[item]++
				}
			}))...)
			b.Run()

			var wg sync.WaitGroup
			for worker := range workers {
				wg.Go(func() {
					for i := range perWorker {
						b.Append(worker*perWorker + i)
					}
				})
			}
			appended := make(chan struct{})
			go func() {
				wg.Wait()
				close(appended)
			}()

			select {
			case <-appended:
			case <-time.After(10 * time.Second):
				t.Fatal("Append is blocked")
			}
			b.Stop()
			b.WaitDone()

			require.Len(t, seen, workers*perWorker)
			for item, count := range seen {
				require.Equal(t, 1, count, "item %d", item)
			}
		})
	}
}
