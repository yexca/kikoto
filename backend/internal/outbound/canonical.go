package outbound

import (
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

func canonicalDestination(value *url.URL) (string, string, error) {
	if value == nil {
		return "", "", violation("outbound URL is missing")
	}
	scheme := strings.ToLower(value.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", violation("outbound URL must use HTTP or HTTPS")
	}
	host, err := canonicalHost(value.Hostname())
	if err != nil {
		return "", "", err
	}
	port := value.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	endpoint, err := canonicalEndpoint(host, port)
	if err != nil {
		return "", "", err
	}
	return scheme + "://" + endpoint, endpoint, nil
}

func canonicalEndpoint(host string, port string) (string, error) {
	host, err := canonicalHost(host)
	if err != nil {
		return "", err
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return "", violation("outbound URL port is invalid")
	}
	return net.JoinHostPort(host, strconv.Itoa(portNumber)), nil
}

func canonicalHost(host string) (string, error) {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" || strings.Contains(host, "%") {
		return "", violation("outbound URL hostname is invalid")
	}
	if address, err := netip.ParseAddr(host); err == nil {
		return address.Unmap().String(), nil
	}
	if len(host) > 253 {
		return "", violation("outbound URL hostname is invalid")
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", violation("outbound URL hostname is invalid")
		}
		for _, character := range label {
			if character >= 'a' && character <= 'z' || character >= '0' && character <= '9' || character == '-' || character == '_' {
				continue
			}
			return "", violation("outbound URL hostname is invalid")
		}
	}
	return host, nil
}
