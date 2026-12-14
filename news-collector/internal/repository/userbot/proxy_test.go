package userbot

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestPersonalProxy(t *testing.T) {
	for _, raw := range []string{"socks5://127.0.0.1:8080", "socks5://[::ffff:10.0.0.1]:8080", "socks5://169.254.169.254:80", "http://example.org:8888", "socks5://example.org:65536"} {
		if ValidateProxy(raw) == nil {
			t.Fatal("invalid or private proxy accepted")
		}
	}
	// A hostname resolving to loopback must fail before attempting a connection.
	m := New(Config{PersonalProxy: true, Proxy: "socks5://test:private-value@localhost.localdomain:1080"})
	dial, err := m.dialer()
	if err != nil || dial == nil {
		t.Fatal("valid proxy was ignored")
	}
	if checkRemote("tcp", "127.0.0.1:1080", nil) == nil {
		t.Fatal("dial-time loopback protection disabled")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = dial(ctx, "tcp", "example.org:443"); err != errProxyDial {
		t.Fatal("unsanitized error or direct fallback")
	}
	data, _ := json.Marshal(m.Status())
	if strings.Contains(string(data), "private-value") || strings.Contains(string(data), "localhost") {
		t.Fatal("proxy leaked to panel")
	}
}
