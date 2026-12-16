package outbound

import (
	"context"
	"errors"
	"net/netip"
)

func (p *Policy) validatedAddresses(ctx context.Context, host string, rule endpointRule) ([]netip.Addr, error) {
	addresses, err := p.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(addresses) == 0 {
		return nil, errors.New("outbound hostname resolved to no addresses")
	}
	if len(addresses) > maxResolvedAddresses {
		return nil, violation("outbound hostname resolved to too many addresses")
	}
	_, literalErr := netip.ParseAddr(host)
	var firstErr error
	for _, address := range addresses {
		if err := validateAddress(address, rule.allowPrivate); err != nil {
			if literalErr != nil && isSubstituteDNSAnswer(address) {
				return nil, violation("outbound hostname resolved to a reserved address, likely a fake-IP proxy DNS or DNS filtering answer instead of the real address")
			}
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return addresses, nil
}

func (p *Policy) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if parsed, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{parsed.Unmap()}, nil
	}
	resolved, err := p.resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, errors.New("outbound hostname could not be resolved")
	}
	addresses := make([]netip.Addr, 0, len(resolved))
	seen := make(map[netip.Addr]bool, len(resolved))
	for _, candidate := range resolved {
		if candidate.Zone != "" {
			return nil, violation("outbound DNS result contains an unsupported address zone")
		}
		address, ok := netip.AddrFromSlice(candidate.IP)
		if !ok {
			return nil, violation("outbound DNS result contains an invalid address")
		}
		address = address.Unmap()
		if !seen[address] {
			seen[address] = true
			addresses = append(addresses, address)
		}
	}
	return addresses, nil
}
