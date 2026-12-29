package install

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/victorlacorte/skilt/internal/catalog"
	"github.com/victorlacorte/skilt/internal/render"
	"github.com/victorlacorte/skilt/internal/source"
)

// relock returns the lock that syncing names leads to, the skills to sync, and
// the files of the skills it locked on the way. A repository keeps its commit
// until its ref changes, unless it is one to upgrade. All its skills share the
// commit, so getting one locks all of them, and moving to another also syncs all
// of them, named or not.
func relock(ctx context.Context, client *source.Client, c *catalog.Catalog, names, upgrade []string) (catalog.Lock, []string, map[string][]render.File, error) {
	lock := c.Lock.Clone()
	resolved := map[string]bool{} // Repositories that got a commit just now.
	for _, name := range names {
		s := c.Skills[name]
		r, ok := lock[s.Repository]
		atRef := ok && r.Ref == s.Ref
		if resolved[s.Repository] || (atRef && !slices.Contains(upgrade, s.Repository)) {
			continue
		}
		ref, commit, err := client.Resolve(ctx, s.Repository, s.Ref)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", name, err)
		}
		resolved[s.Repository] = true
		// An upgrade may find the commit that is locked already.
		if !atRef || r.Commit != commit {
			lock[s.Repository] = catalog.LockedRepository{Ref: s.Ref, ResolvedRef: ref, Commit: commit, Skills: map[string]catalog.LockedSkill{}}
		}
	}

	var synced []string // In order, each once.
	rendered := map[string][]render.File{}
	for _, name := range c.Names() {
		s := c.Skills[name]
		was := c.Lock[s.Repository].Commit
		moved := was != "" && was != lock[s.Repository].Commit
		wanted := moved || slices.Contains(names, name)
		if wanted {
			synced = append(synced, name)
		}
		if !wanted && !resolved[s.Repository] {
			continue
		}
		if _, current := c.Current(name); current && !moved {
			continue
		}
		files, err := renderAt(ctx, client, c, name, lock[s.Repository].Commit)
		// A repository pinned to a commit cannot move.
		pinned := s.Ref == lock[s.Repository].Commit
		if _, missing := errors.AsType[source.NoPathError](err); missing && !resolved[s.Repository] && !pinned {
			err = fmt.Errorf("%w; to move to the latest commit, run skilt upgrade %s", err, s.Repository)
		}
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", name, err)
		}
		lock[s.Repository].Skills[name] = catalog.LockedSkill{Path: s.Path, Patches: c.LockPatches(name), Digest: render.Digest(files)}
		rendered[name] = files
	}
	return lock, synced, rendered, nil
}

// renderAt renders a skill from upstream at commit, with the catalog's patches.
func renderAt(ctx context.Context, client *source.Client, c *catalog.Catalog, name, commit string) ([]render.File, error) {
	s := c.Skills[name]
	upstream, err := client.Read(ctx, s.Repository, commit, s.Path)
	if err != nil {
		return nil, err
	}
	files, err := render.Skill(ctx, name, upstream, c.Patches[name])
	if err != nil {
		return nil, fmt.Errorf("%s at %s: %w", s.Repository, commit, err)
	}
	return files, nil
}

// renderLocked renders a skill whose lock entry is current, and checks the
// result against the lock.
func renderLocked(ctx context.Context, client *source.Client, c *catalog.Catalog, name string) ([]render.File, error) {
	entry, _ := c.Current(name)
	files, err := renderAt(ctx, client, c, name, entry.Commit)
	if err != nil {
		return nil, err
	}
	if render.Digest(files) != entry.Digest {
		return nil, fmt.Errorf("content at %s does not match the lockfile", entry.Commit)
	}
	return files, nil
}
