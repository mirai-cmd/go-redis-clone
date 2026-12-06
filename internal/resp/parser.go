package resp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Parser reads RESP values from a stream. It counts the bytes it has
// consumed so the AOF can find the end of the last complete record.
type Parser struct {
	reader   *bufio.Reader
	consumed int64
}

func NewParser(r io.Reader) *Parser {
	return &Parser{
		reader: bufio.NewReader(r),
	}
}

// Consumed returns the number of bytes of fully parsed input.
func (p *Parser) Consumed() int64 { return p.consumed }

// Buffered reports how many already-received bytes are waiting to be parsed.
// The server uses it to batch replies for pipelined commands.
func (p *Parser) Buffered() int { return p.reader.Buffered() }

// readLine reads one line ending in "\r\n" that starts with prefix and
// returns it without the prefix and terminator.
// A clean EOF before any byte is io.EOF; EOF in the middle of a line is
// io.ErrUnexpectedEOF (a torn write).
func (p *Parser) readLine(prefix byte) (string, error) {
	line, err := p.reader.ReadString('\n')
	p.consumed += int64(len(line))
	if err != nil {
		if errors.Is(err, io.EOF) && len(line) > 0 {
			return "", io.ErrUnexpectedEOF
		}
		return "", err
	}
	if line[0] != prefix {
		return "", fmt.Errorf("invalid prefix %q, expected %q", line[0], prefix)
	}
	if !strings.HasSuffix(line, "\r\n") {
		return "", fmt.Errorf("invalid line endings detected")
	}
	line = line[1 : len(line)-2]
	if strings.ContainsAny(line, "\r\n") {
		return "", fmt.Errorf("invalid line endings detected")
	}
	return line, nil
}

func (p *Parser) readLength(prefix byte) (int, error) {
	line, err := p.readLine(prefix)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(line)
	if err != nil {
		return 0, fmt.Errorf("invalid length %q: %w", line, err)
	}
	if n < 0 {
		return 0, fmt.Errorf("length cannot be negative")
	}
	return n, nil
}

func (p *Parser) ReadSimpleString() (string, error) {
	return p.readLine('+')
}

func (p *Parser) ReadBulkString() (string, error) {
	length, err := p.readLength('$')
	if err != nil {
		return "", err
	}
	// Payload plus the trailing "\r\n" in one read.
	buf := make([]byte, length+2)
	n, err := io.ReadFull(p.reader, buf)
	p.consumed += int64(n)
	if err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return "", err
	}
	if string(buf[length:]) != "\r\n" {
		return "", fmt.Errorf("invalid bulk string terminator")
	}
	return string(buf[:length]), nil
}

// ReadArray reads an array of bulk strings: the shape of every client command.
func (p *Parser) ReadArray() ([]string, error) {
	length, err := p.readLength('*')
	if err != nil {
		return nil, err
	}
	array := make([]string, 0, length)
	for range length {
		elem, err := p.ReadBulkString()
		if err != nil {
			// The array header was read, so running out of input now
			// means the record is incomplete, not that the stream ended.
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return nil, fmt.Errorf("reading array element: %w", err)
		}
		array = append(array, elem)
	}
	return array, nil
}

// ReadValue reads any RESP reply. It is the client side of Write and is used
// by tests that talk to the server over TCP.
func (p *Parser) ReadValue() (Value, error) {
	b, err := p.reader.Peek(1)
	if err != nil {
		return Value{}, err
	}
	switch b[0] {
	case '+':
		s, err := p.readLine('+')
		return SimpleString(s), err
	case '-':
		s, err := p.readLine('-')
		return Error(s), err
	case ':':
		s, err := p.readLine(':')
		if err != nil {
			return Value{}, err
		}
		n, err := strconv.Atoi(s)
		return Integer(n), err
	case '$':
		if line, _ := p.reader.Peek(4); string(line) == "$-1\r" {
			_, err := p.reader.Discard(5)
			return Null(), err
		}
		s, err := p.ReadBulkString()
		return BulkString(s), err
	case '*':
		n, err := p.readLength('*')
		if err != nil {
			return Value{}, err
		}
		items := make([]Value, 0, n)
		for range n {
			v, err := p.ReadValue()
			if err != nil {
				return Value{}, err
			}
			items = append(items, v)
		}
		return Array(items...), nil
	default:
		return Value{}, fmt.Errorf("unknown RESP type %q", b[0])
	}
}
