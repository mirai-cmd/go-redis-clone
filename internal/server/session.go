package server

import (
	"bufio"
	"errors"
	"io"
	"net"
	"time"

	"github.com/mirai-cmd/go-redis-clone/internal/resp"
)

// session is the state for one client connection. Only that connection's
// goroutine ever touches it, so it needs no locking.
type session struct {
	srv    *Server
	conn   net.Conn
	parser *resp.Parser
	w      *bufio.Writer
}

func newSession(srv *Server, conn net.Conn) *session {
	return &session{
		srv:    srv,
		conn:   conn,
		parser: resp.NewParser(conn),
		w:      bufio.NewWriter(conn),
	}
}

// serve is the read-execute-reply loop.
func (s *session) serve() error {
	for {
		s.setReadDeadline()
		args, err := s.parser.ReadArray()
		if errors.Is(err, io.EOF) {
			return nil // client hung up cleanly
		}
		if err != nil {
			var netErr net.Error
			if !errors.As(err, &netErr) && !errors.Is(err, net.ErrClosed) {
				s.write(resp.Error("ERR Protocol error: " + err.Error()))
				s.flush()
			}
			return err
		}
		if len(args) > 0 {
			s.write(s.srv.exec.Execute(args))
		}

		// Pipelining: if the client already sent more commands, keep buffering
		// replies and flush them all with one syscall later.
		if s.parser.Buffered() == 0 {
			if err := s.flush(); err != nil {
				return err
			}
		}
	}
}

func (s *session) setReadDeadline() {
	var deadline time.Time // zero = no deadline
	if s.srv.cfg.IdleTimeout > 0 {
		deadline = time.Now().Add(s.srv.cfg.IdleTimeout)
	}
	s.conn.SetReadDeadline(deadline)
}

// write buffers a reply. Write errors are sticky in bufio.Writer, so they
// surface on the next flush.
func (s *session) write(v resp.Value) {
	s.setWriteDeadline() // bufio may flush on its own when its buffer fills
	resp.Write(s.w, v)
}

func (s *session) flush() error {
	s.setWriteDeadline()
	return s.w.Flush()
}

// A client that stops reading fills its TCP buffer; without a deadline a
// write would block forever.
func (s *session) setWriteDeadline() {
	if s.srv.cfg.WriteTimeout > 0 {
		s.conn.SetWriteDeadline(time.Now().Add(s.srv.cfg.WriteTimeout))
	}
}
