package aof

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mirai-cmd/go-redis-clone/internal/resp"
)

func TestWriteArray(t *testing.T) {
	var buf bytes.Buffer

	if err := resp.WriteArray(&buf, []string{"SET", "name", "golang"}); err != nil {
		t.Fatalf("WriteArray failed: %v", err)
	}

	expected := "*3\r\n$3\r\nSET\r\n$4\r\nname\r\n$6\r\ngolang\r\n"
	if buf.String() != expected {
		t.Errorf("got %q, want %q", buf.String(), expected)
	}
}

func TestAppend(t *testing.T) {
	for _, policy := range []FsyncPolicy{FsyncAlways, FsyncEverySec, FsyncNo} {
		t.Run(policy.String(), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "appendonly.aof")

			a, err := New(path, policy)
			if err != nil {
				t.Fatal(err)
			}
			if err := a.Append([]string{"SET", "name", "golang"}); err != nil {
				t.Fatal(err)
			}
			if err := a.Close(); err != nil {
				t.Fatal(err)
			}

			content, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			expected := "*3\r\n$3\r\nSET\r\n$4\r\nname\r\n$6\r\ngolang\r\n"
			if string(content) != expected {
				t.Errorf("got %q, want %q", content, expected)
			}
		})
	}
}

func replayAll(t *testing.T, a *AOF) [][]string {
	t.Helper()
	var replayed [][]string
	err := a.Replay(func(args []string) error {
		replayed = append(replayed, args)
		return nil
	})
	if err != nil {
		t.Fatalf("replay failed: %v", err)
	}
	return replayed
}

func TestReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "appendonly.aof")
	a, err := New(path, FsyncNo)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	commands := [][]string{
		{"SET", "name", "golang"},
		{"SET", "age", "25"},
		{"DEL", "age"},
	}
	for _, cmd := range commands {
		if err := a.Append(cmd); err != nil {
			t.Fatalf("failed to append command: %v", err)
		}
	}

	if got := replayAll(t, a); !reflect.DeepEqual(got, commands) {
		t.Errorf("got %v, want %v", got, commands)
	}
}

func TestReplayTruncatesIncompleteTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "appendonly.aof")

	complete := "*2\r\n$3\r\nGET\r\n$1\r\na\r\n"
	torn := "*3\r\n$3\r\nSET\r\n$4\r\nname\r\n$6\r\ngol" // crash mid-write
	if err := os.WriteFile(path, []byte(complete+torn), 0644); err != nil {
		t.Fatal(err)
	}

	a, err := New(path, FsyncNo)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	if got := replayAll(t, a); !reflect.DeepEqual(got, [][]string{{"GET", "a"}}) {
		t.Errorf("replayed %v, want only the complete command", got)
	}

	// The torn bytes are gone and new appends start on a clean boundary.
	if err := a.Append([]string{"PING"}); err != nil {
		t.Fatal(err)
	}
	if got := replayAll(t, a); len(got) != 2 || got[1][0] != "PING" {
		t.Errorf("after truncation replayed %v", got)
	}
}

func TestReplayCorruptDataFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "appendonly.aof")
	if err := os.WriteFile(path, []byte("garbage\r\n*1\r\n$4\r\nPING\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	a, err := New(path, FsyncNo)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	if err := a.Replay(func([]string) error { return nil }); err == nil {
		t.Fatal("expected an error for corrupt data in the middle of the file")
	}
}

func TestParseFsyncPolicy(t *testing.T) {
	for _, p := range []FsyncPolicy{FsyncAlways, FsyncEverySec, FsyncNo} {
		got, err := ParseFsyncPolicy(p.String())
		if err != nil || got != p {
			t.Errorf("ParseFsyncPolicy(%q) = %v, %v", p, got, err)
		}
	}
	if _, err := ParseFsyncPolicy("sometimes"); err == nil {
		t.Error("expected error for unknown policy")
	}
}
