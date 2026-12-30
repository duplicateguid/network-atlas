package server

import (
	"context"
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// recentWindow is the period NetworkStatus.RecentChanges counts.
const recentWindow = 24 * time.Hour

// feedKinds are the kinds of the changes feed. Edits by the user belong to a
// device's history only.
var feedKinds = []model.ChangeKind{
	model.ChangeJoined, model.ChangeWentAway, model.ChangeCameBack, model.ChangeAddressChanged,
	model.ChangeServiceAdded, model.ChangeServiceRemoved, model.ChangeServiceExposure,
}

// feed returns the changes of the feed since a time, newest first.
func (h *handler) feed(ctx context.Context, since time.Time) ([]model.Change, error) {
	changes, err := h.backend.Store.Changes(ctx, model.ChangeFilter{Kinds: feedKinds, Since: since})
	if err != nil {
		return nil, err
	}
	return orEmpty(changes), nil
}

// networkStatus is the header every view shows.
func (h *handler) networkStatus(ctx context.Context, now time.Time) (model.NetworkStatus, error) {
	status := model.NetworkStatus{GeneratedAt: now.UTC(), Subnets: []string{}}
	var err error
	if status.Host, err = h.backend.Store.Host(ctx); err != nil {
		return status, err
	}
	subnets, err := h.backend.Scheduler.Subnets(ctx)
	if err != nil {
		return status, err
	}
	for _, subnet := range subnets {
		if subnet.Approved {
			status.Subnets = append(status.Subnets, subnet.CIDR)
		}
	}
	tiers, err := h.backend.Scheduler.Tiers(ctx)
	if err != nil {
		return status, err
	}
	if sweep, found := tierOf(tiers, model.TierSweep); found {
		status.LastSweepAt, status.NextSweepAt = sweep.LastAt, sweep.NextAt
	}
	if run, running := h.backend.Scheduler.Current(); running {
		status.Current = &run
	}
	recent, err := h.feed(ctx, now.Add(-recentWindow))
	status.RecentChanges = len(recent)
	return status, err
}

func tierOf(tiers []model.TierStatus, tier model.Tier) (model.TierStatus, bool) {
	index := slices.IndexFunc(tiers, func(status model.TierStatus) bool { return status.Tier == tier })
	if index < 0 {
		return model.TierStatus{}, false
	}
	return tiers[index], true
}

// aiStatus is the queue's status with the agent CLI filled in.
func (h *handler) aiStatus(ctx context.Context) (model.AIStatus, error) {
	status, err := h.backend.Queue.Status(ctx)
	if err != nil {
		return model.AIStatus{}, err
	}
	info := h.backend.CLI.Info(ctx)
	status.CLI = &info
	return status, nil
}

// orEmpty keeps a list from being sent as null.
func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
