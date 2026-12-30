// Command skilt installs agent skills pinned to exact upstream commits.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/victorlacorte/skilt/internal/catalog"
	"github.com/victorlacorte/skilt/internal/install"
)

type command struct {
	name    string
	args    string // What follows the flags, for help.
	summary string
	// run defines the command's flags, checks its arguments and does the work.
	run func(ctx context.Context, flags *flag.FlagSet, args []string, confirm install.Confirm, out io.Writer) error
}

var commands = []command{
	{"status", "", "Compare installed skills with the lockfile, without the network", runStatus},
	{"sync", " [NAME...]", "Make installed skills and their Claude Code links match the catalog", runSync},
	{"upgrade", " REPOSITORY...|--all", "Move locked repositories to the latest upstream commit", runUpgrade},
	{"diff", " NAME", "Show local edits to a skill, or what upgrading changes", runDiff},
	{"doctor", "", "Report references between skills that may be broken", runDoctor},
}

var errUsage = errors.New("invalid usage")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	info, err := os.Stdin.Stat()
	interactive := err == nil && info.Mode()&os.ModeCharDevice != 0
	err = run(ctx, os.Args[1:], os.Stdin, interactive, os.Stdout, os.Stderr)
	switch {
	case errors.Is(err, errUsage):
		fmt.Fprintf(os.Stderr, "skilt: %v\n\n", err)
		usage(os.Stderr)
		os.Exit(2)
	case err != nil:
		fmt.Fprintf(os.Stderr, "skilt: %v\n", err)
		os.Exit(1)
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, "Usage: skilt COMMAND [flags] [NAME...]\n\nCommands:\n")
	for _, c := range commands {
		fmt.Fprintf(w, "  %-8s%s\n", c.name, c.summary)
	}
	fmt.Fprint(w, "\nRun 'skilt COMMAND -h' for the flags of a command.\n")
}

func run(ctx context.Context, args []string, in io.Reader, interactive bool, out, errOut io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: missing command", errUsage)
	}
	switch args[0] {
	case "help", "-h", "-help", "--help":
		usage(out)
		return nil
	}
	i := slices.IndexFunc(commands, func(c command) bool { return c.name == args[0] })
	if i < 0 {
		return fmt.Errorf("%w: unknown command %q", errUsage, args[0])
	}
	c := commands[i]
	flags := flag.NewFlagSet(c.name, flag.ContinueOnError)
	// Otherwise the flag package prints its own errors and usage. main reports
	// errors, and help that was asked for is printed below, to out.
	flags.SetOutput(io.Discard)
	err := c.run(ctx, flags, args[1:], prompt(ctx, in, interactive, errOut), out)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(out, "Usage: skilt %s [flags]%s\n\n%s.\n\nFlags:\n", c.name, c.args, c.summary)
		flags.SetOutput(out)
		flags.PrintDefaults()
		return nil
	}
	return err
}

// parse parses the flags, which must all come before the names.
func parse(flags *flag.FlagSet, args []string) error {
	err := flags.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		return err
	}
	if err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	for _, arg := range flags.Args() {
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("%w: flags must come before names: %s", errUsage, arg)
		}
	}
	return nil
}

func catalogFlag(flags *flag.FlagSet) *string {
	return flags.String("catalog", "", "read the catalog in `DIR` (default $XDG_CONFIG_HOME/skilt or ~/.config/skilt)")
}

// loadCatalog reads the catalog in dir, or in the default directory if dir is
// empty.
func loadCatalog(dir string) (*catalog.Catalog, error) {
	if dir == "" {
		// Not os.UserConfigDir, which is ~/Library/Application Support on macOS.
		config := os.Getenv("XDG_CONFIG_HOME")
		// The XDG specification says to ignore relative paths.
		if !filepath.IsAbs(config) {
			home, err := os.UserHomeDir()
			if err != nil {
				return nil, err
			}
			config = filepath.Join(home, ".config")
		}
		dir = filepath.Join(config, "skilt")
	}
	return catalog.Load(dir)
}

// load reads the catalog and opens the destination that skills are installed into.
func load(dir string) (*catalog.Catalog, *install.Destination, error) {
	c, err := loadCatalog(dir)
	if err != nil {
		return nil, nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}
	d, err := install.Open(home)
	if err != nil {
		return nil, nil, err
	}
	return c, d, nil
}

func runStatus(_ context.Context, flags *flag.FlagSet, args []string, _ install.Confirm, out io.Writer) error {
	dir := catalogFlag(flags)
	if err := parse(flags, args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: status takes no names", errUsage)
	}
	c, d, err := load(*dir)
	if err != nil {
		return err
	}
	list, err := install.List(c, d)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, s := range list {
		commit := "-"
		if s.Commit != "" {
			commit = s.Commit[:12]
		}
		line := fmt.Sprintf("%s\t%s\t%s", s.Name, s.Condition, commit)
		if s.Note != "" {
			line += "\t" + s.Note
		}
		fmt.Fprintln(w, line)
	}
	return w.Flush()
}

func runSync(ctx context.Context, flags *flag.FlagSet, args []string, confirm install.Confirm, out io.Writer) error {
	dir := catalogFlag(flags)
	options := syncFlags(flags, confirm, out)
	if err := parse(flags, args); err != nil {
		return err
	}
	c, d, err := load(*dir)
	if err != nil {
		return err
	}
	o := options()
	o.Names = flags.Args()
	return install.Sync(ctx, c, d, o)
}

func runUpgrade(ctx context.Context, flags *flag.FlagSet, args []string, confirm install.Confirm, out io.Writer) error {
	dir := catalogFlag(flags)
	all := flags.Bool("all", false, "upgrade every repository in the catalog")
	options := syncFlags(flags, confirm, out)
	if err := parse(flags, args); err != nil {
		return err
	}
	if *all == (flags.NArg() > 0) {
		return fmt.Errorf("%w: upgrade takes repositories or --all", errUsage)
	}
	c, d, err := load(*dir)
	if err != nil {
		return err
	}
	return install.Upgrade(ctx, c, d, flags.Args(), options())
}

// syncFlags defines the flags that sync and upgrade share. After parsing, the
// returned function gives the options that they select.
func syncFlags(flags *flag.FlagSet, confirm install.Confirm, out io.Writer) func() install.Options {
	dryRun := flags.Bool("dry-run", false, "show what would change, without changing it")
	force := flags.Bool("force", false, "do not ask before changing the lockfile or installed skills, even if local edits would be lost")
	return func() install.Options {
		o := install.Options{DryRun: *dryRun, Out: out}
		if !*force {
			o.Confirm = confirm
		}
		return o
	}
}

func runDiff(ctx context.Context, flags *flag.FlagSet, args []string, _ install.Confirm, out io.Writer) error {
	dir := catalogFlag(flags)
	upstream := flags.Bool("upstream", false, "compare the locked skill with the latest upstream, instead of with the installed one")
	if err := parse(flags, args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("%w: diff takes one name", errUsage)
	}
	if *upstream {
		c, err := loadCatalog(*dir)
		if err != nil {
			return err
		}
		text, err := install.UpstreamDiff(ctx, c, flags.Arg(0))
		fmt.Fprint(out, text)
		return err
	}
	c, d, err := load(*dir)
	if err != nil {
		return err
	}
	text, err := install.LocalDiff(ctx, c, d, flags.Arg(0))
	fmt.Fprint(out, text)
	return err
}

func runDoctor(ctx context.Context, flags *flag.FlagSet, args []string, _ install.Confirm, out io.Writer) error {
	dir := catalogFlag(flags)
	if err := parse(flags, args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: doctor takes no names", errUsage)
	}
	c, err := loadCatalog(*dir)
	if err != nil {
		return err
	}
	findings, err := install.Doctor(ctx, c)
	if err != nil {
		return err
	}
	for _, f := range findings {
		fmt.Fprintln(out, f)
	}
	if len(findings) == 0 {
		fmt.Fprintln(out, "No broken references found.")
	}
	return nil
}

func prompt(ctx context.Context, in io.Reader, interactive bool, out io.Writer) install.Confirm {
	reader := bufio.NewReader(in)
	return func() (bool, error) {
		if !interactive {
			return false, errors.New("the plan needs confirmation; run in a terminal or pass --force")
		}
		fmt.Fprint(out, "Apply these changes? [y/N] ")
		type answer struct {
			line string
			err  error
		}
		// Read in the background so Ctrl-C works while waiting.
		ch := make(chan answer, 1)
		go func() {
			line, err := reader.ReadString('\n')
			ch <- answer{line, err}
		}()
		select {
		case <-ctx.Done():
			fmt.Fprintln(out)
			return false, ctx.Err()
		case a := <-ch:
			if a.err != nil {
				return false, fmt.Errorf("no answer: %w", a.err)
			}
			reply := strings.ToLower(strings.TrimSpace(a.line))
			return reply == "y" || reply == "yes", nil
		}
	}
}
