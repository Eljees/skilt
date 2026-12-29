# Catalog

skilt reads its catalog, lockfile and patches from `$XDG_CONFIG_HOME/skilt`, or `~/.config/skilt` when that variable is unset, empty or relative. `--catalog DIR` overrides it.

## Format

`catalog.json` groups the skills by upstream repository and is edited by hand:

```json
{
  "https://github.com/mattpocock/skills": {
    "skills": {
      "grilling": "skills/productivity/grilling",
      "domain-modeling": "skills/engineering/domain-modeling"
    }
  },
  "https://github.com/cursor/plugins": {
    "ref": "main",
    "skills": { "unslop": "pstack/skills/unslop" }
  }
}
```

- Each top-level key is the URL of a GitHub repository, `https://github.com/OWNER/REPO`, without `.git` at the end.
- Under `skills`, keys are installed names, which must differ across repositories, and values are paths in the repository.
- `ref` is optional: a tag, a branch or a 40-character commit. Without it, skilt uses the HEAD of the default branch.

## Lockfile

All skills of a repository come from one commit. `skilt sync` records it in `catalog.lock.json`, next to the catalog, with the content digest of each skill. Commit both files.

A skill added later comes from the commit that is already locked. The commit only moves when you change the `ref`, which locks all the repository's skills again, or when you [upgrade](syncing.md#upgrade).

A symlinked lockfile is updated through the link, so you can manage the directory with `stow --no-folding`.

## Renaming a skill

The key under `skills` is the installed name. If it differs from upstream, skilt rewrites `name:` in `SKILL.md`.

Changing the key of an existing entry makes it a new skill, from the same commit as before. If it has a [patch](patching.md), rename that too.
