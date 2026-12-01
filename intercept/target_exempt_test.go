package intercept

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// An operator may exempt a private unicast IP literal, never a loopback,
// link-local (cloud metadata), unspecified, multicast, 0.0.0.0/8, 240.0.0.0/4,
// or NAT64/6to4-wrapped forbidden address.
func TestValidateExemptionHost(t *testing.T) {
	for _, host := range []string{
		"10.0.0.5", "172.16.0.1", "192.168.1.1", "fd00::1", // private unicast
		"203.0.113.7", "2001:db8::1", // public
		"64:ff9b::203.0.113.7", "2002:cb00:7107::1", // NAT64 / 6to4 wrapping public IPv4
		"pypi.org", "internal.corp", "localhost", // names: the void rule's business
	} {
		if err := ValidateExemptionHost(host); err != nil {
			t.Errorf("%s refused: %v", host, err)
		}
	}
	for _, host := range []string{
		"169.254.169.254", "169.254.170.2", "169.254.0.1", "fe80::1", "fe80::1%eth0", // link-local, metadata
		"::ffff:169.254.169.254",           // the same address, IPv4-mapped
		"fd00:ec2::254", "100.100.100.200", // metadata outside link-local
		"127.0.0.1", "127.8.8.8", "::1", "::ffff:127.0.0.1", // loopback
		"0.0.0.0", "0.0.0.1", "0.255.255.255", "::", // unspecified & 0.0.0.0/8
		"224.0.0.1", "239.255.255.250", "ff02::1", "ff05::2", // multicast
		"240.0.0.1", "255.255.255.255", // 240.0.0.0/4 & limited broadcast
		"64:ff9b::169.254.169.254", "64:ff9b::127.0.0.1", "64:ff9b::0.0.0.1", "64:ff9b::240.0.0.1", // NAT64 WKP
		"64:ff9b:1::169.254.169.254", "64:ff9b:1::127.0.0.1", "64:ff9b:1:a9fe:a9:fe00::", // NAT64 local-use
		"2002:7f00:0001::1", "2002:a9fe:a9fe::1", "2002:f000:0001::1", "2002:0000:0001::1", // 6to4
	} {
		if err := ValidateExemptionHost(host); err == nil {
			t.Errorf("%s accepted, want it refused", host)
		}
	}
}

func TestIsNonPublicAddrReservedAndTunnelCIDRs(t *testing.T) {
	nonPublic := []string{
		"0.0.0.0", "0.1.2.3",
		"10.0.0.1", "100.64.0.1", "100.127.255.254", "100.100.100.200",
		"127.0.0.1", "169.254.169.254",
		"192.0.0.1", "192.0.0.254",
		"198.18.0.1", "198.19.255.254",
		"224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::1", "fe80::1", "fd00::1", "fd00:ec2::254",
		"64:ff9b::169.254.169.254", "64:ff9b::10.0.0.1", "64:ff9b::100.64.0.1",
		"64:ff9b::192.0.0.1", "64:ff9b::198.18.0.1", "64:ff9b::240.0.0.1",
		"64:ff9b:1::203.0.113.7", "64:ff9b:1::169.254.169.254",
		"2002:0a00:0001::1", "2002:7f00:0001::1", "2002:a9fe:a9fe::1",
		"2002:6440:0001::1", "2002:c612:0001::1", "2002:ffff:ffff::1",
	}
	for _, raw := range nonPublic {
		if !IsNonPublicAddr(netip.MustParseAddr(raw)) {
			t.Errorf("IsNonPublicAddr(%s) = false, want true", raw)
		}
	}
	if !IsNonPublicAddr(netip.Addr{}) {
		t.Errorf("IsNonPublicAddr(invalid) = false, want true")
	}
	public := []string{
		"1.1.1.1", "8.8.8.8", "93.184.216.34",
		"100.63.255.255", "100.128.0.1",
		"192.0.1.1", "198.17.255.255", "198.20.0.1",
		"203.0.113.7", "2001:db8::1",
		"64:ff9b::8.8.8.8", "2002:0808:0808::1",
	}
	for _, raw := range public {
		if IsNonPublicAddr(netip.MustParseAddr(raw)) {
			t.Errorf("IsNonPublicAddr(%s) = true, want false", raw)
		}
	}
}

// A proxy endpoint configured without a port is exempt on the port net/http
// dials for it (OPEN-9): the scheme's default, 1080 for socks5. An endpoint
// with no port and no known scheme is not listed.
func TestDerivedExemptionsDefaultProxyPort(t *testing.T) {
	ic := New(nil)
	ic.SetDerivedExemptions(func() []string {
		return []string{"socks5://egress.example.net", "SOCKS5H://dns.example.net", "http://proxy.example.net", "https://gw.example.net", "bare.example.net", "socks5://set.example.net:9050"}
	})
	want := []db.TargetExemption{
		{Host: "egress.example.net", Port: 1080}, {Host: "dns.example.net", Port: 1080}, {Host: "proxy.example.net", Port: 80},
		{Host: "gw.example.net", Port: 443}, {Host: "set.example.net", Port: 9050},
	}
	if got := ic.DerivedExemptions(); !slices.Equal(got, want) {
		t.Fatalf("derived exemptions = %+v, want %+v", got, want)
	}
}
