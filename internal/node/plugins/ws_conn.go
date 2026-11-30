package plugins

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/net/http/httpguts"
)

const (
	wsDefaultMaxFrameBytes   = 1 << 20
	wsHardMaxFrameBytes      = 2 << 20
	wsDefaultHandshakeTimout = 15 * time.Second
	wsMagicGUID              = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

	wsOpContinuation = 0x0
	wsOpText         = 0x1
	wsOpBinary       = 0x2
	wsOpClose        = 0x8
	wsOpPing         = 0x9
	wsOpPong         = 0xA
)

// WSFrame is one decoded WebSocket message frame.
type WSFrame struct {
	Type string // "text" or "binary"
	Data []byte
}

// WSDialer establishes SSRF-safe RFC 6455 WebSocket connections.
type WSDialer struct {
	AllowLoopback    bool
	AllowInsecure    bool
	TLSConfig        *tls.Config
	HandshakeTimeout time.Duration
	MaxFrameBytes    int
}

// WSConn is a single RFC 6455 client WebSocket connection.
type WSConn struct {
	conn          net.Conn
	br            *bufio.Reader
	maxFrameBytes int
	writeMu       sync.Mutex
	closeOnce     sync.Once
}

// WSOriginAllowed validates rawURL against the plugin's declared wss:// origins.
func WSOriginAllowed(rawURL string, declaredOrigins []string, allowInsecure bool) (*url.URL, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || len(rawURL) > 2048 || strings.ContainsFunc(rawURL, unicode.IsControl) {
		return nil, scriptInvalid("invalid WebSocket URL")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.User != nil || u.Hostname() == "" {
		return nil, scriptInvalid("invalid WebSocket URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "wss" && !(allowInsecure && scheme == "ws") {
		return nil, scriptPermission("WebSocket connections require wss://")
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		if scheme == "wss" {
			port = "443"
		} else {
			port = "80"
		}
	}
	for _, declared := range declaredOrigins {
		if wsOriginMatches(scheme, host, port, declared, allowInsecure) {
			return u, nil
		}
	}
	return nil, scriptPermission("WebSocket endpoint is outside declared origins")
}

func wsOriginMatches(scheme, host, port, declared string, allowInsecure bool) bool {
	d := strings.ToLower(strings.TrimSpace(declared))
	dScheme := "wss"
	rest, ok := strings.CutPrefix(d, "wss://")
	if !ok {
		if !allowInsecure {
			return false
		}
		rest, ok = strings.CutPrefix(d, "ws://")
		if !ok {
			return false
		}
		dScheme = "ws"
	}
	if dScheme != scheme {
		return false
	}
	dHost, dPort := rest, ""
	if idx := strings.LastIndex(rest, ":"); idx >= 0 {
		dHost, dPort = rest[:idx], rest[idx+1:]
	}
	if dPort == "" {
		if dScheme == "wss" {
			dPort = "443"
		} else {
			dPort = "80"
		}
	}
	if dPort != port {
		return false
	}
	if suffix, wild := strings.CutPrefix(dHost, "*."); wild {
		return len(host) > len(suffix)+1 && strings.HasSuffix(host, "."+suffix)
	}
	return host == dHost
}

func isBlockedWSIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func wsAcceptKey(key string) string {
	sum := sha1.Sum([]byte(key + wsMagicGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// Dial connects to u, performs the RFC 6455 Upgrade handshake, and returns a WSConn.
func (d WSDialer) Dial(ctx context.Context, u *url.URL, headers map[string]string, subprotocols []string) (*WSConn, error) {
	if u == nil || u.Hostname() == "" {
		return nil, scriptInvalid("invalid WebSocket URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "wss" && !(d.AllowInsecure && scheme == "ws") {
		return nil, scriptPermission("WebSocket connections require wss://")
	}
	timeout := d.HandshakeTimeout
	if timeout <= 0 {
		timeout = wsDefaultHandshakeTimout
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if scheme == "wss" {
			port = "443"
		} else {
			port = "80"
		}
	}

	ips, err := net.DefaultResolver.LookupIPAddr(dialCtx, host)
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("resolve WebSocket host: %w", err)
	}
	var dialAddr string
	for _, addr := range ips {
		if !d.AllowLoopback && isBlockedWSIP(addr.IP) {
			continue
		}
		dialAddr = net.JoinHostPort(addr.IP.String(), port)
		break
	}
	if dialAddr == "" {
		return nil, scriptPermission("WebSocket target resolved to a blocked network address")
	}

	var netDialer net.Dialer
	rawConn, err := netDialer.DialContext(dialCtx, "tcp", dialAddr)
	if err != nil {
		return nil, err
	}
	if scheme == "wss" {
		tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host}
		if d.TLSConfig != nil {
			tlsCfg = d.TLSConfig.Clone()
			if tlsCfg.ServerName == "" {
				tlsCfg.ServerName = host
			}
		}
		tlsConn := tls.Client(rawConn, tlsCfg)
		if err := tlsConn.HandshakeContext(dialCtx); err != nil {
			_ = rawConn.Close()
			return nil, err
		}
		rawConn = tlsConn
	}

	if deadline, ok := dialCtx.Deadline(); ok {
		_ = rawConn.SetDeadline(deadline)
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		_ = rawConn.Close()
		return nil, err
	}
	secKey := base64.StdEncoding.EncodeToString(nonce[:])

	reqURI := u.RequestURI()
	if reqURI == "" {
		reqURI = "/"
	}
	var reqBuf strings.Builder
	fmt.Fprintf(&reqBuf, "GET %s HTTP/1.1\r\n", reqURI)
	fmt.Fprintf(&reqBuf, "Host: %s\r\n", u.Host)
	reqBuf.WriteString("Upgrade: websocket\r\n")
	reqBuf.WriteString("Connection: Upgrade\r\n")
	fmt.Fprintf(&reqBuf, "Sec-WebSocket-Key: %s\r\n", secKey)
	reqBuf.WriteString("Sec-WebSocket-Version: 13\r\n")
	if len(subprotocols) > 0 {
		clean := make([]string, 0, len(subprotocols))
		for _, p := range subprotocols {
			p = strings.TrimSpace(p)
			if p != "" && httpguts.ValidHeaderFieldValue(p) {
				clean = append(clean, p)
			}
		}
		if len(clean) > 0 {
			fmt.Fprintf(&reqBuf, "Sec-WebSocket-Protocol: %s\r\n", strings.Join(clean, ", "))
		}
	}
	for name, value := range headers {
		canonical := http.CanonicalHeaderKey(strings.TrimSpace(name))
		switch strings.ToLower(canonical) {
		case "", "host", "upgrade", "connection", "sec-websocket-key", "sec-websocket-version", "sec-websocket-accept", "sec-websocket-protocol":
			continue
		}
		if !httpguts.ValidHeaderFieldName(canonical) || !httpguts.ValidHeaderFieldValue(value) {
			_ = rawConn.Close()
			return nil, scriptInvalid("invalid WebSocket handshake header")
		}
		fmt.Fprintf(&reqBuf, "%s: %s\r\n", canonical, value)
	}
	reqBuf.WriteString("\r\n")

	if _, err := io.WriteString(rawConn, reqBuf.String()); err != nil {
		_ = rawConn.Close()
		return nil, err
	}
	br := bufio.NewReaderSize(rawConn, 16*1024)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		_ = rawConn.Close()
		return nil, err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols ||
		!strings.EqualFold(resp.Header.Get("Upgrade"), "websocket") ||
		!strings.Contains(strings.ToLower(resp.Header.Get("Connection")), "upgrade") ||
		resp.Header.Get("Sec-WebSocket-Accept") != wsAcceptKey(secKey) {
		_ = rawConn.Close()
		return nil, fmt.Errorf("WebSocket handshake rejected (HTTP %d)", resp.StatusCode)
	}
	_ = rawConn.SetDeadline(time.Time{})

	maxBytes := d.MaxFrameBytes
	if maxBytes <= 0 {
		maxBytes = wsDefaultMaxFrameBytes
	}
	if maxBytes > wsHardMaxFrameBytes {
		maxBytes = wsHardMaxFrameBytes
	}
	return &WSConn{conn: rawConn, br: br, maxFrameBytes: maxBytes}, nil
}

// ReadFrame reads the next complete text or binary WebSocket message, handling
// fragmentation and control frames (Ping -> Pong, Close -> io.EOF).
func (w *WSConn) ReadFrame(ctx context.Context) (WSFrame, error) {
	stop := context.AfterFunc(ctx, func() {
		_ = w.conn.SetReadDeadline(time.Now())
	})
	defer func() {
		if !stop() && ctx.Err() == nil {
			_ = w.conn.SetReadDeadline(time.Time{})
		}
	}()

	var msgType string
	var assembled []byte
	for {
		fin, opcode, payload, err := w.readRawFrame()
		if err != nil {
			if ctx.Err() != nil {
				return WSFrame{}, ctx.Err()
			}
			return WSFrame{}, err
		}
		switch opcode {
		case wsOpPing:
			_ = w.writeRawFrame(wsOpPong, payload)
			continue
		case wsOpPong:
			continue
		case wsOpClose:
			_ = w.writeRawFrame(wsOpClose, nil)
			return WSFrame{}, io.EOF
		case wsOpText, wsOpBinary:
			if msgType != "" {
				return WSFrame{}, errors.New("unexpected interleaved WebSocket data frame")
			}
			if opcode == wsOpText {
				msgType = "text"
			} else {
				msgType = "binary"
			}
			assembled = append(assembled, payload...)
		case wsOpContinuation:
			if msgType == "" {
				return WSFrame{}, errors.New("unexpected WebSocket continuation frame")
			}
			if len(assembled)+len(payload) > w.maxFrameBytes {
				return WSFrame{}, errors.New("WebSocket message exceeds max frame size")
			}
			assembled = append(assembled, payload...)
		default:
			return WSFrame{}, fmt.Errorf("unsupported WebSocket opcode %d", opcode)
		}
		if fin {
			return WSFrame{Type: msgType, Data: assembled}, nil
		}
	}
}

func (w *WSConn) readRawFrame() (fin bool, opcode byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err := io.ReadFull(w.br, hdr[:]); err != nil {
		return false, 0, nil, err
	}
	fin = hdr[0]&0x80 != 0
	opcode = hdr[0] & 0x0F
	masked := hdr[1]&0x80 != 0
	length := uint64(hdr[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(w.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(w.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > uint64(w.maxFrameBytes) {
		return false, 0, nil, errors.New("WebSocket frame exceeds max size")
	}
	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(w.br, maskKey[:]); err != nil {
			return false, 0, nil, err
		}
	}
	if length > 0 {
		payload = make([]byte, length)
		if _, err := io.ReadFull(w.br, payload); err != nil {
			return false, 0, nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= maskKey[i%4]
			}
		}
	}
	return fin, opcode, payload, nil
}

// WriteFrame sends a masked client text or binary frame.
func (w *WSConn) WriteFrame(frame WSFrame) error {
	var op byte = wsOpText
	if frame.Type == "binary" {
		op = wsOpBinary
	}
	return w.writeRawFrame(op, frame.Data)
}

func (w *WSConn) writeRawFrame(opcode byte, payload []byte) error {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	if len(payload) > w.maxFrameBytes {
		return errors.New("outbound WebSocket frame exceeds max size")
	}
	var maskKey [4]byte
	if _, err := rand.Read(maskKey[:]); err != nil {
		return err
	}
	header := make([]byte, 0, 14)
	header = append(header, 0x80|opcode)
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, 0x80|byte(n))
	case n <= 65535:
		header = append(header, 0x80|126, byte(n>>8), byte(n))
	default:
		header = append(header, 0x80|127, 0, 0, 0, 0, 0, 0, 0, 0)
		binary.BigEndian.PutUint64(header[len(header)-8:], uint64(n))
	}
	header = append(header, maskKey[:]...)
	out := make([]byte, len(header)+n)
	copy(out, header)
	for i := 0; i < n; i++ {
		out[len(header)+i] = payload[i] ^ maskKey[i%4]
	}
	_ = w.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	_, err := w.conn.Write(out)
	_ = w.conn.SetWriteDeadline(time.Time{})
	return err
}

// Close sends a WebSocket close frame and closes the underlying connection.
func (w *WSConn) Close() error {
	var err error
	w.closeOnce.Do(func() {
		_ = w.writeRawFrame(wsOpClose, nil)
		err = w.conn.Close()
	})
	return err
}
