package command

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mirai-cmd/go-redis-clone/internal/aof"
	"github.com/mirai-cmd/go-redis-clone/internal/resp"
	"github.com/mirai-cmd/go-redis-clone/internal/store"
)

func newTestEngine() *Engine {
	return NewEngine(store.NewStore(1000), nil)
}

// cmd lets tests write cmd("SET k v") instead of []string{"SET", "k", "v"}.
func cmd(s string) []string { return strings.Fields(s) }

func TestCommands(t *testing.T) {
	tests := []struct {
		name  string
		setup []string // commands run first, replies ignored
		cmd   string
		want  resp.Value
	}{
		{name: "ping", cmd: "PING", want: resp.SimpleString("PONG")},
		{name: "lowercase works", cmd: "ping", want: resp.SimpleString("PONG")},
		{name: "unknown", cmd: "FOO bar", want: resp.Error("ERR unknown command 'FOO'")},
		{name: "bad arity", cmd: "GET", want: resp.Error("ERR wrong number of arguments for 'get' command")},
		{name: "bad arity exact", cmd: "GET a b", want: resp.Error("ERR wrong number of arguments for 'get' command")},

		{name: "set get", setup: []string{"SET k v"}, cmd: "GET k", want: resp.BulkString("v")},
		{name: "get missing", cmd: "GET nope", want: resp.Null()},
		{name: "set nx on existing", setup: []string{"SET k v"}, cmd: "SET k w NX", want: resp.Null()},
		{name: "set nx on missing", cmd: "SET k w NX", want: resp.OK()},
		{name: "set xx on missing", cmd: "SET k w XX", want: resp.Null()},
		{name: "set ex sets ttl", setup: []string{"SET k v EX 100"}, cmd: "TTL k", want: resp.Integer(100)},
		{name: "set clears ttl", setup: []string{"SET k v EX 100", "SET k v"}, cmd: "TTL k", want: resp.Integer(-1)},
		{name: "set bad option", cmd: "SET k v FOO", want: resp.Error("ERR syntax error")},
		{name: "set nx and xx", cmd: "SET k v NX XX", want: resp.Error("ERR syntax error")},
		{name: "set ex missing value", cmd: "SET k v EX", want: resp.Error("ERR syntax error")},
		{name: "set ex not number", cmd: "SET k v EX abc", want: resp.Error("ERR value is not an integer or out of range")},
		{name: "set ex zero", cmd: "SET k v EX 0", want: resp.Error("ERR invalid expire time in 'set' command")},

		{name: "incr missing", cmd: "INCR n", want: resp.Integer(1)},
		{name: "incr existing", setup: []string{"SET n 41"}, cmd: "INCR n", want: resp.Integer(42)},
		{name: "decr", setup: []string{"SET n 1"}, cmd: "DECR n", want: resp.Integer(0)},
		{name: "incr not integer", setup: []string{"SET n abc"}, cmd: "INCR n", want: resp.Error("ERR value is not an integer or out of range")},
		{name: "incr keeps ttl", setup: []string{"SET n 1 EX 100", "INCR n"}, cmd: "TTL n", want: resp.Integer(100)},

		{name: "mset mget", setup: []string{"MSET a 1 b 2", "LPUSH l x"}, cmd: "MGET a nope b l",
			want: resp.Array(resp.BulkString("1"), resp.Null(), resp.BulkString("2"), resp.Null())},
		{name: "mset odd args", cmd: "MSET a 1 b", want: resp.Error("ERR wrong number of arguments for 'mset' command")},

		{name: "keys glob", setup: []string{"MSET user:1 a user:2 b order:1 c"}, cmd: "KEYS user:*",
			want: resp.StringArray("user:1", "user:2")},
		{name: "keys question mark", setup: []string{"MSET ab 1 abc 2"}, cmd: "KEYS a?", want: resp.StringArray("ab")},
		{name: "type string", setup: []string{"SET k v"}, cmd: "TYPE k", want: resp.SimpleString("string")},
		{name: "type list", setup: []string{"RPUSH k v"}, cmd: "TYPE k", want: resp.SimpleString("list")},
		{name: "type none", cmd: "TYPE k", want: resp.SimpleString("none")},

		{name: "del", setup: []string{"MSET a 1 b 2"}, cmd: "DEL a b c", want: resp.Integer(2)},
		{name: "exists", setup: []string{"MSET a 1 b 2"}, cmd: "EXISTS a b c a", want: resp.Integer(3)},
		{name: "expire missing", cmd: "EXPIRE k 10", want: resp.Integer(0)},
		{name: "expire", setup: []string{"SET k v"}, cmd: "EXPIRE k 10", want: resp.Integer(1)},
		{name: "expire negative deletes", setup: []string{"SET k v", "EXPIRE k -1"}, cmd: "EXISTS k", want: resp.Integer(0)},
		{name: "ttl missing", cmd: "TTL k", want: resp.Integer(-2)},

		{name: "lpush order", setup: []string{"LPUSH l a b c"}, cmd: "LRANGE l 0 -1", want: resp.StringArray("c", "b", "a")},
		{name: "rpush order", setup: []string{"RPUSH l a b c"}, cmd: "LRANGE l 0 -1", want: resp.StringArray("a", "b", "c")},
		{name: "rpush returns len", setup: []string{"RPUSH l a"}, cmd: "RPUSH l b c", want: resp.Integer(3)},
		{name: "lpop", setup: []string{"RPUSH l a b"}, cmd: "LPOP l", want: resp.BulkString("a")},
		{name: "lpop missing", cmd: "LPOP l", want: resp.Null()},
		{name: "lpop last removes key", setup: []string{"RPUSH l a", "LPOP l"}, cmd: "EXISTS l", want: resp.Integer(0)},
		{name: "llen", setup: []string{"RPUSH l a b"}, cmd: "LLEN l", want: resp.Integer(2)},
		{name: "lrange missing", cmd: "LRANGE l 0 -1", want: resp.Array()},
		{name: "lrange bad index", cmd: "LRANGE l a 1", want: resp.Error("ERR value is not an integer or out of range")},

		{name: "wrongtype get list", setup: []string{"LPUSH k a"}, cmd: "GET k",
			want: resp.Error("WRONGTYPE Operation against a key holding the wrong kind of value")},
		{name: "wrongtype lpush string", setup: []string{"SET k v"}, cmd: "LPUSH k a",
			want: resp.Error("WRONGTYPE Operation against a key holding the wrong kind of value")},
		{name: "wrongtype incr list", setup: []string{"RPUSH k v"}, cmd: "INCR k",
			want: resp.Error("WRONGTYPE Operation against a key holding the wrong kind of value")},

		{name: "dbsize", setup: []string{"MSET a 1 b 2", "LPUSH c x"}, cmd: "DBSIZE", want: resp.Integer(3)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newTestEngine()
			for _, s := range tt.setup {
				if r := e.Execute(cmd(s)); r.IsError() {
					t.Fatalf("setup %q failed: %s", s, r.Str)
				}
			}
			if got := e.Execute(cmd(tt.cmd)); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("%s = %+v, want %+v", tt.cmd, got, tt.want)
			}
		})
	}
}

// TestConcurrentIncr hammers one key from many goroutines. Without the
// Engine's mutex, INCR's read-modify-write would lose updates.
// Run with: go test -race ./...
func TestConcurrentIncr(t *testing.T) {
	executors := map[string]func(*Engine) Executor{
		"mutex": func(e *Engine) Executor { return e },
		"loop":  func(e *Engine) Executor { return NewLoop(e) },
	}
	for name, newExec := range executors {
		t.Run(name, func(t *testing.T) {
			e := newTestEngine()
			exec := newExec(e)
			if l, ok := exec.(*Loop); ok {
				defer l.Close()
			}

			const workers, perWorker = 50, 200
			var wg sync.WaitGroup
			for w := range workers {
				wg.Go(func() {
					for range perWorker {
						exec.Execute(cmd("INCR counter"))
						exec.Execute(cmd(fmt.Sprintf("SET key-%d v", w)))
						exec.Execute(cmd("GET counter"))
					}
				})
			}
			wg.Wait()

			got := exec.Execute(cmd("GET counter"))
			if want := strconv.Itoa(workers * perWorker); got.Str != want {
				t.Errorf("counter = %q, want %s", got.Str, want)
			}
		})
	}
}

// TestCrashRecovery writes strings and lists, abandons the engine without
// closing anything (as kill -9 would), and rebuilds from the AOF.
func TestCrashRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "appendonly.aof")
	log, err := aof.New(path, aof.FsyncAlways)
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine(store.NewStore(100), log)

	for _, s := range []string{
		"SET name golang",
		"SET session abc EX 100",
		"SET temp x",
		"EXPIRE temp 50",
		"SET gone x EX 1",
		"INCR visits", "INCR visits",
		"RPUSH queue a b c", "LPOP queue",
		"SET never-logged x NX", "SET never-logged y NX", // second one is a no-op
		"GET name",        // reads are not logged
		"LPUSH name oops", // WRONGTYPE: failed commands are not logged
		"RPUSH tlist a",   // a list with a TTL
		"EXPIRE tlist 100",
	} {
		e.Execute(cmd(s))
	}
	// Simulate time passing for "gone" by rewriting its expiry into the past.
	e.Execute([]string{"PEXPIREAT", "gone", strconv.FormatInt(time.Now().Add(-time.Second).UnixMilli(), 10)})

	// "Crash": open a fresh AOF handle and engine on the same file.
	log2, err := aof.New(path, aof.FsyncNo)
	if err != nil {
		t.Fatal(err)
	}
	defer log2.Close()
	r := NewEngine(store.NewStore(100), log2)
	if err := r.Replay(); err != nil {
		t.Fatalf("replay: %v", err)
	}

	checks := map[string]resp.Value{
		"GET name":          resp.BulkString("golang"),
		"GET visits":        resp.BulkString("2"),
		"LRANGE queue 0 -1": resp.StringArray("b", "c"),
		"GET never-logged":  resp.BulkString("x"),
		"EXISTS gone":       resp.Integer(0),
		"TTL name":          resp.Integer(-1),
		"TYPE tlist":        resp.SimpleString("list"),
	}
	for c, want := range checks {
		if got := r.Execute(cmd(c)); !reflect.DeepEqual(got, want) {
			t.Errorf("after replay %s = %+v, want %+v", c, got, want)
		}
	}
	// TTLs are restored from absolute timestamps, so they are not reset.
	for key, want := range map[string]int{"session": 100, "temp": 50, "tlist": 100} {
		if got := r.Execute(cmd("TTL " + key)).Int; got < want-1 || got > want {
			t.Errorf("TTL %s = %d, want about %d", key, got, want)
		}
	}

	// Replay must not append to the log (otherwise each restart doubles it).
	before, _ := os.Stat(path)
	r2 := NewEngine(store.NewStore(100), log2)
	if err := r2.Replay(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(path)
	if before.Size() != after.Size() {
		t.Errorf("replay grew the AOF from %d to %d bytes", before.Size(), after.Size())
	}
}

func TestMatch(t *testing.T) {
	tests := []struct {
		pattern, name string
		want          bool
	}{
		{"*", "anything", true},
		{"*", "", true},
		{"user:*", "user:42", true},
		{"user:*", "order:42", false},
		{"h?llo", "hello", true},
		{"h?llo", "hllo", false},
		{"*:*", "a/b:c", true},
		{"a*c", "abbbc", true},
		{"a*c", "abbb", false},
	}
	for _, tt := range tests {
		if got := match(tt.pattern, tt.name); got != tt.want {
			t.Errorf("match(%q, %q) = %v, want %v", tt.pattern, tt.name, got, tt.want)
		}
	}
}
