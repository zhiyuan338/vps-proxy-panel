package app

import "testing"

func TestSubscriptionIPv6(t *testing.T) {
	for _, bad := range []string{"off", "invalid", "::1", "fe80::1", "fd00::1", "ff02::1", "2001:db8::1%en0", "192.0.2.1", "::ffff:192.0.2.1"} {
		t.Setenv("VPSP_IPV6", bad)
		if subscriptionIPv6("192.0.2.1") != "" {
			t.Errorf("unexpected endpoint for %q", bad)
		}
	}
	t.Setenv("VPSP_IPV6", "2001:db8::0017")
	if subscriptionIPv6("192.0.2.1") != "2001:db8::17" || subscriptionIPv6("2001:db8::1") != "" {
		t.Fatal("override must only add a second family to IPv4")
	}
}
