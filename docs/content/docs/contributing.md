---
title: "Contributing"
description: "Build, test and release Network Atlas, and work on this site"
icon: "handshake"
weight: 400
---

The repository contains one Go module, the application in `projects/network-atlas`. It builds on the shared `udit.ca/base-cli` module for the command scaffolding and self-update. The application has no Python runtime or PyInstaller dependency.

```bash
task test     # gofmt, go vet, race tests, and 85% statement-coverage gate
task build    # native CGO-disabled build into artifacts/
gol build projects # what CI runs: test, release build, smoke test
task          # build, then test
task dev      # test, build, install to ~/bin and restart the service
task snapshot # build and collect
task serve    # foreground server
task status   # daemon status
```

`task dev` replaces `~/bin/network-atlas` and restarts your service. The first time, it also points the service at that program and keeps its data directory. When a test or the build fails, nothing is installed.

Direct development commands:

```bash
cd projects/network-atlas
go test ./...
go vet ./...
go build .
```

Device types, derived names and service labels come from the rule table in `internal/rules/rules.yaml`, whose header describes the format. To recognize another device or service, add a rule there and a case to the tests of that package.

Every pull request must use [Conventional Commits](https://www.conventionalcommits.org/) and strictly increase the semantic version in the root `version.yaml`. CI runs [golem](https://github.com/duplicateguid/golem)'s shared workflow: `gol build projects` runs `task test`, builds the executable, and runs CLI smoke tests.

After a successful push to `main`, CI creates GitHub Release `v<version>` at that commit and attaches the tested Linux executable as `network-atlas`. Releases are immutable: if the tag exists, the job warns and publishes nothing.

## Documentation

This site is a [Hugo](https://gohugo.io) site in `docs/`, using the [arcane-docs](https://github.com/duplicateguid/arcane-docs) theme.
Hugo and Dart Sass are pinned in `mise.toml`.

```bash
task docs:serve     # live-reloading site at http://localhost:1313
task docs:build     # build to docs/public; fails on any warning
```

Pages are Markdown files under `docs/content/docs/`. The sidebar follows the folders and each page's `weight`.
See `docs/README.md` for the details.
