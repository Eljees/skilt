# Patching a skill

A skill has at most one patch, `patches/<name>.patch` in the [catalog directory](catalog.md). It holds every change you want on top of the upstream skill.

`sync` applies it to the upstream files at the locked commit, never to the installed copy. If it does not apply, `sync` stops before changing anything. It applies before the skill is renamed, so it uses the upstream name.

## Create or change a patch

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

Then run `skilt sync unslop`, or the same `skilt upgrade` command again if you are fixing a failed upgrade.

Without `--directory`, `git apply` run in a subdirectory silently skips the patch. `git diff-index` ignores your diff settings, such as `diff.noprefix`, which would change the paths in the patch.

## Drop a patch

Delete its file and run `skilt sync unslop`.

## Local edits

`skilt diff NAME` shows edits made directly to an installed skill. The next `sync` that updates the skill discards them, so move the ones you want to keep into the patch.
