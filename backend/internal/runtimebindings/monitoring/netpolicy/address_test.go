package netpolicy

import (
	"net/netip"
	"testing"
)

func TestAlwaysForbiddenInfrastructureAddresses(t *testing.T) {
	for _, value := range []string{
		"0.0.0.0", "168.63.129.16", "169.254.169.254", "100.100.100.200",
		"ff02::1", "fe80::1", "64:ff9b::a9fe:a9fe", "64:ff9b:1::a9fe:a9fe",
		"fd00:ec2::254", "fd20:ce::254",
	} {
		if !IsAlwaysForbidden(netip.MustParseAddr(value)) {
			t.Fatalf("infrastructure address %s was allowed", value)
		}
	}
	if !IsAlwaysForbidden(netip.Addr{}) {
		t.Fatal("invalid address was allowed")
	}
	for _, value := range []string{"127.0.0.1", "10.0.0.8", "8.8.8.8", "2606:4700:4700::1111"} {
		if IsAlwaysForbidden(netip.MustParseAddr(value)) {
			t.Fatalf("context-dependent address %s was rejected by the unconditional policy", value)
		}
	}
}
