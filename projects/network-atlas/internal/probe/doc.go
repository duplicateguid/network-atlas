// Package probe asks devices about themselves, implementing model.Prober.
//
// Every prober contacts only addresses on the approved, private IPv4 subnets it
// is given, and treats what comes back as hostile: replies are bounded in size,
// matched to their request and cleaned before they become facts.
package probe
