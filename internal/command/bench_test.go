package command

import (
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/mirai-cmd/go-redis-clone/internal/store"
)

// Run with:
//   go test -bench . -benchmem ./internal/command/
//   go test -bench Parallel -cpuprofile cpu.out ./internal/command/ && go tool pprof -top cpu.out

func benchExecutors(b *testing.B, fn func(b *testing.B, exec Executor)) {
	b.Run("mutex", func(b *testing.B) {
		fn(b, NewEngine(store.NewStore(1<<20), nil))
	})
	b.Run("loop", func(b *testing.B) {
		l := NewLoop(NewEngine(store.NewStore(1<<20), nil))
		defer l.Close()
		fn(b, l)
	})
}

// One client: measures per-command overhead (latency) with no contention.
func BenchmarkSetGetSerial(b *testing.B) {
	benchExecutors(b, func(b *testing.B, exec Executor) {
		set, get := []string{"SET", "k", "v"}, []string{"GET", "k"}
		for b.Loop() {
			exec.Execute(set)
			exec.Execute(get)
		}
	})
}

// Many clients at once: measures throughput under contention.
func BenchmarkSetGetParallel(b *testing.B) {
	benchExecutors(b, func(b *testing.B, exec Executor) {
		var id atomic.Int64
		b.RunParallel(func(pb *testing.PB) {
			key := "key-" + strconv.FormatInt(id.Add(1), 10)
			set, get := []string{"SET", key, "v"}, []string{"GET", key}
			for pb.Next() {
				exec.Execute(set)
				exec.Execute(get)
			}
		})
	})
}

// The same key from every goroutine: the worst case for contention.
func BenchmarkIncrHotKeyParallel(b *testing.B) {
	benchExecutors(b, func(b *testing.B, exec Executor) {
		incr := []string{"INCR", "hot"}
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				exec.Execute(incr)
			}
		})
	})
}
