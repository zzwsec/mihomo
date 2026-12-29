package convert

import (
	"net"
	"strconv"

	"github.com/AFK-in-RL/tsubasa/subscribe"
)

func tsubasaLink(line string, names map[string]int) map[string]any {
	n, err := subscribe.ParseURI(line)
	if err != nil || n.Also != "" || n.Via != "" || n.Transport != "udp" || n.Look != "" {
		return nil
	}
	host, port, err := net.SplitHostPort(n.Server)
	if err != nil {
		return nil
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil || p == 0 {
		return nil
	}
	obfs := "plain"
	if n.Obfs {
		obfs = "tls"
	}
	return map[string]any{
		"type": "tsubasa", "name": uniqueName(names, n.Name), "server": host,
		"port": int(p), "password": n.Password, "obfs": obfs, "udp": true,
	}
}
