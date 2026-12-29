# skilt

skilt (skill + quilt) installs agent skills into `~/.agents/skills`, pinned to exact upstream commits, with your own patch on top of each. It also links them into `~/.claude/skills` for Claude Code.

## Getting started

skilt needs Go and Git. Install it, and make sure that Go's `bin` directory (`$(go env GOPATH)/bin` by default) is on your `PATH`:

```sh
go install github.com/victorlacorte/skilt/cmd/skilt@latest
```

List the skills you want in `~/.config/skilt/catalog.json`, by upstream repository. Each skill has a name to install it under and its path in the repository:

```json
{
  "https://github.com/mattpocock/skills": {
    "skills": {
      "grilling": "skills/productivity/grilling"
    }
  }
}
```

Then preview the changes, apply them and check the result:

```sh
skilt sync --dry-run
skilt sync
skilt status
```

## Commands

| Command | Purpose |
| --- | --- |
| `skilt status` | Compare installed skills with the lockfile |
| `skilt sync` | Make installed skills match the catalog |
| `skilt upgrade` | Move repositories to their latest upstream commit |
| `skilt diff` | Show local edits to a skill, or what upgrading changes |
| `skilt doctor` | Report references between skills that may be broken |

`skilt COMMAND -h` shows the flags of a command. Flags come before names, as in `skilt sync --dry-run grilling`.

## Documentation

- [Catalog](docs/catalog.md): choose versions, rename skills, and what the lockfile records.
- [Syncing and upgrading](docs/syncing.md): what each command changes, when it asks, and the Claude Code links.
- [Patching a skill](docs/patching.md): keep your own changes on top of upstream.
- [References between skills](docs/references.md): find and fix what `skilt doctor` reports.

## License

[MIT](LICENSE)
