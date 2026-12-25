package officeapp

import (
	"net"
	"testing"
)

func TestDefaultDownloadListenIsIPv4Only(t *testing.T) {
	listeners, err := listenDownload(0, false)
	if err != nil {
		t.Fatal(err)
	}
	defer closeListeners(listeners)
	if len(listeners) != 1 {
		t.Fatalf("expected only IPv4 listener, got %d", len(listeners))
	}
	addr, ok := listeners[0].Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("unexpected addr type %T", listeners[0].Addr())
	}
	if addr.IP.To4() == nil {
		t.Fatalf("expected IPv4 listen address, got %s", addr)
	}
}
