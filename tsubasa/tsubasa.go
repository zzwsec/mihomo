package outbound

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/crypto"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/metacubex/mihomo/component/dialer"
	"github.com/metacubex/mihomo/component/resolver"
	C "github.com/metacubex/mihomo/constant"
)

type TsubasaOption struct {
	BasicOption
	Name      string `proxy:"name"`
	Server    string `proxy:"server"`
	Port      int    `proxy:"port"`
	Password  string `proxy:"password"`
	Transport string `proxy:"transport,omitempty"`
	UDP       bool   `proxy:"udp,omitempty"`
	Paths     int    `proxy:"paths,omitempty"`
	FEC       bool   `proxy:"fec,omitempty"`
	HARQ      bool   `proxy:"harq,omitempty"`
	Streams   bool   `proxy:"streams,omitempty"`
	MTU       int    `proxy:"mtu,omitempty"`
	Obfs      string `proxy:"obfs,omitempty"`
	Prefix    string `proxy:"obfs-prefix,omitempty"`
}

type Tsubasa struct {
	*Base
	opt     TsubasaOption
	mu      sync.Mutex
	session *tsSession
	closed  bool
}

type tsSession struct {
	ready  chan struct{}
	cancel context.CancelFunc
	client *relay.Client
	err    error
}

func NewTsubasa(o TsubasaOption) (*Tsubasa, error) {
	if o.Server == "" || o.Port < 1 || o.Port > 65535 || o.Password == "" {
		return nil, errors.New("tsubasa: server, port and password are required")
	}
	if o.Paths < 1 || o.Paths > 16 || o.MTU < 1200 || o.MTU > 65507 {
		return nil, errors.New("tsubasa: invalid paths or MTU")
	}
	if !o.Streams || (o.Transport != "" && o.Transport != "udp") || o.DialerProxy != "" || o.Interface != "" || o.RoutingMark != 0 {
		return nil, errors.New("tsubasa: requires streams over UDP and global routing settings")
	}
	switch o.Obfs {
	case "tls", "none":
		o.Prefix = o.Obfs
	case "true", "1":
		if o.Prefix == "" {
			o.Prefix = "tls"
		}
	case "", "false", "0", "plain":
		o.Prefix = ""
	default:
		return nil, errors.New("tsubasa: unexpected obfs value")
	}
	if o.Prefix != "" && o.Prefix != "tls" && o.Prefix != "none" {
		return nil, errors.New("tsubasa: invalid obfs-prefix")
	}
	b := NewBase(BaseOption{Name: o.Name, Addr: net.JoinHostPort(o.Server, strconv.Itoa(o.Port)), Type: C.Tsubasa, ProviderName: o.ProviderName, UDP: o.UDP, Prefer: o.IPVersion})
	return &Tsubasa{Base: b, opt: o}, nil
}

// Use the official relay for streams only. The relay's application packet reader
// must wake when the session ends; it is not a second TUN device.
type streamOnly struct{ ctx context.Context }

func (p streamOnly) ReadPacket() ([]byte, error) { <-p.ctx.Done(); return nil, p.ctx.Err() }
func (streamOnly) WritePacket([]byte) error      { return nil }
func (streamOnly) Close() error                  { return nil }

func (t *Tsubasa) connect(ctx context.Context) (*relay.Client, error) {
	o := t.opt
	ip, err := resolveIPWithResolver(ctx, o.Server, t.prefer, resolver.ProxyServerHostResolver)
	if err != nil {
		return nil, err
	}
	win, err := relay.ParseWindowIPTotal("auto")
	if err != nil {
		return nil, err
	}
	policy, err := relay.ParsePolicy("auto")
	if err != nil {
		return nil, err
	}
	cfg := relay.Config{
		PSK: crypto.DerivePSK(o.Password), Win: win, Policy: policy, Calibrate: true,
		Paths: o.Paths, MaxWire: o.MTU, Transport: "udp", Obfs: o.Prefix != "", ObfsPrefix: o.Prefix,
		FEC: relay.FECConfig{Enabled: o.FEC, HARQ: o.HARQ},
		// Mihomo's global socket hook applies the selected WAN and routing mark.
		Control: dialer.ICMPControl(ip), Logger: log.New(io.Discard, "", 0),
	}
	if err = cfg.Validate(); err != nil {
		return nil, err
	}
	peer := &net.UDPAddr{IP: ip.AsSlice(), Port: o.Port}
	c := relay.NewPacketClient(streamOnly{ctx}, []*net.UDPAddr{peer}, cfg, 15*time.Second)
	if err = c.Start(ctx); err != nil {
		return nil, err
	}
	if !c.StreamsAvailable() {
		return nil, errors.New("tsubasa: server needs streams enabled")
	}
	return c, nil
}

// Dialers share one handshake. Cancelling one request must not cancel its peers.
func (t *Tsubasa) acquire(ctx context.Context) (*relay.Client, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil, net.ErrClosed
	}
	if t.session == nil {
		life, cancel := context.WithCancel(context.Background())
		s := &tsSession{ready: make(chan struct{}), cancel: cancel}
		t.session = s
		go func() {
			timer := time.AfterFunc(20*time.Second, cancel)
			s.client, s.err = t.connect(life)
			if !timer.Stop() {
				s.err = context.DeadlineExceeded
			}
			if s.err != nil {
				cancel()
				t.mu.Lock()
				if t.session == s {
					t.session = nil
				}
				t.mu.Unlock()
			}
			close(s.ready)
		}()
	}
	s := t.session
	t.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.ready:
		return s.client, s.err
	}
}

func (t *Tsubasa) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	if t.session != nil {
		t.session.cancel()
	}
	return nil
}

func (t *Tsubasa) DialContext(ctx context.Context, m *C.Metadata) (C.Conn, error) {
	c, err := t.acquire(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := c.OpenStream(m.RemoteAddress())
	if err != nil {
		return nil, err
	}
	return NewConn(conn, t), nil
}

func (t *Tsubasa) ListenPacketContext(ctx context.Context, m *C.Metadata) (C.PacketConn, error) {
	if !t.opt.UDP {
		return nil, C.ErrNotSupport
	}
	if err := t.ResolveUDP(ctx, m); err != nil {
		return nil, err
	}
	remote := m.UDPAddr()
	if remote == nil {
		return nil, errors.New("tsubasa: unresolved UDP destination")
	}
	c, err := t.acquire(ctx)
	if err != nil {
		return nil, err
	}
	flow, err := c.OpenUDP(remote.String())
	if err != nil {
		return nil, err
	}
	return NewPacketConn(&tsPacket{DatagramFlow: flow, remote: remote}, t), nil
}

type tsPacket struct {
	relay.DatagramFlow
	remote *net.UDPAddr
}

func (p *tsPacket) ReadFrom(b []byte) (int, net.Addr, error) {
	data, err := p.ReadDatagram()
	if err != nil {
		return 0, nil, err
	}
	return copy(b, data), p.remote, nil
}
func (p *tsPacket) WriteTo(b []byte, a net.Addr) (int, error) {
	if a != nil && a.String() != p.remote.String() {
		return 0, errors.New("tsubasa: UDP destination changed")
	}
	if err := p.SendDatagram(b); err != nil {
		return 0, err
	}
	return len(b), nil
}
func (p *tsPacket) LocalAddr() net.Addr              { return &net.UDPAddr{} }
func (p *tsPacket) SetWriteDeadline(time.Time) error { return nil }
func (p *tsPacket) SetDeadline(d time.Time) error    { return p.SetReadDeadline(d) }
