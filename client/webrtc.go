package client

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/pion/webrtc/v3"
)

type Peer struct {
	pc *webrtc.PeerConnection
	dc *webrtc.DataChannel
	mu sync.Mutex
	onMsg func([]byte)
	onClose func()
}

func buildPeer(turn *TurnCreds) (*webrtc.PeerConnection, error) {
	var servers []webrtc.ICEServer
	if turn != nil && len(turn.URIs) > 0 {
		servers = append(servers, webrtc.ICEServer{
			URLs: turn.URIs, Username: turn.Username, Credential: turn.Password,
		})
	}
	cfg := webrtc.Configuration{ICEServers: servers}
	m := &webrtc.MediaEngine{}
	if err := m.RegisterDefaultCodecs(); err != nil {
		return nil, err
	}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(m))
	return api.NewPeerConnection(cfg)
}

func NewOfferer(x *XmppClient, serverJID string, onMsg func([]byte), onClose func()) (*Peer, error) {
	turn, err := x.FetchTurnCreds()
	if err != nil {
		return nil, fmt.Errorf("TURN: %w", err)
	}
	pc, err := buildPeer(turn)
	if err != nil {
		return nil, err
	}
	p := &Peer{pc: pc, onMsg: onMsg, onClose: onClose}
	dc, err := pc.CreateDataChannel("tunnel", nil)
	if err != nil {
		pc.Close()
		return nil, err
	}
	p.dc = dc
	dc.OnOpen(func() {})
	dc.OnMessage(func(m webrtc.DataChannelMessage) {
		if p.onMsg != nil {
			cp := make([]byte, len(m.Data))
			copy(cp, m.Data)
			p.onMsg(cp)
		}
	})
	dc.OnClose(func() {
		if p.onClose != nil {
			p.onClose()
		}
	})
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		j, _ := c.ToJSON()
		b, _ := json.Marshal(j)
		x.SendMessage(serverJID, "CAND:"+base64.StdEncoding.EncodeToString(b))
	})
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateFailed || s == webrtc.PeerConnectionStateClosed {
			if p.onClose != nil {
				p.onClose()
			}
		}
	})
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		pc.Close()
		return nil, err
	}
	if err := pc.SetLocalDescription(offer); err != nil {
		pc.Close()
		return nil, err
	}
	<-webrtc.GatheringCompletePromise(pc)
	sdp := pc.LocalDescription().SDP
	if err := x.SendMessage(serverJID, "OFFER:"+base64.StdEncoding.EncodeToString([]byte(sdp))); err != nil {
		pc.Close()
		return nil, err
	}
	go p.waitAnswer(x, serverJID)
	return p, nil
}

func (p *Peer) waitAnswer(x *XmppClient, serverJID string) {
	timeout := time.NewTimer(30 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case <-timeout.C:
			return
		default:
		}
		msg, ok := x.RecvMessage(2 * time.Second)
		if !ok {
			return
		}
		if msg == "" {
			continue
		}
		if len(msg) > 7 && msg[:7] == "ANSWER:" {
			raw, err := base64.StdEncoding.DecodeString(msg[7:])
			if err != nil {
				continue
			}
			ans := webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: string(raw)}
			p.pc.SetRemoteDescription(ans)
			return
		}
		if len(msg) > 5 && msg[:5] == "CAND:" {
			raw, err := base64.StdEncoding.DecodeString(msg[5:])
			if err != nil {
				continue
			}
			var cand webrtc.ICECandidateInit
			if err := json.Unmarshal(raw, &cand); err != nil {
				continue
			}
			p.pc.AddICECandidate(cand)
		}
	}
}

func (p *Peer) Send(data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dc == nil || p.dc.ReadyState() != webrtc.DataChannelStateOpen {
		return fmt.Errorf("DataChannel no abierto")
	}
	return p.dc.Send(data)
}

func (p *Peer) Close() {
	if p.pc != nil {
		p.pc.Close()
	}
}
