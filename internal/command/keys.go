package command

import (
	"strconv"
	"time"

	"github.com/mirai-cmd/go-redis-clone/internal/resp"
	"github.com/mirai-cmd/go-redis-clone/internal/store"
)

func del(e *Engine, c *Call) (resp.Value, error) {
	deleted := 0
	for _, key := range c.Args[1:] {
		if e.store.Delete(key) {
			deleted++
		}
	}
	if deleted == 0 {
		c.Log = nil
	}
	return resp.Integer(deleted), nil
}

func exists(e *Engine, c *Call) (resp.Value, error) {
	count := 0
	for _, key := range c.Args[1:] {
		if e.store.Exists(key) {
			count++
		}
	}
	return resp.Integer(count), nil
}

// expire sets a relative TTL but is logged as PEXPIREAT with an absolute
// timestamp. Replaying "EXPIRE k 10" an hour later would wrongly give the key
// another 10 seconds; replaying the absolute time is exact.
func expire(e *Engine, c *Call) (resp.Value, error) {
	seconds, err := strconv.Atoi(c.Args[2])
	if err != nil {
		return resp.Value{}, ErrNotInteger
	}
	at := time.Now().Add(time.Duration(seconds) * time.Second)
	c.Log = []string{"PEXPIREAT", c.Args[1], strconv.FormatInt(at.UnixMilli(), 10)}
	return expireAt(e, c, at)
}

func pexpireat(e *Engine, c *Call) (resp.Value, error) {
	ms, err := strconv.ParseInt(c.Args[2], 10, 64)
	if err != nil {
		return resp.Value{}, ErrNotInteger
	}
	return expireAt(e, c, time.UnixMilli(ms))
}

func expireAt(e *Engine, c *Call, at time.Time) (resp.Value, error) {
	if !e.store.ExpireAt(c.Args[1], at) {
		c.Log = nil
		return resp.Integer(0), nil
	}
	return resp.Integer(1), nil
}

func ttl(e *Engine, c *Call) (resp.Value, error) {
	return resp.Integer(e.store.TTL(c.Args[1])), nil
}

func keys(e *Engine, c *Call) (resp.Value, error) {
	var matched []string
	for _, key := range e.store.Keys() {
		if match(c.Args[1], key) {
			matched = append(matched, key)
		}
	}
	return resp.StringArray(matched...), nil
}

func typeCmd(e *Engine, c *Call) (resp.Value, error) {
	v, ok := e.store.Get(c.Args[1])
	if !ok {
		return resp.SimpleString("none"), nil
	}
	return resp.SimpleString(v.Type()), nil
}

// match reports whether name matches a glob pattern where * matches any
// run of characters and ? matches exactly one.
func match(pattern, name string) bool {
	for len(pattern) > 0 {
		switch pattern[0] {
		case '*':
			for i := 0; i <= len(name); i++ {
				if match(pattern[1:], name[i:]) {
					return true
				}
			}
			return false
		case '?':
			if len(name) == 0 {
				return false
			}
		default:
			if len(name) == 0 || name[0] != pattern[0] {
				return false
			}
		}
		pattern, name = pattern[1:], name[1:]
	}
	return len(name) == 0
}

// stringValue is a small helper used by GET and MGET.
func stringValue(e *Engine, key string) (string, bool, error) {
	v, ok, err := store.GetAs[store.String](e.store, key)
	return string(v), ok, err
}
