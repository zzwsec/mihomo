package adapter_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/AFK-in-RL/tsubasa/crypto"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/common/convert"
	C "github.com/metacubex/mihomo/constant"
	"github.com/stretchr/testify/require"
)

func TestTsubasaOfficialRelay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	defer conn.Close()
	cfg := relay.Config{Streams: true, MaxWire: 1452, PSK: crypto.DerivePSK("local-test-only"),
		FEC: relay.FECConfig{Enabled: true, HARQ: true},
		Dial: func(_ context.Context, network, addr string) (net.Conn, error) {
			if addr != "192.0.2.1:1234" {
				return nil, fmt.Errorf("unexpected endpoint %s", addr)
			}
			a, b := net.Pipe()
			go func() { defer b.Close(); io.Copy(b, b) }()
			return a, nil
		},
	}
	cfg.Win, err = relay.ParseWindowIPTotal("auto")
	require.NoError(t, err)
	cfg.Policy, err = relay.ParsePolicy("auto")
	require.NoError(t, err)
	require.NoError(t, cfg.Validate())
	srv := relay.NewServer(conn, conn.LocalAddr().(*net.UDPAddr), cfg)
	go func() { _ = srv.Run(ctx) }()
	nodes, err := convert.ConvertsV2Ray([]byte("tsubasa://local-test-only@" + conn.LocalAddr().String() + "?obfs=tls#test"))
	require.NoError(t, err)
	require.Len(t, nodes, 1)
	require.Equal(t, "tls", nodes[0]["obfs"])
	p, err := adapter.ParseProxy(nodes[0])
	require.NoError(t, err)
	defer p.Close()
	m := &C.Metadata{DstIP: netip.MustParseAddr("192.0.2.1"), DstPort: 1234}
	c, err := p.DialContext(ctx, m)
	require.NoError(t, err)
	defer c.Close()
	deadline, _ := ctx.Deadline()
	require.NoError(t, c.SetDeadline(deadline))
	_, err = c.Write([]byte("tcp"))
	require.NoError(t, err)
	b := make([]byte, 3)
	_, err = io.ReadFull(c, b)
	require.NoError(t, err)
	require.Equal(t, "tcp", string(b))
	m.NetWork = C.UDP
	pc, err := p.ListenPacketContext(ctx, m)
	require.NoError(t, err)
	defer pc.Close()
	require.NoError(t, pc.SetReadDeadline(deadline))
	_, err = pc.WriteTo([]byte("udp"), m.UDPAddr())
	require.NoError(t, err)
	n, _, err := pc.ReadFrom(b)
	require.NoError(t, err)
	require.Equal(t, "udp", string(b[:n]))
}
