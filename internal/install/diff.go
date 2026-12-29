package install

import (
	"context"
	"fmt"

	"github.com/victorlacorte/skilt/internal/catalog"
	"github.com/victorlacorte/skilt/internal/render"
	"github.com/victorlacorte/skilt/internal/source"
)

// LocalDiff shows how the installed skill differs from the locked one.
func LocalDiff(ctx context.Context, c *catalog.Catalog, d *Destination, name string) (string, error) {
	entry, err := diffable(c, name)
	if err != nil {
		return "", err
	}
	condition, files, err := d.check(name, entry.Digest)
	if err != nil {
		return "", err
	}
	switch condition {
	case OK:
		return "", nil
	case Missing, Blocked:
		return "", fmt.Errorf("%s is %s", name, condition)
	}
	client := source.NewClient()
	defer client.Close()
	locked, err := renderLocked(ctx, client, c, name)
	if err != nil {
		return "", err
	}
	return render.Diff(ctx, render.Side{Label: "locked/" + name, Files: locked}, render.Side{Label: "installed/" + name, Files: files})
}

// UpstreamDiff shows how the latest upstream skill differs from the locked one,
// both patched. It does not read the installed skill.
func UpstreamDiff(ctx context.Context, c *catalog.Catalog, name string) (string, error) {
	if _, err := diffable(c, name); err != nil {
		return "", err
	}
	client := source.NewClient()
	defer client.Close()
	locked, err := renderLocked(ctx, client, c, name)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	s := c.Skills[name]
	_, commit, err := client.Resolve(ctx, s.Repository, s.Ref)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	latest, err := renderAt(ctx, client, c, name, commit)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	text, err := render.Diff(ctx, render.Side{Label: "locked/" + name, Files: locked}, render.Side{Label: "latest/" + name, Files: latest})
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return text, nil
}

// diffable returns the lock entry of name, if its locked content can be rendered.
func diffable(c *catalog.Catalog, name string) (catalog.Locked, error) {
	if _, ok := c.Skills[name]; !ok {
		return catalog.Locked{}, fmt.Errorf("%q is not in the catalog", name)
	}
	if _, ok := c.Pinned(name); !ok {
		return catalog.Locked{}, fmt.Errorf("%s is not locked; run skilt sync first", name)
	}
	entry, ok := c.Current(name)
	if !ok {
		return catalog.Locked{}, fmt.Errorf("the patches of %s changed; use skilt sync --dry-run %s", name, name)
	}
	return entry, nil
}
