package schedule

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"udit.ca/network-atlas/internal/config"
	"udit.ca/network-atlas/internal/model"
)

// recentRuns is how many runs of a tier its standing is worked out from.
const recentRuns = 20

// Current implements model.Scheduler.
func (s *Scheduler) Current() (model.ScanRun, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var latest *activeRun
	for _, tier := range scheduledTiers {
		active := s.tiers[tier].active
		if active != nil && (latest == nil || active.began.After(latest.began)) {
			latest = active
		}
	}
	if latest == nil {
		return model.ScanRun{}, false
	}
	return latest.snapshot(), true
}

// Tiers implements model.Scheduler. LastAt is when the last run that came to an
// end started.
func (s *Scheduler) Tiers(ctx context.Context) ([]model.TierStatus, error) {
	statuses := make([]model.TierStatus, 0, len(scheduledTiers))
	for _, tier := range scheduledTiers {
		runs, err := s.store.ScanRuns(ctx, model.ScanFilter{Tier: tier, Limit: recentRuns})
		if err != nil {
			return nil, fmt.Errorf("reading the %s runs: %w", tier, err)
		}
		status := model.TierStatus{Tier: tier, TypicalDurationMS: typicalDuration(runs)}
		if last, found := lastEnded(runs); found {
			status.LastAt, status.LastDurationMS = last.StartedAt, last.DurationMS
		}
		s.mu.Lock()
		status.Running, status.NextAt = s.tiers[tier].active != nil, s.tiers[tier].next
		s.mu.Unlock()
		statuses = append(statuses, status)
	}
	return statuses, nil
}

// lastEnded returns the newest run that came to an end on this machine. An
// imported run says nothing about the schedule, and a cancelled one is due
// again.
func lastEnded(runs []model.ScanRun) (model.ScanRun, bool) {
	index := slices.IndexFunc(runs, func(run model.ScanRun) bool {
		return run.Trigger != model.TriggerImport && (run.Status == model.ScanOK || run.Status == model.ScanFailed)
	})
	if index < 0 {
		return model.ScanRun{}, false
	}
	return runs[index], true
}

// typicalDuration is the median of the successful runs, or zero.
func typicalDuration(runs []model.ScanRun) int64 {
	var durations []int64
	for _, run := range runs {
		if run.Status == model.ScanOK && run.Trigger != model.TriggerImport {
			durations = append(durations, run.DurationMS)
		}
	}
	if len(durations) == 0 {
		return 0
	}
	slices.Sort(durations)
	return durations[len(durations)/2]
}

// Subnets implements model.Scheduler. It works out Approved from the settings.
func (s *Scheduler) Subnets(ctx context.Context) ([]model.Subnet, error) {
	settings, err := s.settings.Settings(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the approved subnets: %w", err)
	}
	connected, err := s.source.ConnectedSubnets(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing the connected subnets: %w", err)
	}
	approved := make(map[netip.Prefix]bool)
	for _, cidr := range settings.Schedule.ApprovedSubnets {
		if prefix, err := config.ParseSubnet(cidr); err == nil {
			approved[prefix] = true
		}
	}
	subnets := make([]model.Subnet, 0, len(connected))
	for _, subnet := range connected {
		prefix, err := config.ParseSubnet(subnet.CIDR)
		if err != nil {
			continue // not a private subnet, whatever the source says
		}
		subnet.CIDR, subnet.Approved = prefix.String(), approved[prefix]
		subnets = append(subnets, subnet)
	}
	return subnets, nil
}

// approved returns the subnets that may be probed, and logs each of the others
// the first time a run leaves it out.
func (s *Scheduler) approved(subnets []model.Subnet) []model.Subnet {
	result := []model.Subnet{}
	for _, subnet := range subnets {
		if subnet.Approved {
			result = append(result, subnet)
		} else if s.firstSkip(subnet) {
			s.logf("%s on %s is not approved, so it is not probed", subnet.CIDR, subnet.Interface)
		}
	}
	return result
}

func (s *Scheduler) firstSkip(subnet model.Subnet) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.skipped[subnet.CIDR] {
		return false
	}
	s.skipped[subnet.CIDR] = true
	return true
}

// recover closes the runs of a tier that an ended process left open, and
// returns when the last run started, or zero. An interrupted run counts, so
// that a process that keeps crashing does not probe at every start.
//
// It reads every run of the tier: a run whose outcome could not be stored stays
// open however many runs follow it.
func (s *Scheduler) recover(ctx context.Context, tier model.Tier) (time.Time, error) {
	runs, err := s.store.ScanRuns(ctx, model.ScanFilter{Tier: tier})
	if err != nil {
		return time.Time{}, err
	}
	for index := range runs {
		run := &runs[index]
		if run.Status != model.ScanRunning {
			continue
		}
		run.Status, run.Error, run.FinishedAt = model.ScanFailed, interruptedText, wallNow()
		if err := s.store.SaveScanRun(ctx, *run); err != nil {
			return time.Time{}, err
		}
	}
	last, _ := lastEnded(runs)
	return last.StartedAt, nil
}
