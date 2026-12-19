---
title: "Contributing"
---

The repository contains one Go module, the application in `projects/network-atlas`. It builds on the shared `github.com/duplicateguid/base-cli/projects/base-cli` module for the command scaffolding and self-update. The application has no Python runtime or PyInstaller dependency.

```bash
task test     # gofmt, go vet, race tests, and 85% statement-coverage gate
task build    # native CGO-disabled build into artifacts/
task          # build, then test
task snapshot # build and collect
task serve    # foreground server
task status   # daemon status
```

Direct development commands:

```bash
cd projects/network-atlas
go test ./...
go vet ./...
go build .
```

Every pull request must use [Conventional Commits](https://www.conventionalcommits.org/) and strictly increase the semantic version in `projects/network-atlas/version.yaml`. CI checks all three Go modules, builds the native executable, and runs CLI smoke tests.

After a successful push to `main`, CI creates GitHub Release `v<version>` at that commit and attaches the tested Linux executable as `network-atlas`. Releases are immutable: an existing tag or release fails the job rather than being overwritten.

## Documentation

This site is a [Hugo](https://gohugo.io) site in `docs/`, using the [E25DX](https://github.com/dumindu/E25DX) theme.
Hugo and [Pagefind](https://pagefind.app) are pinned in `mise.toml`.

```bash
task docs:serve     # live-reloading site at http://localhost:1313 (no search)
task docs:build     # build to docs/public and index it for search; fails on any warning
task docs:preview   # build, then serve docs/public with search at http://localhost:1414
```

Pages are Markdown files under `docs/content/docs/`. A page appears in the sidebar once it is listed in
`docs/data/en/docs/sidebar.yml`. See `docs/README.md` for the details.
