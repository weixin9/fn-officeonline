package officeapp

import (
	"fmt"
	"net"
	"strconv"
)

func listenDownload(port int, listenIPv6 bool) ([]net.Listener, error) {
	ln4, err := net.Listen("tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("无法监听 IPv4 下载端口 %d: %w", port, err)
	}
	listeners := []net.Listener{ln4}
	if !listenIPv6 {
		return listeners, nil
	}
	ln6, err := listenTCP6(port)
	if err != nil {
		_ = ln4.Close()
		return nil, fmt.Errorf("无法监听 IPv6 下载端口 %d: %w", port, err)
	}
	return append(listeners, ln6), nil
}

func closeListeners(listeners []net.Listener) {
	for _, ln := range listeners {
		_ = ln.Close()
	}
}
