package tinfoilconfig

import (
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
)

const udpSuffix = "/udp"

type PortMapping struct {
	Host      int
	Container int
	UDP       bool
}

// ParsePorts parses compose-style "<host>:<container>" entries, with an
// optional /udp suffix, so no host-IP prefix and no ranges.
func ParsePorts(ports []string) ([]PortMapping, error) {
	parsed := make([]PortMapping, 0, len(ports))
	for index, spec := range ports {
		host, container, _ := strings.Cut(spec, ":")
		container, udp := strings.CutSuffix(container, udpSuffix)
		mapping := PortMapping{Host: parsePort(host), Container: parsePort(container), UDP: udp}
		if mapping.Host == 0 || mapping.Container == 0 {
			return nil, fmt.Errorf(`ports[%d] %q must be "<host>:<container>" or "<host>:<container>/udp" with ports in 1..65535`, index, spec)
		}
		parsed = append(parsed, mapping)
	}
	return parsed, nil
}

// InboundPort is a guest port the host forwards to the CVM.
type InboundPort struct {
	Port int
	UDP  bool
}

// ParseInboundPorts reads cvm-network.inbound-ports: a number is a TCP port,
// and "<port>/udp" a UDP port.
func ParseInboundPorts(ports []any) ([]InboundPort, error) {
	parsed := make([]InboundPort, 0, len(ports))
	for index, entry := range ports {
		var port InboundPort
		switch value := entry.(type) {
		case int:
			port.Port = value
		case string:
			number, udp := strings.CutSuffix(value, udpSuffix)
			port = InboundPort{Port: parsePort(number), UDP: udp}
		}
		if port.Port < 1 || port.Port > 65535 || port.UDP != isString(entry) {
			return nil, fmt.Errorf(`cvm-network.inbound-ports[%d]: %v must be a port in 1..65535 or "<port>/udp"`, index, entry)
		}
		parsed = append(parsed, port)
	}
	return parsed, nil
}

func isString(value any) bool {
	_, ok := value.(string)
	return ok
}

// Allow entry schemes. A bare host is TLS on its default port.
const (
	AllowTLS        = "tls"
	AllowTCP        = "tcp"
	AllowUDP        = "udp"
	defaultTLSPort  = 443
	allowSchemeMark = "://"
)

// AllowEntry is one destination of an egress: allowlist network. TLS
// entries are authenticated by the CVM; TCP and UDP entries are not.
type AllowEntry struct {
	Scheme string
	Host   string
	Port   int
}

// ParseAllow reads "host", "tls://host:port", "tcp://host:port" or
// "udp://host:port".
func ParseAllow(entry string) (AllowEntry, error) {
	scheme, address, typed := strings.Cut(entry, allowSchemeMark)
	if !typed {
		return AllowEntry{Scheme: AllowTLS, Host: entry, Port: defaultTLSPort}, validAllowHost(entry)
	}
	if !slices.Contains([]string{AllowTLS, AllowTCP, AllowUDP}, scheme) {
		return AllowEntry{}, fmt.Errorf("scheme %q is not one of tls, tcp or udp", scheme)
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil || parsePort(port) == 0 {
		return AllowEntry{}, fmt.Errorf("must be %s://<host>:<port> with a port in 1..65535", scheme)
	}
	return AllowEntry{Scheme: scheme, Host: host, Port: parsePort(port)}, validAllowHost(host)
}

func validAllowHost(host string) error {
	if host == "" {
		return fmt.Errorf("empty host")
	}
	if strings.Contains(host, "*") {
		return fmt.Errorf("wildcards are not supported")
	}
	if net.ParseIP(host) != nil {
		return fmt.Errorf("IP literals are not allowed; use a hostname")
	}
	if len(host) > maxHostnameLength || !rfc1123HostnamePattern.MatchString(host) {
		return fmt.Errorf("not a valid DNS hostname")
	}
	return nil
}

const AdminSSHGuestPort = 22

// AdminSSHMapping identifies the direct SSH mapping. The legacy name does not
// imply administrator privileges.
type AdminSSHMapping struct {
	Container     string
	GuestPort     int
	ContainerPort int
}

// AdminSSH resolves an explicitly allowed guest port 22 to its container port.
// SSH exposure is independent of cvm_admin. Callers must use a validated config
// and suppress this mapping in the debug-toolbox profile.
func AdminSSH(config *Config) (*AdminSSHMapping, error) {
	inbound, err := ParseInboundPorts(config.CVMNetwork.InboundPorts)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(inbound, InboundPort{Port: AdminSSHGuestPort}) {
		return nil, nil
	}
	var selected *AdminSSHMapping
	for _, container := range config.Containers {
		ports, err := ParsePorts(container.Ports)
		if err != nil {
			return nil, err
		}
		for _, mapping := range ports {
			if mapping.Host != AdminSSHGuestPort || mapping.UDP {
				continue
			}
			if selected != nil {
				return nil, fmt.Errorf("guest port 22 is published more than once")
			}
			selected = &AdminSSHMapping{Container: container.Name, GuestPort: mapping.Host, ContainerPort: mapping.Container}
		}
	}
	return selected, nil
}

func parsePort(field string) int {
	port, err := strconv.Atoi(field)
	if err != nil || port < 1 || port > 65535 {
		return 0
	}
	return port
}
