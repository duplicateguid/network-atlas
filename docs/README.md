# Documentation site

This folder is a [Hugo](https://gohugo.io) site using the [arcane-docs](https://github.com/duplicateguid/arcane-docs)
theme. The theme, its layouts and its search come from the module, so this folder holds only content, images,
`hugo.toml` and `go.mod`. See the theme's [README](https://github.com/duplicateguid/arcane-docs#readme) for its
settings, shortcodes and how to change the look.

## Build and serve

Hugo, Go and Dart Sass are pinned in the repository's `mise.toml`. The `docs:*` tasks run Hugo through
`mise exec`, which installs the pinned versions on first use, so mise needs to be installed but not activated in
your shell.

| Task | Does |
|---|---|
| `task docs:serve` | Live-reloading site at http://localhost:1313, search included. |
| `task docs:build` | Builds into `docs/public`. Any Hugo warning fails the build. |

The `Docs` workflow (`.github/workflows/docs.yaml`) builds the site on every pull request that touches `docs/`.
It deploys to GitHub Pages on a push to `main`.

A build adds a `require` line for the theme to `go.mod`, so `git status` shows the file as modified. **Do not
commit that change**: leaving it out means every fresh build takes the newest theme release. `go.sum` is ignored.

## Writing pages

- Pages are Markdown files under `content/docs/`. The sidebar follows the folders and orders pages by the
  `weight` in their front matter; there is no separate sidebar file. A folder is a section, and its `_index.md`
  is the section's page.
- Start each page with front matter holding its `title`; the theme renders it as the page heading, so the
  Markdown starts at `##`.
- Link to another page by its file, relative to the current one: `[config](config.md#targets)`.
- Put images under `static/images/` and refer to them with a leading slash, as in
  `![Overview](/images/network-atlas-overview.png)`.
- Link to files outside `docs/` with a full GitHub URL.
