package app

import (
	"context"
	"errors"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/parse"
)

// RunTier implements model.TierRunner: it runs the collectors of a tier, reads
// what they captured, asks the devices about themselves and merges it all.
func (a *App) RunTier(ctx context.Context, request model.ScanRequest, progress func(model.ScanProgress)) error {
	defer a.prune()
	result, runErr := a.runner.Run(ctx, request, progress)
	// How the collectors fared is kept also when the run was stopped.
	saveErr := a.store.SaveCollectorStates(context.WithoutCancel(ctx), result.States)
	if runErr != nil {
		return errors.Join(runErr, saveErr)
	}
	seen, err := a.read(ctx, result.Directory, request.Tier)
	if err != nil {
		return errors.Join(err, saveErr)
	}
	probed, probeErr := a.probe(ctx, request, seen)
	mergeErr := a.merge(ctx, request, result.Probed, append(seen, probed...))
	return errors.Join(saveErr, probeErr, mergeErr, ctx.Err())
}

// read parses a run directory, saves what it says of this machine and returns
// what it saw.
func (a *App) read(ctx context.Context, directory string, tier model.Tier) ([]model.Observation, error) {
	parsed, err := parse.Run(directory, tier)
	if err != nil {
		return nil, err
	}
	if err := a.saveHost(ctx, parsed.Host); err != nil {
		return nil, err
	}
	return a.dropBridged(ctx, parsed.Observations), nil
}

// saveHost saves what a run says of this machine, keeping what it leaves out.
func (a *App) saveHost(ctx context.Context, host model.Host) error {
	stored, err := a.store.Host(ctx)
	if err != nil {
		return err
	}
	if host.Interface == "" {
		host.Interface = stored.Interface
	}
	if host.Kernel == "" {
		host.Kernel = stored.Kernel
	}
	return a.store.SaveHost(ctx, host)
}

// merge merges a round. Only a sweep that finished, over the subnets on which
// every host had the chance to answer, counts a device that it missed.
func (a *App) merge(
	ctx context.Context, request model.ScanRequest, probed []model.Subnet, observations []model.Observation,
) error {
	// What a stopped run saw is still true, and is merged also then.
	kept := context.WithoutCancel(ctx)
	if ctx.Err() == nil && request.Tier == model.TierSweep && len(probed) > 0 {
		sweep := model.ScanRequest{RunID: request.RunID, Tier: request.Tier, Subnets: probed}
		return a.merger.FinishSweep(kept, sweep, observations)
	}
	return a.merger.Observe(kept, observations)
}
