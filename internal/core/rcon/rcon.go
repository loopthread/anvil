package rcon

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"time"
)

const (
	packetAuth     = 3
	packetCommand  = 2
	packetResponse = 0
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
	id, _, _, err := c.readPacket()
	if err != nil {
		return err
	}
	if id == -1 {
		return fmt.Errorf("rcon authentication failed")
	}
	return nil
}

func (c *Client) Command(cmd string) (string, error) {
	if err := c.writePacket(packetCommand, cmd); err != nil {
		return "", err
	}
	_, _, payload, err := c.readPacket()
	if err != nil {
		return "", err
	}
	return payload, nil
}

func (c *Client) Close() { c.conn.Close() }

func (c *Client) writePacket(typ int32, payload string) error {
	data := []byte(payload)
	size := 4 + 4 + len(data) + 2 // id + type + payload + 2 nulls
	buf := make([]byte, 4+size)
	binary.LittleEndian.PutUint32(buf[0:], uint32(size))
	binary.LittleEndian.PutUint32(buf[4:], uint32(c.id))
	binary.LittleEndian.PutUint32(buf[8:], uint32(typ))
	copy(buf[12:], data)
	// null terminators already zero
	c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := c.conn.Write(buf)
	return err
}

func (c *Client) readPacket() (int32, int32, string, error) {
	header := make([]byte, 4)
	c.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(c.conn, header); err != nil {
		return 0, 0, "", err
	}
	size := binary.LittleEndian.Uint32(header)
	if size < 10 || size > 4096 {
		return 0, 0, "", fmt.Errorf("invalid rcon packet size %d", size)
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(c.conn, body); err != nil {
		return 0, 0, "", err
	}
	id := int32(binary.LittleEndian.Uint32(body[0:]))
	typ := int32(binary.LittleEndian.Uint32(body[4:]))
	payload := string(body[8 : size-2]) // strip 2 null terminators
	return id, typ, payload, nil
}
