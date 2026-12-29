package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"

	"github.com/victorlacorte/skilt/internal/catalog"
	"github.com/victorlacorte/skilt/internal/render"
	"github.com/victorlacorte/skilt/internal/source"
)

// Confirm asks whether to apply the plan. An error aborts the sync.
type Confirm func() (bool, error)

// Options configures Sync.
type Options struct {
	Names   []string // Empty means the whole catalog, including removals.
	DryRun  bool
	Confirm Confirm // Nil means yes.
	Out     io.Writer
}

type action string

const (
	add    action = "install"
	update action = "update"
	remove action = "remove"
)

type change struct {
	name      string
	action    action
	condition Condition
	before    string // Digest of what is installed now.
	files     []render.File
	commit    string
	diff      string
}

func (c change) describe() string {
	s := fmt.Sprintf("%s %s", c.action, c.name)
	switch c.condition {
	case Modified:
		s += " (discards local edits)"
	case Unmanaged:
		s += " (replaces a directory skilt did not install)"
	}
	return s
}

// plan is everything that a sync writes, and what it reports without writing.
type plan struct {
	lock        catalog.Lock
	lockChanged bool
	changes     []change
	adopt       []string // Already as wanted: apply records them in the state file.
	forget      []string // Left the catalog, nothing to remove: apply drops them from the state file.
	blocked     []string
	links       linkPlan
}

// Sync makes installed skills match the catalog and links them for Claude Code.
// It shows the whole plan and asks once, and only if the lockfile or a skill
// would change.
func Sync(ctx context.Context, c *catalog.Catalog, d *Destination, o Options) error {
	return syncResolving(ctx, c, d, o, nil)
}

// Upgrade syncs the skills of repos after resolving their refs again, so it
// ignores o.Names. No repos means every repository in the catalog.
func Upgrade(ctx context.Context, c *catalog.Catalog, d *Destination, repos []string, o Options) error {
	o.Names = nil
	var upgrade []string // Each chosen repository that is in the catalog, once.
	for _, name := range c.Names() {
		repo := c.Skills[name].Repository
		if len(repos) > 0 && !slices.Contains(repos, repo) {
			continue
		}
		o.Names = append(o.Names, name)
		if !slices.Contains(upgrade, repo) {
			upgrade = append(upgrade, repo)
		}
	}
	for _, repo := range repos {
		if !slices.Contains(upgrade, repo) {
			return fmt.Errorf("%q is not in the catalog", repo)
		}
	}
	for _, repo := range upgrade {
		if _, ok := c.Lock[repo]; !ok {
			return fmt.Errorf("%s is not locked; run skilt sync first", repo)
		}
	}
	// No names would mean everything, removals included.
	if len(o.Names) == 0 {
		return nil
	}
	return syncResolving(ctx, c, d, o, upgrade)
}

// syncResolving is Sync, resolving the refs of the upgrade repositories again.
func syncResolving(ctx context.Context, c *catalog.Catalog, d *Destination, o Options, upgrade []string) error {
	p, err := planSync(ctx, c, d, o.Names, upgrade)
	if err != nil {
		return err
	}
	p.print(o.Out, c.Lock, d)
	if o.DryRun {
		return blockedError(p.blocked)
	}
	if o.Confirm != nil && (p.lockChanged || len(p.changes) > 0) {
		yes, err := o.Confirm()
		if err != nil {
			return fmt.Errorf("nothing was changed: %w", err)
		}
		if !yes {
			fmt.Fprintln(o.Out, "Nothing was changed.")
			return blockedError(p.blocked)
		}
	}
	if err := p.apply(ctx, c, d, o.Out); err != nil {
		return err
	}
	return blockedError(p.blocked)
}

// planSync works out what syncing names changes, and writes nothing. Without
// names it covers the whole catalog, including removals. It resolves the refs of
// the upgrade repositories again.
func planSync(ctx context.Context, c *catalog.Catalog, d *Destination, names, upgrade []string) (plan, error) {
	var p plan
	full := len(names) == 0
	if full {
		names = c.Names()
	}
	for _, name := range names {
		if _, ok := c.Skills[name]; !ok {
			return p, fmt.Errorf("%q is not in the catalog", name)
		}
	}
	client := source.NewClient()
	defer client.Close()

	lock, names, rendered, err := relock(ctx, client, c, names, upgrade)
	if err != nil {
		return p, err
	}
	p.lock = lock
	for _, name := range names {
		locked := lock[c.Skills[name].Repository]
		condition, before, err := d.check(name, locked.Skills[name].Digest)
		if err != nil {
			return p, fmt.Errorf("%s: %w", name, err)
		}
		if condition == OK {
			p.adopt = append(p.adopt, name)
			continue
		}
		if condition == Blocked {
			p.blocked = append(p.blocked, name)
			continue
		}
		files := rendered[name]
		// relock renders only what it locks. A current skill comes from the lock.
		if files == nil {
			if files, err = renderLocked(ctx, client, c, name); err != nil {
				return p, fmt.Errorf("%s: %w", name, err)
			}
		}
		ch := change{name: name, action: add, condition: condition, files: files, commit: locked.Commit}
		var old render.Side // What the diff starts from, if there is one.
		if condition != Missing {
			ch.action, ch.before = update, render.Digest(before)
			old = render.Side{Label: "installed/" + name, Files: before}
		} else if was, ok := c.Current(name); ok && was.Digest != locked.Skills[name].Digest {
			// An upgrade shows what changed even if the skill is not installed.
			old.Label = "locked/" + name
			if old.Files, err = renderLocked(ctx, client, c, name); err != nil {
				return p, fmt.Errorf("%s: %w", name, err)
			}
		}
		if old.Label != "" {
			if ch.diff, err = render.Diff(ctx, old, render.Side{Label: "updated/" + name, Files: files}); err != nil {
				return p, fmt.Errorf("%s: %w", name, err)
			}
		}
		p.changes = append(p.changes, ch)
	}
	if full {
		if err := p.prune(c, d); err != nil {
			return p, err
		}
	}
	p.lockChanged = !reflect.DeepEqual(p.lock, c.Lock)
	p.links, err = d.planLinks(names, p.changes, full)
	return p, err
}

// prune drops what left the catalog from the lock and plans its removal.
func (p *plan) prune(c *catalog.Catalog, d *Destination) error {
	for repo, r := range p.lock {
		maps.DeleteFunc(r.Skills, func(name string, _ catalog.LockedSkill) bool { return c.Skills[name].Repository != repo })
		if len(r.Skills) == 0 {
			delete(p.lock, repo)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(d.state.Skills)) {
		if _, ok := c.Skills[name]; ok {
			continue
		}
		condition, before, err := d.check(name, "")
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if condition == Missing || condition == Blocked {
			p.forget = append(p.forget, name)
			continue
		}
		p.changes = append(p.changes, change{name: name, action: remove, condition: condition, before: render.Digest(before)})
	}
	return nil
}

// print shows the plan. The diffs come first, so that the summary is right above
// the question.
func (p *plan) print(out io.Writer, old catalog.Lock, d *Destination) {
	for _, ch := range p.changes {
		fmt.Fprint(out, ch.diff)
	}
	printLock(out, old, p.lock)
	for _, ch := range p.changes {
		fmt.Fprintln(out, ch.describe())
	}
	for _, name := range p.blocked {
		fmt.Fprintf(out, "skip %s: %s is a symlink or a file\n", name, d.path(name))
	}
	p.links.print(out)
	if !p.lockChanged && len(p.changes) == 0 && len(p.blocked) == 0 && p.links.empty() {
		fmt.Fprintln(out, "Everything is in sync.")
	}
}

// printLock lists each repository whose entry in the lockfile changes or is
// dropped.
func printLock(out io.Writer, old, lock catalog.Lock) {
	for _, repo := range slices.Sorted(maps.Keys(lock)) {
		was, r := old[repo], lock[repo]
		if reflect.DeepEqual(was, r) {
			continue
		}
		line := fmt.Sprintf("lock %s at %s", repo, r.Commit[:12])
		if r.ResolvedRef != "" { // Empty when the ref is a commit.
			line += " (" + r.ResolvedRef + ")"
		}
		if was.Commit != "" && was.Commit != r.Commit {
			line += ", was at " + was.Commit[:12]
		}
		fmt.Fprintln(out, line)
	}
	for _, repo := range slices.Sorted(maps.Keys(old)) {
		if _, ok := lock[repo]; !ok {
			fmt.Fprintf(out, "unlock %s\n", repo)
		}
	}
}

// apply writes the plan, unless a skill it changes was edited since.
func (p *plan) apply(ctx context.Context, c *catalog.Catalog, d *Destination, out io.Writer) error {
	// With --force there was no question, but planning takes a while too.
	for _, ch := range p.changes {
		if err := d.verify(ch); err != nil {
			return fmt.Errorf("nothing was changed: %s: %w", ch.name, err)
		}
	}
	if p.lockChanged {
		if err := c.SaveLock(p.lock); err != nil {
			return err
		}
	}
	for _, name := range p.adopt {
		locked := p.lock[c.Skills[name].Repository]
		if err := d.record(name, installed{locked.Commit, locked.Skills[name].Digest}); err != nil {
			return err
		}
	}
	for _, name := range p.forget {
		if err := d.forget(name); err != nil {
			return err
		}
	}
	for _, ch := range p.changes {
		if err := ctx.Err(); err != nil {
			return err
		}
		var err error
		if ch.action == remove {
			err = d.remove(ch.name)
		} else {
			err = d.replace(ch.name, ch.files, ch.commit)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", ch.name, err)
		}
		fmt.Fprintf(out, "done: %s %s\n", ch.action, ch.name)
	}
	return d.applyLinks(p.links, out)
}

// verify checks that the installed skill is still the one ch was planned for.
func (d *Destination) verify(ch change) error {
	condition, now, err := d.check(ch.name, "")
	if err != nil {
		return err
	}
	unchanged := condition == Missing
	if ch.action != add {
		unchanged = condition != Missing && condition != Blocked && render.Digest(now) == ch.before
	}
	if !unchanged {
		return errors.New("changed while skilt was running; run sync again")
	}
	return nil
}

func blockedError(names []string) error {
	if len(names) == 0 {
		return nil
	}
	return fmt.Errorf("skipped %d skill(s) blocked by a symlink or file", len(names))
}

// Status is one line of `skilt status`.
type Status struct {
	Name      string
	Condition Condition
	Commit    string // Locked commit; empty if not locked.
	Note      string
}

// List reports on every catalog skill, and on skills skilt installed that have
// since left the catalog. It does not use the network.
func List(c *catalog.Catalog, d *Destination) ([]Status, error) {
	var list []Status
	for _, name := range c.Names() {
		entry, locked := c.Current(name)
		condition, _, err := d.check(name, entry.Digest)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		s := Status{Name: name, Condition: condition, Commit: entry.Commit}
		if !locked {
			s.Note = "not locked"
			if pinned, ok := c.Pinned(name); ok {
				s.Commit, s.Note = pinned.Commit, "patches changed"
			}
		}
		list = append(list, s)
	}
	for _, name := range slices.Sorted(maps.Keys(d.state.Skills)) {
		if _, ok := c.Skills[name]; ok {
			continue
		}
		condition, _, err := d.check(name, d.state.Skills[name].Digest)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		list = append(list, Status{Name: name, Condition: condition, Note: "not in the catalog"})
	}
	return list, nil
}
