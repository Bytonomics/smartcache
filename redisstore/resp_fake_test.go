package redisstore_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/redis/go-redis/v9"

	"github.com/Bytonomics/smartcache/redisstore"
)

// respServer is a minimal in-process Redis server for tests. It answers HELLO with an error reply, which
// makes go-redis fall back to RESP2, and answers every other command with handle. handle runs under the
// server lock, one command at a time, so a handler may keep state such as a sequence of SCAN pages.
type respServer struct {
	ln     net.Listener
	mu     sync.Mutex
	handle func(args []string) string
}

// newRespServer starts a server on a loopback port and closes the listener when the test ends.
func newRespServer(t *testing.T, handle func(args []string) string) *respServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	s := &respServer{ln: ln, handle: handle}
	go s.acceptLoop()
	return s
}

// acceptLoop serves each incoming connection until the listener is closed.
func (s *respServer) acceptLoop() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.serve(conn)
	}
}

// serve reads commands from one connection and writes each reply, until the client disconnects.
func (s *respServer) serve(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	for {
		args, err := readCommand(r)
		if err != nil {
			return
		}
		if _, err := io.WriteString(conn, s.reply(args)); err != nil {
			return
		}
	}
}

// reply answers one command. HELLO always gets an error so go-redis uses RESP2.
func (s *respServer) reply(args []string) string {
	if len(args) == 0 {
		return "+OK\r\n"
	}
	if strings.EqualFold(args[0], "HELLO") {
		return errReply("ERR unknown command 'HELLO'")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.handle(args)
}

// client returns a go-redis client connected to the server. The identity handshake is disabled, so the
// only commands that reach the server are the ones a test asks for.
func (s *respServer) client(t *testing.T) *redis.Client {
	t.Helper()
	c := redis.NewClient(&redis.Options{Addr: s.ln.Addr().String(), DisableIdentity: true})
	t.Cleanup(func() { c.Close() })
	return c
}

// readCommand reads one RESP array of bulk strings, the form every Redis client sends.
func readCommand(r *bufio.Reader) ([]string, error) {
	n, err := readHeader(r, '*')
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, n)
	for range n {
		size, err := readHeader(r, '$')
		if err != nil {
			return nil, err
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

// readHeader reads one RESP line that starts with prefix and returns the integer after it.
func readHeader(r *bufio.Reader, prefix byte) (int, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return 0, err
	}
	line = strings.TrimSuffix(line, "\r\n")
	if line == "" || line[0] != prefix {
		return 0, fmt.Errorf("resp fake: want a %q header, got %q", prefix, line)
	}
	return strconv.Atoi(line[1:])
}

// errReply is a RESP error reply, a line that starts with '-'.
func errReply(msg string) string {
	return "-" + msg + "\r\n"
}

// scanningClient is a go-redis client that implements redisstore.KeyScanner through redisstore.ScanAll.
// It is the connection shape a real consumer passes to redisstore.New.
type scanningClient struct {
	*redis.Client
}

// ScanKeys scans through redisstore.ScanAll.
func (c scanningClient) ScanKeys(ctx context.Context, match string, fn func(keys []string) error) error {
	return redisstore.ScanAll(ctx, c.Client, match, fn)
}

// wireScanError runs a ScanAll against a server whose every SCAN gets reply, and returns the error the
// scan produced. The error is a real go-redis error, wrapped the way redisstore wraps it.
func wireScanError(t *testing.T, reply string) error {
	t.Helper()
	srv := newRespServer(t, func([]string) string { return reply })
	err := redisstore.ScanAll(context.Background(), srv.client(t), "bc::*", func([]string) error { return nil })
	if err == nil {
		t.Fatal("ScanAll returned nil, want the SCAN error")
	}
	return err
}
