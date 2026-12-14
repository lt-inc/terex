package userbot

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gotd/td/telegram/dcs"
	"golang.org/x/net/proxy"
)

var errProxy = errors.New("Укажите SOCKS5 с публичным адресом и портом от 1 до 65535.")
var errProxyDial = errors.New("Не удалось подключиться через SOCKS5. Проверьте адрес и данные доступа.")

func publicProxy(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	for _, prefix := range []string{"0.0.0.0/8", "100.64.0.0/10", "198.18.0.0/15", "240.0.0.0/4", "192.0.0.0/24", "2002::/16", "2001::/32"} {
		if netip.MustParsePrefix(prefix).Contains(ip) {
			return false
		}
	}
	return ip.Is4() || netip.MustParsePrefix("2000::/3").Contains(ip)
}

// Check the concrete address on every dial, including after DNS or DC changes.
// The operator-provided environment proxy can still be an internal service.
func checkRemote(_, address string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(address)
	if err != nil || !publicProxy(a.Addr()) {
		return errProxy
	}
	return nil
}

func ValidateProxy(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 1024 || u.Scheme != "socks5" || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(u.Hostname(), " %/") {
		return errProxy
	}
	if port, e := strconv.ParseUint(u.Port(), 10, 16); e != nil || port == 0 {
		return errProxy
	}
	if u.User != nil {
		pass, ok := u.User.Password()
		if !ok || len(pass) == 0 || len(pass) > 255 || len(u.User.Username()) == 0 || len(u.User.Username()) > 255 {
			return errProxy
		}
	}
	if strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), "localhost") {
		return errProxy
	}
	if ip, e := netip.ParseAddr(u.Hostname()); e == nil && !publicProxy(ip) {
		return errProxy
	}
	return nil
}

func (m *Manager) dialer() (dcs.DialFunc, error) {
	raw := m.cfg.Proxy
	if raw == "" {
		return nil, nil
	}
	forward := &net.Dialer{Timeout: 12 * time.Second}
	if m.cfg.PersonalProxy {
		if err := ValidateProxy(raw); err != nil {
			return nil, err
		}
		forward.Control = checkRemote
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "socks5" && u.Scheme != "socks5h") {
		return nil, errProxy
	}
	d, err := proxy.FromURL(u, forward)
	cd, ok := d.(proxy.ContextDialer)
	if err != nil || !ok {
		return nil, errProxy
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
		defer cancel()
		conn, err := cd.DialContext(ctx, network, addr)
		if err != nil {
			return nil, errProxyDial
		}
		return conn, nil
	}, nil
}
