# Syncing and upgrading

## Sync

`skilt sync` makes the installed skills match the [catalog](catalog.md). It shows its whole plan first: the commits it locks, the skills it installs, updates and removes, the diffs of updates, and the links it changes. It says which updates and removals lose local edits, and which directories it would replace that it did not install.

The plan and results go to standard output. The confirmation question goes to standard error, so you can redirect the plan with `skilt sync > plan.txt` and still see the question in your terminal.

It asks once. Unless you answer yes, it writes nothing. There is no question when neither the lockfile nor an installed skill would change, for example when only a link is missing.

- `--dry-run` shows the plan and stops.
- `--force` skips the question. Scripts need it: without a terminal, a `sync` that would ask fails without writing.

`skilt sync NAME...` syncs only the named skills. If their repository's commit moves, it syncs all of that repository's skills, so that they stay on one commit.

If you edit a skill while the question is open, `sync` stops before writing anything. A skill blocked by a symlink or a file is not part of the plan: `sync` reports it, carries out the rest and exits with an error.

## Upgrade

`skilt upgrade` moves locked repositories to the latest commit of their `ref`:

```sh
skilt upgrade https://github.com/cursor/plugins
skilt upgrade --all
```

| `ref` | What an upgrade does |
| --- | --- |
| None | Moves to the HEAD of the default branch |
| Branch | Moves to the tip of the branch |
| Tag | Moves only if the tag itself was moved upstream |
| Commit | Does not move |

To go to another version, change `ref` and run `skilt sync`.

Like `sync`, an upgrade shows its plan, asks once, and takes `--dry-run` and `--force`. It removes no skill and leaves other repositories alone. Each diff starts from the installed skill, or from the locked one if the skill is not installed.

To see only what changed upstream in one skill, with your patch applied to both versions, run `skilt diff --upstream NAME`, which writes nothing.

### When an upgrade fails

If a patch no longer applies at the new commit, or a skill's path is gone, the error names the skill and the commit, and nothing is written.

- **Path:** fix it in `catalog.json`.
- **Patch:** follow [Patching a skill](patching.md) with the commit from the error, and resolve the conflicts.

Then run `skilt upgrade` again rather than `skilt sync`, which would still use the old commit.

## Claude Code links

Claude Code reads `~/.claude/skills`, not `~/.agents/skills`, so `skilt sync` links each skill it installs: `~/.claude/skills/<name>` points to `../../.agents/skills/<name>`. It restores missing links, removes links into `~/.agents/skills` whose skill is gone, and creates `~/.claude/skills` if needed. With names, it only adds the links of the skills it syncs.

A file, a directory or a link to somewhere else with a skill's name is reported and left alone. If `~/.claude` or `~/.claude/skills` is a symlink, skilt reports it and changes no links.
