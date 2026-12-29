# skilt

skilt (skill + quilt) installs agent skills into `~/.agents/skills`, pinned to exact upstream commits, with your own patches on top.

```sh
go install ./cmd/skilt
skilt sync --catalog ./catalog --dry-run
skilt sync --catalog ./catalog
skilt status --catalog ./catalog
```

Flags come before names, as in `skilt sync --dry-run unslop`. `skilt help` lists the commands and `skilt COMMAND -h` shows the flags of one.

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

## Claude Code

Claude Code reads `~/.claude/skills`, not `~/.agents/skills`, so `skilt sync` links each skill it installs: `~/.claude/skills/<name>` points to `../../.agents/skills/<name>`. It restores missing links, removes links into `~/.agents/skills` whose skill is gone, and creates `~/.claude/skills` if needed. With names, it only adds the links of those skills.

A file, a directory or a link to somewhere else with a skill's name is reported and left alone. If `~/.claude` or `~/.claude/skills` is a symlink, skilt reports it and changes no links.

## Patching a skill

Patches live in `patches/<name>/` in the catalog directory, are named like `0001-title.patch` and apply in number order. If one does not apply, `sync` stops before changing anything. They apply before the skill is renamed, so they use its upstream name.

skilt does not create patches. Use Git in a checkout of the upstream repository:

```sh
patches=~/.config/skilt/patches/unslop # in your catalog directory
git clone https://github.com/cursor/plugins
git -C plugins checkout COMMIT         # the skill's commit in catalog.lock.json
cd plugins/pstack/skills/unslop        # the skill's path in catalog.json

# If the skill already has patches, start from their result.
# If it has none yet, skip both of these lines.
git apply --index --directory="$(git rev-parse --show-prefix)" "$patches"/*.patch
git commit -m patched

# Edit the files, then save the changes. NNNN is 0001, or the next number
# after the existing patches.
git add -A .
mkdir -p "$patches"
git diff-index -p --cached --binary --relative HEAD > "$patches/NNNN-title.patch"
skilt sync unslop
```

Without `--directory`, `git apply` run in a subdirectory silently skips the patches. `git diff-index` ignores your diff settings, such as `diff.noprefix`, which would change the paths in the patch.

`skilt diff NAME` shows edits made directly to an installed skill.

## Renaming a skill

The key in `catalog.json` is the installed name. If it differs from upstream, skilt rewrites `name:` in `SKILL.md`. Changing the key of an existing entry makes it a new skill: rename its patch directory too, and expect it to be locked again at the latest version.

## License

[MIT](LICENSE)
