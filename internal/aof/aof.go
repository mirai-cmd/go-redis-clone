// Package aof implements Redis-style append-only-file persistence.
package aof

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/mirai-cmd/go-redis-clone/internal/resp"
)

// FsyncPolicy controls how often the AOF is forced to disk.
type FsyncPolicy int

const (
	FsyncAlways   FsyncPolicy = iota // fsync after every write: no data loss, slowest
	FsyncEverySec                    // fsync once a second: lose at most ~1s on power loss
	FsyncNo                          // let the OS decide when to flush
)

func (p FsyncPolicy) String() string {
	switch p {
	case FsyncAlways:
		return "always"
	case FsyncEverySec:
		return "everysec"
	case FsyncNo:
		return "no"
	}
	return fmt.Sprintf("FsyncPolicy(%d)", int(p))
}

func ParseFsyncPolicy(s string) (FsyncPolicy, error) {
	for _, p := range []FsyncPolicy{FsyncAlways, FsyncEverySec, FsyncNo} {
		if p.String() == s {
			return p, nil
		}
	}
	return 0, fmt.Errorf("unknown fsync policy %q (want always, everysec or no)", s)
}

type AOF struct {
	mu     sync.Mutex
	file   *os.File
	policy FsyncPolicy
	stop   chan struct{}  // closed by Close to stop the everysec goroutine
	done   sync.WaitGroup // waits for that goroutine to exit
}

func New(path string, policy FsyncPolicy) (*AOF, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0644)
	if err != nil {
		return nil, err
	}
	a := &AOF{file: file, policy: policy, stop: make(chan struct{})}
	if policy == FsyncEverySec {
		a.done.Go(a.syncEverySecond)
	}
	return a, nil
}

func (a *AOF) syncEverySecond() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			a.mu.Lock()
			if err := a.file.Sync(); err != nil {
				slog.Error("aof fsync failed", "err", err)
			}
			a.mu.Unlock()
		case <-a.stop:
			return
		}
	}
}

// Close stops background syncing, forces everything to disk and closes the file.
func (a *AOF) Close() error {
	close(a.stop)
	a.done.Wait()

	a.mu.Lock()
	defer a.mu.Unlock()
	return errors.Join(a.file.Sync(), a.file.Close())
}

// Append writes one command to the log.
//
// We encode into a buffer and hand it to the kernel immediately instead of
// keeping a long-lived bufio.Writer: data sitting in a user-space buffer is
// lost on kill -9, while data passed to write(2) survives a process crash.
// fsync is what additionally protects against power loss.
func (a *AOF) Append(args []string) error {
	var buf bytes.Buffer
	if err := resp.WriteArray(&buf, args); err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if _, err := a.file.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("aof write: %w", err)
	}
	if a.policy == FsyncAlways {
		if err := a.file.Sync(); err != nil {
			return fmt.Errorf("aof fsync: %w", err)
		}
	}
	return nil
}

// Replay calls execute for every command in the log, in order.
//
// If the file ends with a partial record (a torn write from a crash), the
// partial bytes are truncated away and replay succeeds. Any other malformed
// data is an error, since silently skipping it could lose real writes.
func (a *AOF) Replay(execute func([]string) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	reader, err := os.Open(a.file.Name())
	if err != nil {
		return err
	}
	defer reader.Close()

	parser := resp.NewParser(reader)
	for {
		good := parser.Consumed() // end offset of the last complete record
		args, err := parser.ReadArray()

		if errors.Is(err, io.EOF) {
			return nil
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			slog.Warn("aof: truncating incomplete record at end of file", "offset", good)
			if err := a.file.Truncate(good); err != nil {
				return fmt.Errorf("truncating aof: %w", err)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("corrupt aof at offset %d: %w", good, err)
		}
		if err := execute(args); err != nil {
			return fmt.Errorf("replaying %v: %w", args, err)
		}
	}
}
