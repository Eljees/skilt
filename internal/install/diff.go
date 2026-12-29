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
	if _, ok := c.Skills[name]; !ok {
		return "", fmt.Errorf("%q is not in the catalog", name)
	}
	if _, ok := c.Pinned(name); !ok {
		return "", fmt.Errorf("%s is not locked; run skilt sync first", name)
	}
	entry, ok := c.Current(name)
	if !ok {
		return "", fmt.Errorf("the patches of %s changed; use skilt sync --dry-run %s", name, name)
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
