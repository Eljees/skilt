# skilt

skilt (skill + quilt) installs agent skills into `~/.agents/skills`, pinned to exact upstream commits, with your own patch on top of each.

## Getting started

skilt needs Go and Git. `go install` puts it in `$GOBIN`, or in `$(go env GOPATH)/bin` when that is unset. The directory must be on your `PATH`.

```sh
go install github.com/victorlacorte/skilt/cmd/skilt@latest
mkdir -p ~/.config/skilt
```

Create `~/.config/skilt/catalog.json`, which lists the skills you want, from the example under [Catalog](#catalog). Then preview the changes, apply them and check the result:

```sh
skilt sync --dry-run
skilt sync
skilt status
```

Flags come before names, as in `skilt sync --dry-run unslop`. `skilt help` lists the commands and `skilt COMMAND -h` shows the flags of one.

## Catalog

skilt reads its catalog, lockfile and patches from `$XDG_CONFIG_HOME/skilt`, or `~/.config/skilt` when that variable is unset, empty or relative. `--catalog DIR` overrides it.

`catalog.json` groups the skills by upstream repository and is edited by hand:

```json
{
  "mattpocock/skills": {
    "skills": {
      "grilling": "skills/productivity/grilling",
      "domain-modeling": "skills/engineering/domain-modeling"
    }
  },
  "cursor/plugins": {
    "ref": "main",
    "skills": { "unslop": "pstack/skills/unslop" }
  }
}
```

Each key is a GitHub `owner/repo`. Under `skills`, keys are installed names, which must differ across repositories, and values are paths in the repository. `ref` is optional: a tag, a branch or a 40-character commit.

All skills of a repository come from one commit, which `skilt sync` records in `catalog.lock.json`, next to the catalog, with the content digest of each skill. Commit both files. A symlinked lockfile is updated through the link, so you can manage the directory with `stow --no-folding`.

A new repository is locked to its `ref`, or without one to the HEAD of its default branch. A skill added later comes from the same commit. The commit only moves when you change the `ref`, which locks all the repository's skills again, or when you [upgrade](#upgrading). When it moves, `skilt sync NAME` syncs all of that repository's skills, named or not, so that they stay on one commit.

### Older formats

skilt rejects files in an older format instead of converting them. There are two cases:

- **The catalog or lockfile has a `schemaVersion`.** Rewrite `catalog.json` as above and delete `catalog.lock.json`, so that `sync` writes a new one.
- **The lockfile has `patches` lists, or patches are in `patches/<name>/`.** Skills used to have several patches. Delete each `patches` list from `catalog.lock.json`, but keep the file so that the commits do not move. Replace each directory with one `patches/<name>.patch`. If it holds a single patch, move that file. If it holds several, first follow [Patching a skill](#patching-a-skill), giving `git apply` the old files, `~/.config/skilt/patches/<name>/*.patch`, instead of `"$patch"`, and then delete the directory. Then run `skilt sync`.

## Sync

`skilt sync` shows its whole plan: the commits it locks, the skills it installs, updates and removes, the diffs of updates, and the links it changes. It says which updates and removals lose local edits, and which directories it would replace that it did not install.

Then it asks once. Unless you answer yes, it writes nothing. There is no question when neither the lockfile nor an installed skill would change, for example when only a link is missing.

Without a terminal, a `sync` that would ask fails without writing, so scripts need `--force`, which skips the question. `--dry-run` shows the plan and stops. If you edit a skill while the question is open, `sync` stops before writing anything.

A skill blocked by a symlink or a file is not part of the plan: `sync` reports it, carries out the rest and exits with an error.

## Upgrading

`skilt upgrade OWNER/REPO...` moves locked repositories to the latest commit of their `ref`: the tip of a branch, or without a `ref` the HEAD of the default branch. `skilt upgrade --all` does it for every repository in the catalog. A repository pinned to a commit does not move. One pinned to a tag stays on that tag, so it only moves if the tag itself was moved upstream. To go to another version, change `ref` and run `skilt sync`.

An upgrade is a `sync` of the chosen repositories' skills that resolves their refs again: it shows the plan, asks once, and takes `--dry-run` and `--force`. It removes no skill and leaves other repositories alone. As in `sync`, each diff starts from the installed skill, or from the locked one if the skill is not installed. To see only what changed upstream in one skill, with your patch applied to both versions, run `skilt diff --upstream NAME`, which writes nothing.

If a patch no longer applies at the new commit, or a skill's path is gone, the error names the skill and the commit, and nothing is written. Fix a moved path in `catalog.json`. For a patch, follow [Patching a skill](#patching-a-skill) with the commit from the error, and resolve the conflicts. In both cases, run `skilt upgrade` again rather than `skilt sync`, which would still use the old commit.

## Claude Code

Claude Code reads `~/.claude/skills`, not `~/.agents/skills`, so `skilt sync` links each skill it installs: `~/.claude/skills/<name>` points to `../../.agents/skills/<name>`. It restores missing links, removes links into `~/.agents/skills` whose skill is gone, and creates `~/.claude/skills` if needed. With names, it only adds the links of the skills it syncs.

A file, a directory or a link to somewhere else with a skill's name is reported and left alone. If `~/.claude` or `~/.claude/skills` is a symlink, skilt reports it and changes no links.

## References between skills

Skills mention each other by name, and a mention breaks when the name does not lead to that skill on your machine. `skilt doctor` lists the places where a catalog skill, with its patch, mentions another skill of its repository that:

- is not in the catalog,
- is installed under another name, or
- has the name of a skill you install from another repository.

```
grill-with-docs: SKILL.md:12: "interview" is not in the catalog
```

Matching is by whole name and case-sensitive. A match can be an ordinary word: a skill called `how` also matches "how". To fix a real reference, patch the text (see below), or add the skill to the catalog under its upstream name. Findings do not change the exit status.

doctor fetches the locked commits, so it needs the network, and each repository must be locked by `skilt sync` first. It cannot detect references to repositories outside the catalog, and it does not look for references from one repository to another.

## Patching a skill

A skill has at most one patch, `patches/<name>.patch` in the catalog directory. It holds every change you want on top of the upstream skill. `sync` applies it to the upstream files at the locked commit, never to the installed copy. If it does not apply, `sync` stops before changing anything. It applies before the skill is renamed, so it uses the upstream name.

skilt does not create patches. Use Git in a checkout of the upstream repository. The steps are the same for a new patch, a change to one, and one that no longer applies:

```sh
patch=~/.config/skilt/patches/unslop.patch # in your catalog directory
git clone https://github.com/cursor/plugins
git -C plugins checkout COMMIT             # from catalog.lock.json, or from a failed upgrade's error
cd plugins/pstack/skills/unslop            # the skill's path in catalog.json

# If the skill already has a patch, start from its result. If not, skip this.
git apply --3way --directory="$(git rev-parse --show-prefix)" "$patch"

# Edit the files and resolve any conflicts, then save all the changes.
git add -A .
mkdir -p "$(dirname "$patch")"
git diff-index -p --cached --binary --relative HEAD > "$patch"
```

Then run `skilt sync unslop`, or the same `skilt upgrade` command again if you are fixing a failed upgrade. To drop a patch, delete its file and run `skilt sync unslop`.

Without `--directory`, `git apply` run in a subdirectory silently skips the patch. `git diff-index` ignores your diff settings, such as `diff.noprefix`, which would change the paths in the patch.

`skilt diff NAME` shows edits made directly to an installed skill.

## Renaming a skill

The key under `skills` is the installed name. If it differs from upstream, skilt rewrites `name:` in `SKILL.md`. Changing the key of an existing entry makes it a new skill: rename its patch too. It comes from the same commit as before.

## License

[MIT](LICENSE)
