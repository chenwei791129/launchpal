package launchctl

import (
	"fmt"
	"maps"
	"net"
	"net/netip"
	"os/exec"
	"regexp"
	"strconv"
)

// SocketActivation.Status values.
const (
	SocketDisabled = "disabled"
	SocketEnabled  = "enabled"
	// SocketUnsupported marks socket keys the form cannot represent. They are
	// shown read-only and written back verbatim on Update.
	SocketUnsupported = "unsupported"
)

const (
	socketsKey        = "Sockets"
	inetdKey          = "inetdCompatibility"
	defaultSocketName = "Listeners"
)

// SocketActivation models the common Sockets + inetdCompatibility pairing: one
// TCP listener, with launchd starting one process per connection. As a config,
// any Status other than "enabled" (including empty) means off.
type SocketActivation struct {
	Status  string `json:"status"`
	Port    string `json:"port,omitempty"`    // SockServiceName: port number or service name
	Address string `json:"address,omitempty"` // SockNodeName: empty listens on all interfaces
	// CloneFrom names the User Service a new service was copied from, so Create
	// can carry over the details the form does not show (the socket name and
	// inetdCompatibility sub-keys such as Instances).
	CloneFrom string `json:"cloneFrom,omitempty"`
}

var (
	allDigits     = regexp.MustCompile(`^[0-9]+$`)
	serviceNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+/-]*$`)
	hostNameRe    = regexp.MustCompile(`^[A-Za-z0-9._-]*[A-Za-z][A-Za-z0-9._-]*$`)
)

// validSocketPort reports whether launchd can listen on port. A service name
// this Mac cannot resolve would load but never listen.
func validSocketPort(port string) bool {
	if allDigits.MatchString(port) {
		n, err := strconv.Atoi(port)
		return err == nil && n >= 1 && n <= 65535
	}
	_, err := net.LookupPort("tcp", port)
	return serviceNameRe.MatchString(port) && err == nil
}

func validSocketAddress(address string) bool {
	if address == "" || hostNameRe.MatchString(address) {
		return true
	}
	_, err := netip.ParseAddr(address)
	return err == nil
}

// validateSocketActivation rejects values launchd would accept at load time
// but then silently never listen on.
func validateSocketActivation(sa SocketActivation) error {
	if sa.Status != SocketEnabled {
		return nil
	}
	if !validSocketPort(sa.Port) {
		return fmt.Errorf("socket port must be 1-65535 or a known TCP service name, got %q", sa.Port)
	}
	if !validSocketAddress(sa.Address) {
		return fmt.Errorf("listen address must be an IP address or host name without a port, got %q", sa.Address)
	}
	return nil
}

// parseSocketActivation reads the raw Sockets and inetdCompatibility values.
// Anything the form cannot represent exactly is SocketUnsupported, never an
// approximation, so an edit cannot lose data.
func parseSocketActivation(sockets, inetd any) SocketActivation {
	if sockets == nil && inetd == nil {
		return SocketActivation{Status: SocketDisabled}
	}
	unsupported := SocketActivation{Status: SocketUnsupported}

	inetdDict, _ := inetd.(map[string]any)
	if wait, ok := inetdDict["Wait"].(bool); !ok || wait {
		return unsupported
	}
	socketsDict, _ := sockets.(map[string]any)
	if len(socketsDict) != 1 {
		return unsupported
	}
	sa := SocketActivation{Status: SocketEnabled}
	for _, raw := range socketsDict {
		socket, _ := raw.(map[string]any)
		for key, value := range socket {
			s, ok := value.(string)
			if !ok || s == "" {
				return unsupported
			}
			switch key {
			case "SockServiceName":
				sa.Port = s
			case "SockNodeName":
				sa.Address = s
			case "SockType":
				if s != "stream" { // An explicit "stream" just spells out the default.
					return unsupported
				}
			default:
				return unsupported
			}
		}
	}
	if !validSocketPort(sa.Port) || !validSocketAddress(sa.Address) {
		return unsupported
	}
	return sa
}

// addSocketActivation writes a fresh Sockets + inetdCompatibility pair into pd.
func addSocketActivation(pd map[string]any, sa SocketActivation) {
	if sa.Status != SocketEnabled {
		return
	}
	socket := map[string]any{"SockServiceName": sa.Port}
	if sa.Address != "" {
		socket["SockNodeName"] = sa.Address
	}
	pd[socketsKey] = map[string]any{defaultSocketName: socket}
	pd[inetdKey] = map[string]any{"Wait": false}
}

// sameSocketPort compares resolved ports, so "ssh" equals "22".
func sameSocketPort(a, b string) bool {
	portA, errA := net.LookupPort("tcp", a)
	portB, errB := net.LookupPort("tcp", b)
	return errA == nil && errB == nil && portA == portB
}

// inheritSocketDetails copies the socket name, an explicit SockType and hidden
// inetdCompatibility sub-keys from a source already parsed as SocketEnabled.
func inheritSocketDetails(dst, src map[string]any) {
	sockets, ok := dst[socketsKey].(map[string]any)
	if !ok {
		return // The form disabled socket activation.
	}
	socket := maps.Clone(sockets[defaultSocketName].(map[string]any))
	for name, original := range src[socketsKey].(map[string]any) {
		if sockType, ok := original.(map[string]any)["SockType"]; ok {
			socket["SockType"] = sockType
		}
		dst[socketsKey] = map[string]any{name: socket}
	}
	dst[inetdKey] = maps.Clone(src[inetdKey].(map[string]any))
}

// mergeSocketKeys reconciles the socket keys in merged with those on disk:
// unsupported content is restored verbatim, supported content is updated in
// place.
func mergeSocketKeys(merged, existing map[string]any) {
	switch parseSocketActivation(existing[socketsKey], existing[inetdKey]).Status {
	case SocketEnabled:
		inheritSocketDetails(merged, existing)
	case SocketUnsupported:
		for _, key := range []string{socketsKey, inetdKey} {
			if value, ok := existing[key]; ok {
				merged[key] = value
			} else {
				delete(merged, key)
			}
		}
	}
}

// systemJobLoaded reports whether launchd has label loaded in the system
// domain. Unlike `launchctl list`, `launchctl print` can query that domain
// without root.
func systemJobLoaded(label string) bool {
	target, err := serviceTarget("system", label)
	return err == nil && exec.Command("launchctl", "print", target).Run() == nil
}
