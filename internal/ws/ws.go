package ws

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	wsGUID       = "258EAFA5-E914-4711-95DA-C5AB0DC85B11"
	maxFrameSize = 8 << 20 // 8 MiB
)

const (
	OpContinuation byte = 0x0
	OpText         byte = 0x1
	OpBinary       byte = 0x2
	OpClose        byte = 0x8
	OpPing         byte = 0x9
	OpPong         byte = 0xA
)

var (
	ErrClosed        = errors.New("websocket closed")
	ErrNotUpgrade    = errors.New("not a websocket upgrade request")
	ErrFrameTooLarge = errors.New("websocket frame exceeds limit")
	ErrProtocol      = errors.New("websocket protocol error")
)

// IsUpgradeRequest reports whether r asks for a WebSocket upgrade.
func IsUpgradeRequest(r *http.Request) bool {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return false
	}
	for _, token := range strings.Split(r.Header.Get("Connection"), ",") {
		if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
			return true
		}
	}
	return false
}

// Conn wraps an RFC 6455 WebSocket connection.
type Conn struct {
	netConn  net.Conn
	br       *bufio.Reader
	isClient bool

	writeMu sync.Mutex
	closed  bool
	closeMu sync.Mutex
}

// Upgrade hijacks an HTTP connection and completes the RFC 6455 handshake.
func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	if r.Method != http.MethodGet || !IsUpgradeRequest(r) {
		return nil, ErrNotUpgrade
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, ErrProtocol
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("http.Hijacker unsupported")
	}
	netConn, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}

	accept := computeAccept(key)
	var sb strings.Builder
	sb.WriteString("HTTP/1.1 101 Switching Protocols\r\n")
	sb.WriteString("Upgrade: websocket\r\n")
	sb.WriteString("Connection: Upgrade\r\n")
	sb.WriteString("Sec-WebSocket-Accept: ")
	sb.WriteString(accept)
	sb.WriteString("\r\n\r\n")

	if _, err := rw.WriteString(sb.String()); err != nil {
		_ = netConn.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		_ = netConn.Close()
		return nil, err
	}

	return &Conn{
		netConn:  netConn,
		br:       rw.Reader,
		isClient: false,
	}, nil
}

// Dial connects directly (bypassing HTTP proxy env vars) to a ws:// or wss:// endpoint.
func Dial(ctx context.Context, rawURL string, header http.Header) (*Conn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		if u.Scheme == "wss" {
			host += ":443"
		} else {
			host += ":80"
		}
	}

	dialer := &net.Dialer{Timeout: 8 * time.Second}
	var netConn net.Conn
	if u.Scheme == "wss" {
		netConn, err = tls.DialWithDialer(dialer, "tcp", host, &tls.Config{ServerName: u.Hostname()})
	} else if u.Scheme == "ws" {
		netConn, err = dialer.DialContext(ctx, "tcp", host)
	} else {
		return nil, fmt.Errorf("unsupported websocket scheme %q", u.Scheme)
	}
	if err != nil {
		return nil, err
	}

	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		_ = netConn.Close()
		return nil, err
	}
	secKey := base64.StdEncoding.EncodeToString(nonce[:])

	reqURI := u.EscapedPath()
	if reqURI == "" {
		reqURI = "/"
	}
	if u.RawQuery != "" {
		reqURI += "?" + u.RawQuery
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "GET %s HTTP/1.1\r\n", reqURI)
	fmt.Fprintf(&sb, "Host: %s\r\n", u.Host)
	sb.WriteString("Upgrade: websocket\r\n")
	sb.WriteString("Connection: Upgrade\r\n")
	fmt.Fprintf(&sb, "Sec-WebSocket-Key: %s\r\n", secKey)
	sb.WriteString("Sec-WebSocket-Version: 13\r\n")
	for k, vals := range header {
		for _, v := range vals {
			fmt.Fprintf(&sb, "%s: %s\r\n", k, v)
		}
	}
	sb.WriteString("\r\n")

	if deadline, ok := ctx.Deadline(); ok {
		_ = netConn.SetDeadline(deadline)
	}
	if _, err := io.WriteString(netConn, sb.String()); err != nil {
		_ = netConn.Close()
		return nil, err
	}

	br := bufio.NewReader(netConn)
	tp := textproto.NewReader(br)
	statusLine, err := tp.ReadLine()
	if err != nil {
		_ = netConn.Close()
		return nil, err
	}
	if !strings.HasPrefix(statusLine, "HTTP/1.1 101") && !strings.HasPrefix(statusLine, "HTTP/1.0 101") {
		_ = netConn.Close()
		return nil, fmt.Errorf("websocket handshake failed: %s", statusLine)
	}
	mimeHdr, err := tp.ReadMIMEHeader()
	if err != nil {
		_ = netConn.Close()
		return nil, err
	}
	if got := strings.TrimSpace(mimeHdr.Get("Sec-Websocket-Accept")); got != computeAccept(secKey) {
		_ = netConn.Close()
		return nil, fmt.Errorf("invalid Sec-WebSocket-Accept %q", got)
	}
	_ = netConn.SetDeadline(time.Time{})

	return &Conn{
		netConn:  netConn,
		br:       br,
		isClient: true,
	}, nil
}

func computeAccept(key string) string {
	h := sha1.New()
	_, _ = io.WriteString(h, key+wsGUID)
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// ReadMessage reads a complete text or binary WebSocket message, handling pings automatically.
func (c *Conn) ReadMessage() (byte, []byte, error) {
	var msgOp byte
	var out []byte

	for {
		fin, op, payload, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch op {
		case OpClose:
			_ = c.writeFrame(OpClose, nil)
			_ = c.Close()
			return 0, nil, ErrClosed
		case OpPing:
			_ = c.writeFrame(OpPong, payload)
			continue
		case OpPong:
			continue
		case OpContinuation:
			if msgOp == 0 {
				return 0, nil, ErrProtocol
			}
			out = append(out, payload...)
		case OpText, OpBinary:
			msgOp = op
			out = append(out, payload...)
		default:
			return 0, nil, ErrProtocol
		}
		if len(out) > maxFrameSize {
			return 0, nil, ErrFrameTooLarge
		}
		if fin {
			return msgOp, out, nil
		}
	}
}

func (c *Conn) readFrame() (bool, byte, []byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
		return false, 0, nil, err
	}
	fin := hdr[0]&0x80 != 0
	op := hdr[0] & 0x0F
	masked := hdr[1]&0x80 != 0
	plen := uint64(hdr[1] & 0x7F)

	switch plen {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		plen = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		plen = binary.BigEndian.Uint64(ext[:])
	}
	if plen > maxFrameSize {
		return false, 0, nil, ErrFrameTooLarge
	}

	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, maskKey[:]); err != nil {
			return false, 0, nil, err
		}
	}
	payload := make([]byte, plen)
	if plen > 0 {
		if _, err := io.ReadFull(c.br, payload); err != nil {
			return false, 0, nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= maskKey[i%4]
			}
		}
	}
	return fin, op, payload, nil
}

// WriteText sends a text frame.
func (c *Conn) WriteText(data []byte) error {
	return c.writeFrame(OpText, data)
}

// WriteJSON encodes v as JSON and sends it as a text frame.
func (c *Conn) WriteJSON(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.WriteText(raw)
}

// Ping sends a WebSocket ping frame.
func (c *Conn) Ping(data []byte) error {
	return c.writeFrame(OpPing, data)
}

func (c *Conn) writeFrame(op byte, payload []byte) error {
	c.closeMu.Lock()
	closed := c.closed
	c.closeMu.Unlock()
	if closed {
		return ErrClosed
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	_ = c.netConn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	defer func() { _ = c.netConn.SetWriteDeadline(time.Time{}) }()

	var hdr [14]byte
	hdr[0] = 0x80 | (op & 0x0F)
	n := len(payload)
	idx := 2
	maskBit := byte(0)
	if c.isClient {
		maskBit = 0x80
	}
	switch {
	case n < 126:
		hdr[1] = maskBit | byte(n)
	case n <= 65535:
		hdr[1] = maskBit | 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		idx = 4
	default:
		hdr[1] = maskBit | 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		idx = 10
	}

	var body []byte
	if c.isClient {
		var maskKey [4]byte
		_, _ = rand.Read(maskKey[:])
		copy(hdr[idx:idx+4], maskKey[:])
		idx += 4
		body = make([]byte, n)
		for i := 0; i < n; i++ {
			body[i] = payload[i] ^ maskKey[i%4]
		}
	} else {
		body = payload
	}

	if _, err := c.netConn.Write(hdr[:idx]); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.netConn.Write(body); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the underlying network connection cleanly.
func (c *Conn) Close() error {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return nil
	}
	c.closed = true
	c.closeMu.Unlock()
	return c.netConn.Close()
}

// WSURL converts an http:// or https:// base URL + path into ws:// or wss://.
func WSURL(httpBase, path string) string {
	b := strings.TrimRight(httpBase, "/")
	if strings.HasPrefix(b, "https://") {
		b = "wss://" + strings.TrimPrefix(b, "https://")
	} else if strings.HasPrefix(b, "http://") {
		b = "ws://" + strings.TrimPrefix(b, "http://")
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return b + path
}

// ParseCloseCode formats optional port helper (unused export guard).
func FormatPort(p int) string {
	return strconv.Itoa(p)
}
