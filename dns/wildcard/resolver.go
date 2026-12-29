package wildcard

import (
	"errors"
	"strings"
	"sync"

	mapsutil "github.com/projectdiscovery/utils/maps"
	sliceutil "github.com/projectdiscovery/utils/slice"
	stringsutil "github.com/projectdiscovery/utils/strings"
	"github.com/rs/xid"
)

const DefaultWildcardProbeCount = 3
const reProbeCount = 2

var errDomainFound = errors.New("domain found")

type probeState uint8

const (
	probeStateError probeState = iota
	probeStateNoAnswers
	probeStateResolved
)

// Resolver represents a wildcard resolver extracted from shuffledns.
type Resolver struct {
	Domains *sliceutil.SyncSlice[string]
	lookup  LookupFunc

	levelAnswersNormalCache *mapsutil.SyncLockMap[string, struct{}]
	wildcardAnswersCache    *mapsutil.SyncLockMap[string, wildcardAnswerCacheValue]
	// levelProbesFailed marks levels whose last round of probes all failed.
	levelProbesFailed *mapsutil.SyncLockMap[string, struct{}]

	probeCount int
}

type wildcardAnswerCacheValue struct {
	IPS *mapsutil.SyncLockMap[string, struct{}]
}

func mapValues(m *mapsutil.SyncLockMap[string, struct{}]) map[string]struct{} {
	values := make(map[string]struct{})
	if m == nil {
		return values
	}

	_ = m.Iterate(func(key string, value struct{}) error {
		values[key] = value
		return nil
	})

	return values
}

// NewResolver initializes and creates a new resolver to find wildcards.
func NewResolver(domains []string, lookup LookupFunc) *Resolver {
	fqdns := sliceutil.NewSyncSlice[string]()
	fqdns.Append(domains...)
	return NewResolverWithDomains(fqdns, lookup)
}

// NewResolverWithDomains initializes a resolver with a pre-built domain slice.
func NewResolverWithDomains(domains *sliceutil.SyncSlice[string], lookup LookupFunc) *Resolver {
	if domains == nil {
		domains = sliceutil.NewSyncSlice[string]()
	}

	return &Resolver{
		Domains:                 domains,
		lookup:                  lookup,
		levelAnswersNormalCache: mapsutil.NewSyncLockMap[string, struct{}](),
		wildcardAnswersCache:    mapsutil.NewSyncLockMap[string, wildcardAnswerCacheValue](),
		levelProbesFailed:       mapsutil.NewSyncLockMap[string, struct{}](),
		probeCount:              DefaultWildcardProbeCount,
	}
}

// SetProbeCount sets the number of probes to use for wildcard detection.
// Higher values improve detection of wildcards using DNS round-robin.
func (w *Resolver) SetProbeCount(count int) {
	if count > 0 {
		w.probeCount = count
	}
}

// probeWildcardIPs probes the given wildcard pattern multiple times concurrently and returns all IPs found.
// The first queries are executed sequentially until one doesn't fail: if it returns no answers, the level
// is treated as a normal level. The remaining queries run in parallel.
// If all of them fail, this is returned separately so callers do not cache it as a normal answer.
// With retry false, a failed first probe is not followed by another one.
func (w *Resolver) probeWildcardIPs(pattern string, count int, retry bool) ([]string, probeState) {
	if count <= 0 {
		return nil, probeStateNoAnswers
	}

	ips := sliceutil.NewSyncSlice[string]()

	probe := func() ([]string, probeState) {
		probeHost := strings.ReplaceAll(pattern, "*.", xid.New().String()+".")
		answers, err := w.lookup(probeHost)
		if err != nil {
			return nil, probeStateError
		}
		if len(answers) == 0 {
			return nil, probeStateNoAnswers
		}
		return answers, probeStateResolved
	}

	state := probeStateError
	remaining := count
	for state == probeStateError && remaining > 0 && (retry || remaining == count) {
		var resultIPs []string
		resultIPs, state = probe()
		ips.Append(resultIPs...)
		remaining--
	}
	if state != probeStateResolved {
		return nil, state
	}

	var wg sync.WaitGroup
	for range remaining {
		wg.Add(1)
		go func() {
			defer wg.Done()

			resultIPs, state := probe()
			if state == probeStateResolved && len(resultIPs) > 0 {
				ips.Append(resultIPs...)
			}
		}()
	}

	wg.Wait()

	if ips.Len() == 0 {
		return nil, probeStateNoAnswers
	}

	return sliceutil.Dedupe(ips.Slice), probeStateResolved
}

// generateWildcardPermutations generates wildcard permutations for a given subdomain
// and domain. It generates permutations for each level of the subdomain
// in reverse order.
func generateWildcardPermutations(subdomain, domain string) []string {
	var hosts []string
	subdomainTokens := strings.Split(subdomain, ".")

	var builder strings.Builder
	builder.Grow(len(subdomain) + len(domain) + 5)

	// Iterate from the reverse order. This way we generate the roots
	// first and allows us to do filtering faster, by trying out the root
	// like *.example.com first, and *.child.example.com in that order.
	// If we get matches for the root, we can skip the child and rest.
	builder.WriteString("*.")
	builder.WriteString(domain)
	hosts = append(hosts, builder.String())
	builder.Reset()

	for i := len(subdomainTokens); i > 1; i-- {
		_, _ = builder.WriteString("*.")
		_, _ = builder.WriteString(strings.Join(subdomainTokens[i-1:], "."))
		_, _ = builder.WriteRune('.')
		_, _ = builder.WriteString(domain)
		hosts = append(hosts, builder.String())
		builder.Reset()
	}
	return hosts
}

// LookupHost returns wildcard IP addresses of a wildcard if it's a wildcard.
// To determine this, we split the target host by dots, generate wildcard
// permutations for each level of the matched domain, and probe those levels.
// If any of the host IPs overlap with wildcard answers collected for those
// levels, the host is treated as wildcard-backed.
// allWildcard reports whether every address the host answers with is one the
// wildcard probes returned. A host that also answers with an address of its own
// exists: the wildcard did not create that address, and calling the host a
// wildcard drops it from the output of every consumer.
func allWildcard(ips []string, isWildcardIP func(string) bool) bool {
	if len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if !isWildcardIP(ip) {
			return false
		}
	}
	return true
}

func (w *Resolver) LookupHost(host string, knownIPs []string) (bool, map[string]struct{}) {
	wildcards := make(map[string]struct{})

	var domain string
	w.Domains.Each(func(i int, domainCandidate string) error {
		if stringsutil.HasSuffixAny(host, "."+domainCandidate) {
			domain = domainCandidate
			return errDomainFound
		}
		return nil
	})

	// Ignore records without a matching domain. This may be interesting for
	// dangling-domain detection later, but wildcard matching intentionally skips it.
	if domain == "" {
		return false, nil
	}

	subdomainPart := strings.TrimSuffix(host, "."+domain)

	// create the wildcard generation prefix.
	// We use a rand prefix at the beginning like %rand%.domain.tld
	// A permutation is generated for each level of the subdomain.
	hosts := generateWildcardPermutations(subdomainPart, domain)

	// Iterate over all the hosts generated for rand.
	for _, h := range hosts {
		h = strings.TrimSuffix(h, ".")

		original := h

		// Check if we have already resolved this host level successfully
		// and if so, use the cached answer
		//
		// ex. *.campaigns.google.com is a wildcard so we cache it
		// and it is used always for resolutions in future.
		cachedValue, cachedValueOk := w.wildcardAnswersCache.Get(original)
		if cachedValueOk {
			if allWildcard(knownIPs, func(ip string) bool {
				_, ipExists := cachedValue.IPS.Get(ip)
				return ipExists
			}) {
				return true, mapValues(cachedValue.IPS)
			}
			if extraIPs, state := w.probeWildcardIPs(original, reProbeCount, true); state == probeStateResolved && len(extraIPs) > 0 {
				for _, record := range extraIPs {
					wildcards[record] = struct{}{}
					_ = cachedValue.IPS.Set(record, struct{}{})
				}
				_ = w.wildcardAnswersCache.Set(original, cachedValue)
				if allWildcard(knownIPs, func(ip string) bool {
					_, ipExists := cachedValue.IPS.Get(ip)
					return ipExists
				}) {
					return true, mapValues(cachedValue.IPS)
				}
			}
		}

		// Check if this level already produced a normal response with no wildcard answers.
		// Example: *.google.com is not a wildcard and returns NXDOMAIN,
		// so future checks at that level can be skipped.
		if _, ok := w.levelAnswersNormalCache.Get(original); ok {
			continue
		}

		// A level whose probes all failed is asked once per host until a probe answers.
		_, levelFailed := w.levelProbesFailed.Get(original)
		probeIPs, state := w.probeWildcardIPs(original, w.probeCount, !levelFailed)
		if state == probeStateError {
			_ = w.levelProbesFailed.Set(original, struct{}{})
		} else {
			w.levelProbesFailed.Delete(original)
		}
		if state == probeStateNoAnswers {
			_ = w.levelAnswersNormalCache.Set(original, struct{}{})
			continue
		}
		if state != probeStateResolved {
			continue
		}

		if len(probeIPs) > 0 {
			if !cachedValueOk {
				cachedValue.IPS = mapsutil.NewSyncLockMap[string, struct{}]()
			}
			for _, record := range probeIPs {
				wildcards[record] = struct{}{}
				_ = cachedValue.IPS.Set(record, struct{}{})
			}
			_ = w.wildcardAnswersCache.Set(original, cachedValue)
			if allWildcard(knownIPs, func(ip string) bool {
				_, ipExists := cachedValue.IPS.Get(ip)
				return ipExists
			}) {
				return true, mapValues(cachedValue.IPS)
			}

			for i := 0; i < w.probeCount; i++ {
				answers, err := w.lookup(host)
				if err == nil && allWildcard(answers, func(ip string) bool {
					_, ipExists := cachedValue.IPS.Get(ip)
					return ipExists
				}) {
					return true, mapValues(cachedValue.IPS)
				}
			}
		}
	}

	if allWildcard(knownIPs, func(ip string) bool {
		_, ok := wildcards[ip]
		return ok
	}) {
		return true, wildcards
	}

	return false, wildcards
}

func (w *Resolver) GetAllWildcardIPs() map[string]struct{} {
	ips := make(map[string]struct{})

	_ = w.wildcardAnswersCache.Iterate(func(key string, value wildcardAnswerCacheValue) error {
		for ip := range mapValues(value.IPS) {
			if _, ok := ips[ip]; !ok {
				ips[ip] = struct{}{}
			}
		}
		return nil
	})
	return ips
}
