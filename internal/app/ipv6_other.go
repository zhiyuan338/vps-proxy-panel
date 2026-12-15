//go:build !linux

package app

import "net/netip"

// Non-Linux development builds use VPSP_IPV6 for explicit testing.
func detectIPv6(netip.Addr) string { return "" }
