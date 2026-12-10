package rcon

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

const (
	packetAuth     = 3
	packetCommand  = 2
	packetResponse = 0
)

const (
	// fragmentSize is the payload size Minecraft uses when it splits a long
	// command response over several packets.
	fragmentSize = 4096
	// packetOverhead is the framing the size field counts besides the payload:
	// request id, packet type and the two null terminators.
	packetOverhead = 10
	// maxPacketSize bounds what a (possibly malicious) server can make the
	// client allocate for one packet.
	maxPacketSize = 1 << 20
	// maxResponseBytes bounds the assembled response across fragments.
	maxResponseBytes = 16 << 20
	// readTimeout bounds the wait for the next packet.
	readTimeout = 5 * time.Second
	// fragmentTimeout is the idle wait after a full-size fragment. Vanilla
	// sends fragments back to back, so a short wait is enough to collect the
	// rest of a split response without slowing normal commands.
	fragmentTimeout = 500 * time.Millisecond
)

type Client struct {
	conn net.Conn
	id   int32
}

func Dial(address, password string, timeout time.Duration) (*Client, error) {
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return nil, err
	}
	c := &Client{conn: conn, id: 1}
	if err := c.authenticate(password); err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}

func (c *Client) authenticate(password string) error {
	if err := c.writePacket(packetAuth, password); err != nil {
		return err
	}
	p, err := c.readPacket(readTimeout)
	if err != nil {
		return err
	}
	if p.id == -1 {
		return fmt.Errorf("rcon authentication failed")
	}
	return nil
}

// Command sends cmd and returns the server's response. Long responses are
// reassembled from the multiple packets Minecraft splits them into.
func (c *Client) Command(cmd string) (string, error) {
	if err := c.writePacket(packetCommand, cmd); err != nil {
		return "", err
	}
	var out strings.Builder
	timeout := readTimeout
	for {
		p, err := c.readPacket(timeout)
		if err != nil {
			// A split response ends with the server going quiet: keep what
			// was collected so far instead of failing the whole command.
			if timeout == fragmentTimeout && isTimeout(err) {
				return out.String(), nil
			}
			return "", err
		}
		out.WriteString(p.payload)
		if out.Len() > maxResponseBytes {
			return "", fmt.Errorf("rcon response exceeds %d bytes", maxResponseBytes)
		}
		if p.complete() {
			return out.String(), nil
		}
		// A full-size packet is probably one fragment of a longer response.
		timeout = fragmentTimeout
	}
}

func (c *Client) Close() { _ = c.conn.Close() }

func (c *Client) writePacket(typ int32, payload string) error {
	data := []byte(payload)
	size := 4 + 4 + len(data) + 2 // id + type + payload + 2 nulls
	buf := make([]byte, 4+size)
	binary.LittleEndian.PutUint32(buf[0:], uint32(size))
	binary.LittleEndian.PutUint32(buf[4:], uint32(c.id))
	binary.LittleEndian.PutUint32(buf[8:], uint32(typ))
	copy(buf[12:], data)
	// null terminators already zero
	if err := c.conn.SetWriteDeadline(time.Now().Add(readTimeout)); err != nil {
		return err
	}
	n, err := c.conn.Write(buf)
	if err != nil {
		return err
	}
	if n != len(buf) {
		return io.ErrShortWrite
	}
	return nil
}

type packet struct {
	id      int32
	typ     int32
	payload string
	size    int32
}

// complete reports whether this packet ends the response. A split response is
// made of packets carrying a full fragmentSize payload; anything shorter ends
// it. size counts the framing too, hence packetOverhead.
func (p packet) complete() bool {
	return p.size < fragmentSize+packetOverhead
}

func (c *Client) readPacket(timeout time.Duration) (packet, error) {
	if err := c.conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return packet{}, err
	}
	header := make([]byte, 4)
	if _, err := io.ReadFull(c.conn, header); err != nil {
		return packet{}, err
	}
	size := binary.LittleEndian.Uint32(header)
	if size < 10 || size > maxPacketSize {
		return packet{}, fmt.Errorf("invalid rcon packet size %d", size)
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(c.conn, body); err != nil {
		return packet{}, err
	}
	return packet{
		id:      int32(binary.LittleEndian.Uint32(body[0:])),
		typ:     int32(binary.LittleEndian.Uint32(body[4:])),
		payload: string(body[8 : size-2]), // strip 2 null terminators
		size:    int32(size),
	}, nil
}

func isTimeout(err error) bool {
	ne, ok := err.(net.Error)
	return ok && ne.Timeout()
}
