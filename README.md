# skilt

skilt (skill + quilt) installs agent skills into `~/.agents/skills`, pinned to exact upstream commits, with your own patches on top.

```sh
go install ./cmd/skilt
skilt sync --catalog ./catalog --dry-run
skilt sync --catalog ./catalog
skilt status --catalog ./catalog
```

## Catalog

skilt reads its catalog, lockfile and patches from `$XDG_CONFIG_HOME/skilt`, or `~/.config/skilt` when that variable is unset, empty or relative. `--catalog DIR` overrides it.

`catalog.json` lists the skills and is edited by hand:

```json
{
  "schemaVersion": 2,
  "skills": {
    "unslop": {
      "repository": "cursor/plugins",
      "path": "pstack/skills/unslop"
    }
  }
}
```

`skilt sync` writes `catalog.lock.json` next to it, with the commit, date and content digest of each skill. Commit both. A symlinked lockfile is updated through the link, so you can manage the directory with `stow --no-folding`.

## Patching a skill

```sh
skilt patch unslop                                  # prints a directory to edit
skilt patch unslop --save DIR --title shorter-intro # saves the edits as a patch
skilt sync unslop
```

Patches are stored in `patches/<name>/` in the catalog directory and apply in number order. If one does not apply, `sync` stops before changing anything.

`skilt diff NAME` shows edits made directly to an installed skill.

## Renaming a skill

The key in `catalog.json` is the installed name. If it differs from upstream, skilt rewrites `name:` in `SKILL.md`. Changing the key of an existing entry makes it a new skill: rename its patch directory too, and expect it to be locked again at the latest version.

## License

[MIT](LICENSE)
