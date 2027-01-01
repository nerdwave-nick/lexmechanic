//go:build !linux

package lexmechanic

import "net"

// samePeer can't check peer credentials here; the socket's private
// directory and permissions remain the protection.
func samePeer(net.Conn) error { return nil }
