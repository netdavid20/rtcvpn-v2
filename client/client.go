package client

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

type Client struct {
	xmpp   *XmppClient
	peer   *Peer
	mu     sync.Mutex
	streams map[uint32]net.Conn
	nextID uint32
	buf    []byte
	pending map[uint32]chan struct{}
	closed chan struct{}
}

func Run(phone, serverPhone, listenAddr string) error {
	token, err := loginWithPhoneOnly(phone)
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	fmt.Println("[client] login OK, exp:", time.Unix(jwtExp(token), 0))
	x, err := ConnectXmpp(phone, token)
	if err != nil {
		return fmt.Errorf("XMPP: %w", err)
	}
	defer x.Close()
	serverJID := buildJID(serverPhone)
	c := &Client{
		xmpp: x,
		streams: make(map[uint32]net.Conn),
		pending: make(map[uint32]chan struct{}),
		closed: make(chan struct{}),
	}
	peer, err := NewOfferer(x, serverJID, c.onPeerMessage, func() {
		fmt.Println("[client] peer cerrado")
	})
	if err != nil {
		return fmt.Errorf("WebRTC: %w", err)
	}
	c.peer = peer
	defer peer.Close()
	fmt.Println("[client] WebRTC conectado, esperando DataChannel...")
	time.Sleep(2 * time.Second)
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return err
	}
	fmt.Println("[client] SOCKS5 en", listenAddr, "-> usa 127.0.0.1:1080 en el navegador / apps")
	go c.pingLoop()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		go c.handleSocks(conn)
	}
}

func (c *Client) pingLoop() {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-c.closed:
			return
		case <-t.C:
			c.peer.Send(encodePing())
		}
	}
}

func (c *Client) onPeerMessage(data []byte) {
	c.buf = append(c.buf, data...)
	for {
		f := decodeFrame(c.buf)
		if f == nil {
			return
		}
		c.buf = append(c.buf[:0], c.buf[f.Consumed:]...)
		switch f.Type {
		case FrameOpened:
			c.mu.Lock()
			if ch, ok := c.pending[f.StreamID]; ok {
				close(ch)
				delete(c.pending, f.StreamID)
			}
			c.mu.Unlock()
		case FrameData:
			c.mu.Lock()
			conn, ok := c.streams[f.StreamID]
			c.mu.Unlock()
			if ok && conn != nil {
				conn.Write(f.Payload)
			}
		case FrameClose, FrameErr:
			c.mu.Lock()
			conn, ok := c.streams[f.StreamID]
			if ok {
				delete(c.streams, f.StreamID)
			}
			if ch, ok2 := c.pending[f.StreamID]; ok2 {
				close(ch)
				delete(c.pending, f.StreamID)
			}
			c.mu.Unlock()
			if ok && conn != nil {
				conn.Close()
			}
		case FramePing:
			c.peer.Send(encodePong())
		}
	}
}

func (c *Client) handleSocks(conn net.Conn) {
	defer conn.Close()
	br := bufio.NewReader(conn)
	// greeting
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(br, hdr); err != nil {
		return
	}
	nmethods := int(hdr[1])
	methods := make([]byte, nmethods)
	if _, err := io.ReadFull(br, methods); err != nil {
		return
	}
	conn.Write([]byte{0x05, 0x00})
	// request
	req := make([]byte, 4)
	if _, err := io.ReadFull(br, req); err != nil {
		return
	}
	if req[0] != 0x05 || req[1] != 0x01 {
		return
	}
	var host string
	switch req[3] {
	case 0x01:
		ip := make([]byte, 4)
		io.ReadFull(br, ip)
		host = net.IP(ip).String()
	case 0x03:
		lb := make([]byte, 1)
		io.ReadFull(br, lb)
		name := make([]byte, int(lb[0]))
		io.ReadFull(br, name)
		host = string(name)
	case 0x04:
		ip := make([]byte, 16)
		io.ReadFull(br, ip)
		host = net.IP(ip).String()
	default:
		return
	}
	portBytes := make([]byte, 2)
	io.ReadFull(br, portBytes)
	port := binary.BigEndian.Uint16(portBytes)
	target := net.JoinHostPort(host, strconv.Itoa(int(port)))
	sid := atomic.AddUint32(&c.nextID, 1)
	if sid == 0 {
		sid = atomic.AddUint32(&c.nextID, 1)
	}
	wait := make(chan struct{})
	c.mu.Lock()
	c.streams[sid] = conn
	c.pending[sid] = wait
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.streams, sid)
		delete(c.pending, sid)
		c.mu.Unlock()
		c.peer.Send(encodeClose(sid))
	}()
	if err := c.peer.Send(encodeOpen(sid, target)); err != nil {
		conn.Write([]byte{0x05, 0x01, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	select {
	case <-wait:
	case <-ctx.Done():
		conn.Write([]byte{0x05, 0x04, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	// check if closed by error - if stream removed, fail
	c.mu.Lock()
	_, still := c.streams[sid]
	c.mu.Unlock()
	if !still {
		conn.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	// pipe conn -> peer
	buf := make([]byte, 8192)
	for {
		conn.SetReadDeadline(time.Now().Add(120 * time.Second))
		n, err := br.Read(buf)
		if n > 0 {
			for _, fr := range chunked(sid, buf[:n]) {
				if err := c.peer.Send(fr); err != nil {
					return
				}
			}
		}
		if err != nil {
			return
		}
	}
}
