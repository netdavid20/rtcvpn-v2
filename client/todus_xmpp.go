package client

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type XmppClient struct {
	phone   string
	jid     string
	token   string
	conn    *tls.Conn
	writeMu sync.Mutex
	msgCh   chan string
	iqCh    chan string
	done    chan struct{}
	dead    chan struct{}
	deadOnce sync.Once
}

func ConnectXmpp(phone, token string) (*XmppClient, error) {
	p := normalizePhone(phone)
	jid := buildJID(p)
	rawConn, err := net.DialTimeout("tcp", net.JoinHostPort(xmppHost, strconv.Itoa(xmppPort)), 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("XMPP TCP: %w", err)
	}
	tlsConf := &tls.Config{InsecureSkipVerify: true, ServerName: xmppHost, MinVersion: tls.VersionTLS12}
	conn := tls.Client(rawConn, tlsConf)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := conn.HandshakeContext(ctx); err != nil {
		rawConn.Close()
		return nil, fmt.Errorf("XMPP TLS: %w", err)
	}
	x := &XmppClient{
		phone: p, jid: jid, token: token, conn: conn,
		msgCh: make(chan string, 256),
		iqCh:  make(chan string, 64),
		done:  make(chan struct{}),
		dead:  make(chan struct{}),
	}
	if err := x.handshake(); err != nil {
		conn.Close()
		return nil, err
	}
	go x.readLoop()
	go x.heartbeatLoop()
	return x, nil
}

func (x *XmppClient) handshake() error {
	x.writeRaw("<stream:stream xmlns='jc' o='im.todus.cu' xmlns:stream='x1' v='1.0'>")
	if _, err := x.readUntil("<stream:features>"); err != nil {
		return fmt.Errorf("stream open: %w", err)
	}
	authstr := append([]byte{0}, []byte(x.phone)...)
	authstr = append(authstr, 0)
	authstr = append(authstr, []byte(x.token)...)
	b64 := base64.StdEncoding.EncodeToString(authstr)
	x.writeRaw("<ah xmlns='ah:ns' e='PLAIN'>" + b64 + "</ah>")
	resp, err := x.readUntilAny("<ok", "<not-authorized", "<failure")
	if err != nil {
		return fmt.Errorf("SASL read: %w", err)
	}
	if strings.Contains(resp, "<not-authorized") || strings.Contains(resp, "<failure") {
		return fmt.Errorf("XMPP auth rechazada")
	}
	x.writeRaw("<stream:stream xmlns='jc' o='im.todus.cu' xmlns:stream='x1' v='1.0'>")
	if _, err := x.readUntil("<stream:features>"); err != nil {
		return fmt.Errorf("stream restart: %w", err)
	}
	bindID := randomID(12)
	resource := md5Hex(x.phone) + "_Android"
	x.writeRaw("<iq i='" + bindID + "' t='set'><b1 xmlns='x4'><re>" + resource + "</re></b1></iq>")
	if _, err := x.readUntil("</iq>"); err != nil {
		return fmt.Errorf("bind: %w", err)
	}
	x.writeRaw("<p/>")
	return nil
}

func (x *XmppClient) writeRaw(s string) error {
	x.writeMu.Lock()
	defer x.writeMu.Unlock()
	x.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := x.conn.Write([]byte(s))
	return err
}

func (x *XmppClient) readUntil(terminator string) (string, error) {
	br := bufio.NewReader(x.conn)
	var sb strings.Builder
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		x.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		b, err := br.ReadByte()
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return "", err
		}
		sb.WriteByte(b)
		if strings.Contains(sb.String(), terminator) {
			return sb.String(), nil
		}
	}
	return "", fmt.Errorf("timeout esperando %s", terminator)
}

func (x *XmppClient) readUntilAny(terminators ...string) (string, error) {
	br := bufio.NewReader(x.conn)
	var sb strings.Builder
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		x.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		b, err := br.ReadByte()
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return "", err
		}
		sb.WriteByte(b)
		s := sb.String()
		for _, t := range terminators {
			if strings.Contains(s, t) {
				return s, nil
			}
		}
	}
	return "", fmt.Errorf("timeout")
}

func (x *XmppClient) readLoop() {
	br := bufio.NewReader(x.conn)
	var accum strings.Builder
	for {
		select {
		case <-x.done:
			return
		case <-x.dead:
			return
		default:
		}
		x.conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		b, err := br.ReadByte()
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			x.markDead()
			return
		}
		if b == ' ' || b == '\n' || b == '\r' || b == '\t' {
			if accum.Len() == 0 {
				continue
			}
		}
		accum.WriteByte(b)
		for {
			stanza, rest := extractStanza(accum.String())
			if stanza == "" {
				break
			}
			accum.Reset()
			accum.WriteString(rest)
			x.dispatchStanza(stanza)
		}
	}
}

func (x *XmppClient) heartbeatLoop() {
	for {
		time.Sleep(45 * time.Second)
		select {
		case <-x.done:
			return
		case <-x.dead:
			return
		default:
		}
		if err := x.writeRaw(" "); err != nil {
			x.markDead()
			return
		}
	}
}

func (x *XmppClient) markDead() {
	x.deadOnce.Do(func() {
		close(x.dead)
		close(x.msgCh)
		close(x.iqCh)
	})
}

func (x *XmppClient) dispatchStanza(stanza string) {
	if strings.HasPrefix(stanza, "<m ") || strings.HasPrefix(stanza, "<m>") {
		body := extractMessageBody(stanza)
		if body != "" {
			select {
			case x.msgCh <- body:
			default:
			}
		}
	} else if strings.HasPrefix(stanza, "<iq ") || strings.HasPrefix(stanza, "<iq>") {
		select {
		case x.iqCh <- stanza:
		default:
		}
	}
}

func extractMessageBody(stanza string) string {
	start := strings.Index(stanza, "<b")
	if start < 0 {
		return ""
	}
	gt := strings.Index(stanza[start:], ">")
	if gt < 0 {
		return ""
	}
	if strings.HasSuffix(stanza[start:start+gt+1], "/>") {
		return ""
	}
	content := stanza[start+gt+1:]
	depth := 1
	idx := 0
	for idx < len(content) {
		nextOpen := strings.Index(content[idx:], "<b")
		nextClose := strings.Index(content[idx:], "</b>")
		if nextClose < 0 {
			break
		}
		if nextOpen >= 0 && nextOpen < nextClose {
			depth++
			idx += nextOpen + 2
			continue
		}
		depth--
		if depth == 0 {
			return unescapeXML(content[:idx+nextClose])
		}
		idx += nextClose + 4
	}
	return unescapeXML(content)
}

func extractStanza(s string) (string, string) {
	start := strings.Index(s, "<")
	if start < 0 {
		return "", s
	}
	after := s[start:]
	if sc := strings.Index(after, "/>"); sc >= 0 {
		if gt := strings.Index(after, ">"); gt < 0 || sc < gt {
			total := sc + 2
			return after[:total], s[:start] + after[total:]
		}
	}
	closeOpen := strings.Index(after, ">")
	if closeOpen < 0 {
		return "", s
	}
	tagName := after[1:closeOpen]
	if sp := strings.IndexAny(tagName, " \t"); sp >= 0 {
		tagName = tagName[:sp]
	}
	tagName = strings.TrimSuffix(tagName, "/")
	closeTag := "</" + tagName + ">"
	end := strings.Index(after, closeTag)
	if end < 0 {
		return "", s
	}
	total := end + len(closeTag)
	return after[:total], s[:start] + after[total:]
}

func (x *XmppClient) SendMessage(toJID, body string) error {
	id := randomID(16)
	stanza := "<m o='" + toJID + "' t='c' i='" + id + "' xmlns='jc'>" +
		"<k xmlns='x8'/>" +
		"<b>" + escapeXML(body) + "</b>" +
		"</m>"
	return x.writeRaw(stanza)
}

func (x *XmppClient) SendIQ(to, payload string) (string, error) {
	id := randomID(12)
	iq := "<iq i='" + id + "' t='get' o='" + to + "'>" + payload + "</iq>"
	x.writeRaw(iq)
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-deadline.C:
			return "", fmt.Errorf("IQ timeout")
		case resp, ok := <-x.iqCh:
			if !ok {
				return "", fmt.Errorf("IQ channel cerrado")
			}
			if strings.Contains(resp, id) {
				return resp, nil
			}
		}
	}
}

func (x *XmppClient) FetchTurnCreds() (*TurnCreds, error) {
	payload := "<query xmlns='todus:turn:cred' userId='" + x.jid + "'/>"
	resp, err := x.SendIQ(turnJID, payload)
	if err != nil {
		return nil, fmt.Errorf("TURN IQ: %w", err)
	}
	re := regexp.MustCompile(`(?s)<query[^>]*xmlns=['"]todus:turn:cred['"][^>]*>(.*?)</query>`)
	m := re.FindStringSubmatch(resp)
	if m == nil {
		return nil, fmt.Errorf("TURN IQ sin <query>")
	}
	b64content := strings.TrimSpace(m[1])
	decoded, err := base64.StdEncoding.DecodeString(b64content)
	if err != nil {
		return nil, fmt.Errorf("TURN base64: %w", err)
	}
	var raw turnCredsRaw
	if err := json.Unmarshal(decoded, &raw); err != nil {
		return nil, fmt.Errorf("TURN JSON: %w", err)
	}
	creds := &TurnCreds{Username: raw.Username, Password: raw.Password, TTL: raw.TTL}
	for _, u := range raw.URIs {
		uri := u.URI
		if u.Proto == "tcp" && !strings.Contains(uri, "transport=tcp") {
			uri += "?transport=tcp"
		}
		creds.URIs = append(creds.URIs, uri)
	}
	return creds, nil
}

func (x *XmppClient) RecvMessage(timeout time.Duration) (string, bool) {
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case msg, ok := <-x.msgCh:
		return msg, ok
	case <-t.C:
		return "", true
	case <-x.done:
		return "", false
	}
}

func (x *XmppClient) JID() string   { return x.jid }
func (x *XmppClient) Phone() string { return x.phone }
func (x *XmppClient) IsClosed() bool {
	select {
	case <-x.done:
		return true
	case <-x.dead:
		return true
	default:
		return false
	}
}
func (x *XmppClient) Close() {
	select {
	case <-x.done:
	default:
		close(x.done)
	}
	x.conn.Close()
	x.markDead()
}
