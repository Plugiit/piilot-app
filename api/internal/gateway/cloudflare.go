package gateway

import (
	"fmt"
	"net/netip"
	"strings"
	"unicode"
)

// cloudflareRanges : les plages d'adresses de Cloudflare, publiees sur
// https://www.cloudflare.com/ips/ (releve du 2026-11-30). Elles changent
// rarement ; une plage ajoutee depuis se declare par CLOUDFLARE_IPS en
// attendant la version qui la porte.
const cloudflareRanges = `
173.245.48.0/20
103.21.244.0/22
103.22.200.0/22
103.31.4.0/22
141.101.64.0/18
108.162.192.0/18
190.93.240.0/20
188.114.96.0/20
197.234.240.0/22
198.41.128.0/17
162.158.0.0/15
104.16.0.0/13
104.24.0.0/14
172.64.0.0/13
131.0.72.0/22
2400:cb00::/32
2606:4700::/32
2803:f800::/32
2405:b500::/32
2405:8100::/32
2a06:98c0::/29
2c0f:f248::/32
`

// CloudflareRanges interprete le reglage CLOUDFLARE_IPS : vide, les plages
// publiees par Cloudflare ; « off », aucune, et CF-Connecting-IP n'est jamais
// lu ; sinon, la liste donnee — plages ou adresses, separees par des virgules
// ou des espaces —, qui remplace celle de Cloudflare.
func CloudflareRanges(setting string) ([]netip.Prefix, error) {
	setting = strings.TrimSpace(setting)
	switch {
	case setting == "":
		setting = cloudflareRanges
	case strings.EqualFold(setting, "off"):
		return nil, nil
	}

	fields := strings.FieldsFunc(setting, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	if len(fields) == 0 {
		return nil, fmt.Errorf("aucune plage dans %q", setting)
	}

	ranges := make([]netip.Prefix, 0, len(fields))
	for _, field := range fields {
		prefix, err := parseRange(field)
		if err != nil {
			return nil, fmt.Errorf("%q n'est ni une plage (173.245.48.0/20) ni une adresse IP", field)
		}
		ranges = append(ranges, prefix)
	}
	return ranges, nil
}

// parseRange lit une plage CIDR, ou une adresse seule.
func parseRange(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		prefix, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, err
		}
		return prefix.Masked(), nil
	}

	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	addr = addr.Unmap()
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

// inRanges dit si l'adresse appartient a l'une des plages.
func inRanges(ip string, ranges []netip.Prefix) bool {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, r := range ranges {
		if r.Contains(addr) {
			return true
		}
	}
	return false
}
