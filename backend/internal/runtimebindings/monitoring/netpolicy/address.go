package netpolicy

import "net/netip"

var (
	carrierGradeNAT     = netip.MustParsePrefix("100.64.0.0/10")
	wellKnownNAT64      = netip.MustParsePrefix("64:ff9b::/96")
	localUseNAT64       = netip.MustParsePrefix("64:ff9b:1::/48")
	azureFabricAddress  = netip.MustParseAddr("168.63.129.16")
	awsIPv6MetadataAddr = netip.MustParseAddr("fd00:ec2::254")
	gcpIPv6MetadataAddr = netip.MustParseAddr("fd20:ce::254")
)

func IsAlwaysForbidden(address netip.Addr) bool {
	address = address.Unmap()
	return !address.IsValid() || address.IsUnspecified() || address.IsMulticast() ||
		address.IsLinkLocalUnicast() || address.IsLinkLocalMulticast() || carrierGradeNAT.Contains(address) ||
		wellKnownNAT64.Contains(address) || localUseNAT64.Contains(address) ||
		address == azureFabricAddress || address == awsIPv6MetadataAddr || address == gcpIPv6MetadataAddr
}
