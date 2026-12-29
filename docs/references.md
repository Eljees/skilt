# References between skills

Skills mention each other by name, and a mention breaks when the name does not lead to that skill on your machine. `skilt doctor` lists the places where a catalog skill, with its patch, mentions another skill of its repository that:

- is not in the catalog,
- is installed under another name, or
- has the name of a skill you install from another repository.

```
grill-with-docs: SKILL.md:12: "interview" is not in the catalog
```

To fix a reference, [patch](patching.md) the text, or add the skill to the [catalog](catalog.md) under its upstream name.

## Limits

- Matching is by whole name and case-sensitive, so a match can be an ordinary word: a skill called `how` also matches "how".
- Findings do not change the exit status.
- doctor fetches the locked commits, so it needs the network, and each repository must be locked by `skilt sync` first.
- It cannot detect references to repositories outside the catalog, and it does not look for references from one repository to another.
