# go-redis-clone

A small Redis server written from scratch in Go, built as a learning project.

Redis is a fast database that keeps data in memory as simple key-value pairs. This project rebuilds a small part of it to learn how a real cache server works: talking to clients over the network, handling many of them at once safely, saving data to disk so a crash loses nothing, and shutting down cleanly. It speaks the same protocol as real Redis, so the official `redis-cli` and `redis-benchmark` tools work with it.

## Capabilities

- **Works with real Redis tools.** Connect with `redis-cli` or test speed with `redis-benchmark`.
- **Strings:** `SET` (with `NX`, `XX`, `EX`, `PX`), `GET`, `MSET`, `MGET`, `INCR`, `DECR`.
- **Lists:** `LPUSH`, `RPUSH`, `LPOP`, `LRANGE`, `LLEN`.
- **Keys:** `DEL`, `EXISTS`, `KEYS` (with `*` and `?` patterns), `TYPE`.
- **Expiring keys:** `EXPIRE` and `TTL`. Expired keys are removed automatically.
- **Many clients at once:** each command runs completely before the next one starts, so concurrent clients never corrupt data.
- **Survives crashes:** every change is written to an append-only file and replayed on restart, so data and TTLs come back even after a `kill -9`. A file cut off mid-write is repaired automatically.
- **Choice of safety vs. speed:** sync to disk on every write, once a second, or let the OS decide.
- **Clean shutdown:** Ctrl-C finishes in-flight commands and saves everything before exiting.
- **Protection:** limits on connected clients and number of keys, plus idle and write timeouts.
- **Fast with pipelining:** over a million requests per second when clients batch commands.
- **Server info:** `PING`, `ECHO`, `INFO`, `DBSIZE`.
- **Two execution designs to compare:** a mutex-based engine and a single-goroutine channel loop, with benchmarks for both.
