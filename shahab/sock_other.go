//go:build !linux

package shahab

import "net"

// The tunnel runs on Linux servers; these keep the package building elsewhere.
func tuneTunnel(c *net.TCPConn)    { _ = c.SetNoDelay(true) }
func tuneUser(c *net.TCPConn)      { _ = c.SetNoDelay(true) }
func tcpAlive(c *net.TCPConn) bool { return c != nil }
