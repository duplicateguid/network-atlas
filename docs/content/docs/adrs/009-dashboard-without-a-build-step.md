---
title: "Build the dashboard without a build step"
description: "The dashboard is plain HTML, CSS and ES modules embedded in the executable."
icon: "description"
weight: 90
params:
  status: "Proposed"
  tags: ["dashboard"]
---

## Context

The dashboard grows from one page to four screens: devices, one device, changes and scans. The current page is a single HTML file embedded in the executable. This record is proposed because the choice is a recommendation made while planning, not a requirement.

## Decision

The dashboard is HTML, CSS and ES modules under `internal/resources/ui/`, embedded with `go:embed`. No tool compiles or bundles it.

## Rejected alternatives

- **A React build**: it adds Node to the build and to CI, for four screens.

## Consequences

- `task build` and CI need no Node.
- The files served are the files in the repository.
- There is no component framework; the screens share plain modules instead.
