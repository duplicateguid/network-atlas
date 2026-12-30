// Package schedule decides when the sweep and inventory tiers run and which
// subnets they may probe.
//
// A Scheduler implements model.Scheduler. It runs a tier through a
// model.TierRunner, at most once at a time, stores each run and publishes its
// progress. A connected subnet that is not approved is listed and logged, and
// never handed to the TierRunner.
package schedule
