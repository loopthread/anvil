package rcon

import (
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeServer speaks the RCON wire protocol for tests. handle is called for
// every packet the client sends and may write responses to conn.
type fakeServer struct {
	ln       net.Listener
	password string
	handle   func(t *testing.T, conn net.Conn, typ int32, payload string)
	wg       sync.WaitGroup
}

func startFakeServer(t *testing.T, password string, handle func(t *testing.T, conn net.Conn, typ int32, payload string)) *fakeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{ln: ln, password: password, handle: handle}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				defer conn.Close()
				for {
					typ, payload, err := readClientPacket(conn)
					if err != nil {
						return
					}
					s.handle(t, conn, typ, payload)
				}
			}()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		s.wg.Wait()
	})
	return s
}

func (s *fakeServer) addr() string { return s.ln.Addr().String() }

func readClientPacket(conn net.Conn) (int32, string, error) {
	header := make([]byte, 4)
	if _, err := io.ReadFull(conn, header); err != nil {
		return 0, "", err
	}
	size := binary.LittleEndian.Uint32(header)
	if size < 10 || size > 1<<20 {
		return 0, "", io.ErrUnexpectedEOF
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(conn, body); err != nil {
		return 0, "", err
	}
	typ := int32(binary.LittleEndian.Uint32(body[4:]))
	return typ, string(body[8 : size-2]), nil
}

func writeServerPacket(conn net.Conn, id, typ int32, payload string) error {
	size := 4 + 4 + len(payload) + 2
	buf := make([]byte, 4+size)
	binary.LittleEndian.PutUint32(buf[0:], uint32(size))
	binary.LittleEndian.PutUint32(buf[4:], uint32(id))
	binary.LittleEndian.PutUint32(buf[8:], uint32(typ))
	copy(buf[12:], payload)
	_, err := conn.Write(buf)
	return err
}

// writeRawPacket writes a packet with an arbitrary declared size, to exercise
// the client's validation.
func writeRawPacket(conn net.Conn, size uint32, body []byte) error {
	buf := make([]byte, 4+len(body))
	binary.LittleEndian.PutUint32(buf, size)
	copy(buf[4:], body)
	_, err := conn.Write(buf)
	return err
}

func TestDialAuthAndCommand(t *testing.T) {
	var mu sync.Mutex
	var commands []string
	srv := startFakeServer(t, "secret", func(t *testing.T, conn net.Conn, typ int32, payload string) {
		switch typ {
		case packetAuth:
			id := int32(1)
			if payload != "secret" {
				id = -1
			}
			_ = writeServerPacket(conn, id, packetCommand, "")
		case packetCommand:
			mu.Lock()
			commands = append(commands, payload)
			mu.Unlock()
			_ = writeServerPacket(conn, 1, packetResponse, "There are 0 of 20 players online:")
		}
	})

	c, err := Dial(srv.addr(), "secret", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	out, err := c.Command("list")
	if err != nil {
		t.Fatal(err)
	}
	if out != "There are 0 of 20 players online:" {
		t.Fatalf("response = %q", out)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(commands) != 1 || commands[0] != "list" {
		t.Fatalf("commands = %v", commands)
	}
}

func TestDialAuthFailure(t *testing.T) {
	srv := startFakeServer(t, "secret", func(t *testing.T, conn net.Conn, typ int32, payload string) {
		_ = writeServerPacket(conn, -1, packetCommand, "")
	})
	if _, err := Dial(srv.addr(), "wrong", 5*time.Second); err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("err = %v, want authentication failure", err)
	}
}

func TestDialConnectionRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	if _, err := Dial(addr, "x", time.Second); err == nil {
		t.Fatal("expected dial error")
	}
}

func TestCommandRejectsOversizedPacket(t *testing.T) {
	srv := startFakeServer(t, "pw", func(t *testing.T, conn net.Conn, typ int32, payload string) {
		if typ == packetAuth {
			_ = writeServerPacket(conn, 1, packetCommand, "")
			return
		}
		_ = writeRawPacket(conn, 2<<20, make([]byte, 10))
	})
	c, err := Dial(srv.addr(), "pw", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Command("list"); err == nil || !strings.Contains(err.Error(), "invalid rcon packet size") {
		t.Fatalf("err = %v, want invalid size", err)
	}
}

func TestCommandRejectsShortPacket(t *testing.T) {
	srv := startFakeServer(t, "pw", func(t *testing.T, conn net.Conn, typ int32, payload string) {
		if typ == packetAuth {
			_ = writeServerPacket(conn, 1, packetCommand, "")
			return
		}
		_ = writeRawPacket(conn, 4, []byte{1, 2, 3, 4})
	})
	c, err := Dial(srv.addr(), "pw", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Command("list"); err == nil || !strings.Contains(err.Error(), "invalid rcon packet size") {
		t.Fatalf("err = %v, want invalid size", err)
	}
}

func TestCommandJoinsSplitResponse(t *testing.T) {
	const chunk = 4096 // payload of a full fragmented response
	first := strings.Repeat("a", chunk)
	second := "tail"
	srv := startFakeServer(t, "pw", func(t *testing.T, conn net.Conn, typ int32, payload string) {
		if typ == packetAuth {
			_ = writeServerPacket(conn, 1, packetCommand, "")
			return
		}
		_ = writeServerPacket(conn, 1, packetResponse, first)
		_ = writeServerPacket(conn, 1, packetResponse, second)
	})
	c, err := Dial(srv.addr(), "pw", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	out, err := c.Command("help")
	if err != nil {
		t.Fatal(err)
	}
	if out != first+second {
		t.Fatalf("response length = %d, want %d", len(out), len(first)+len(second))
	}
}

func TestCommandStopsAfterCompleteFragment(t *testing.T) {
	srv := startFakeServer(t, "pw", func(t *testing.T, conn net.Conn, typ int32, payload string) {
		if typ == packetAuth {
			_ = writeServerPacket(conn, 1, packetCommand, "")
			return
		}
		_ = writeServerPacket(conn, 1, packetResponse, "short")
	})
	c, err := Dial(srv.addr(), "pw", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Now()
	out, err := c.Command("list")
	if err != nil {
		t.Fatal(err)
	}
	if out != "short" {
		t.Fatalf("response = %q", out)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("short response took %v; it should not wait for more fragments", elapsed)
	}
}

func TestPacketCompleteness(t *testing.T) {
	cases := []struct {
		payload  int
		complete bool
	}{
		{10, true},
		{fragmentSize - 10, true}, // 4086-byte payload: the old code waited 500 ms here
		{fragmentSize - 1, true},
		{fragmentSize, false}, // a full fragment continues the response
	}
	for _, c := range cases {
		p := packet{size: int32(c.payload + packetOverhead)}
		if got := p.complete(); got != c.complete {
			t.Errorf("payload %d (size %d): complete = %v, want %v", c.payload, p.size, got, c.complete)
		}
	}
}
