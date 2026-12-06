package server

import (
	"context"
	"net"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mirai-cmd/go-redis-clone/internal/aof"
	"github.com/mirai-cmd/go-redis-clone/internal/command"
	"github.com/mirai-cmd/go-redis-clone/internal/resp"
	"github.com/mirai-cmd/go-redis-clone/internal/store"
)

// testServer runs a server on a random port and returns its address and a
// function that shuts it down and waits for Serve to return.
func testServer(t *testing.T, engine *command.Engine, cfg Config) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- New(engine, cfg).Serve(ctx, ln) }()

	return ln.Addr().String(), func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("Serve did not return after shutdown")
		}
	}
}

type client struct {
	t      *testing.T
	conn   net.Conn
	parser *resp.Parser
}

func dial(t *testing.T, addr string) *client {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return &client{t: t, conn: conn, parser: resp.NewParser(conn)}
}

func (c *client) send(command string) {
	c.t.Helper()
	if err := resp.WriteArray(c.conn, strings.Fields(command)); err != nil {
		c.t.Fatal(err)
	}
}

func (c *client) read() resp.Value {
	c.t.Helper()
	c.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	v, err := c.parser.ReadValue()
	if err != nil {
		c.t.Fatalf("read reply: %v", err)
	}
	return v
}

func (c *client) do(command string) resp.Value {
	c.t.Helper()
	c.send(command)
	return c.read()
}

func expect(t *testing.T, got, want resp.Value) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func newEngine() *command.Engine {
	return command.NewEngine(store.NewStore(1000), nil)
}

func TestBasicCommandsOverTCP(t *testing.T) {
	addr, shutdown := testServer(t, newEngine(), Config{})
	defer shutdown()
	c := dial(t, addr)

	expect(t, c.do("PING"), resp.SimpleString("PONG"))
	expect(t, c.do("SET k hello"), resp.OK())
	expect(t, c.do("GET k"), resp.BulkString("hello"))

	// Pipelining: send several commands before reading any reply.
	c.send("INCR n")
	c.send("INCR n")
	c.send("GET n")
	expect(t, c.read(), resp.Integer(1))
	expect(t, c.read(), resp.Integer(2))
	expect(t, c.read(), resp.BulkString("2"))
}

func TestMaxClients(t *testing.T) {
	addr, shutdown := testServer(t, newEngine(), Config{MaxClients: 1})
	defer shutdown()

	first := dial(t, addr)
	expect(t, first.do("PING"), resp.SimpleString("PONG"))

	second := dial(t, addr)
	expect(t, second.read(), resp.Error("ERR max number of clients reached"))
}

func TestIdleTimeout(t *testing.T) {
	addr, shutdown := testServer(t, newEngine(), Config{IdleTimeout: 100 * time.Millisecond})
	defer shutdown()

	c := dial(t, addr)
	expect(t, c.do("PING"), resp.SimpleString("PONG"))
	time.Sleep(300 * time.Millisecond)
	c.conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := c.parser.ReadValue(); err == nil {
		t.Error("expected the server to close the idle connection")
	}
}

// TestGracefulShutdown checks the two M5 promises: every acknowledged write
// survives shutdown, and no goroutine is left behind.
func TestGracefulShutdown(t *testing.T) {
	before := runtime.NumGoroutine()
	path := filepath.Join(t.TempDir(), "appendonly.aof")

	func() {
		log, err := aof.New(path, aof.FsyncEverySec)
		if err != nil {
			t.Fatal(err)
		}
		engine := command.NewEngine(store.NewStore(1000), log)
		addr, shutdown := testServer(t, engine, Config{IdleTimeout: time.Minute})

		writer := dial(t, addr)
		for i := range 100 {
			expect(t, writer.do("RPUSH list "+string(rune('a'+i%26))), resp.Integer(i+1))
		}
		expect(t, writer.do("SET last acked"), resp.OK())

		_ = dial(t, addr) // an idle client blocked in Read

		shutdown() // returns only once all connection goroutines have exited
		if err := log.Close(); err != nil {
			t.Fatal(err)
		}
	}()

	// Every acknowledged write is back after a restart.
	log, err := aof.New(path, aof.FsyncNo)
	if err != nil {
		t.Fatal(err)
	}
	engine := command.NewEngine(store.NewStore(1000), log)
	if err := engine.Replay(); err != nil {
		t.Fatal(err)
	}
	expect(t, engine.Execute([]string{"GET", "last"}), resp.BulkString("acked"))
	expect(t, engine.Execute([]string{"LLEN", "list"}), resp.Integer(100))
	log.Close()

	// Goroutines may take a moment to be fully torn down.
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before {
		buf := make([]byte, 1<<16)
		t.Errorf("goroutine leak: %d before, %d after\n%s", before, after, buf[:runtime.Stack(buf, true)])
	}
}
