package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"chaski/internal/config"
	"chaski/internal/plugins"
)

// printAccess shows what a plugin asks to reach. Approving it is left to the web page.
func printAccess(mgr *plugins.Manager, id string) {
	list, err := mgr.List()
	if err != nil {
		return
	}
	for _, p := range list {
		a := p.Access
		if p.ID != id || a == nil || !a.Pending && a.Problem == "" {
			continue
		}
		fmt.Println("  It asks for access that is off until you approve it on the Tools page:")
		if a.MCP != "" && a.MCP != a.Approved.MCP {
			fmt.Printf("  - Tools from the MCP server %s\n", a.MCP)
			if len(a.Sends) > 0 {
				fmt.Printf("    Your %s is sent there.\n", strings.Join(a.Sends, ", "))
			}
		}
		for _, n := range a.Network {
			if !slices.Contains(a.Approved.Network, n) {
				fmt.Printf("  - Its page connects to %s, and can send anything it can read there\n", n)
			}
		}
		if a.Problem != "" {
			fmt.Printf("  %s\n", a.Problem)
		}
	}
}

func runPluginCmd(args []string) int {
	usage := func() {
		fmt.Fprintln(os.Stderr, `Usage:
  chaski plugin list [-home DIR]
  chaski plugin install [-home DIR] <id> [<id>...]
  chaski plugin update [-home DIR] [<id>...]   (every plugin with a newer version when no id is given)
  chaski plugin remove [-home DIR] <id> [<id>...]

Official plugins are fetched from plugins/ in hnasheralneam/chaski (override with CHASKI_PLUGINS_REPO, CHASKI_PLUGINS_REF, CHASKI_PLUGINS_PATH).`)
	}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		usage()
		if len(args) == 0 {
			return 2
		}
		return 0
	}

	sub := args[0]
	fs := flag.NewFlagSet("plugin "+sub, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	home := fs.String("home", "", "path to CHASKI_HOME directory (default: $CHASKI_HOME or ./data)")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	homeDir, err := config.ResolveHome(*home)
	if err != nil {
		fmt.Fprintf(os.Stderr, "find home: %v\n", err)
		return 1
	}
	mgr, err := plugins.New(homeDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "plugins: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	switch sub {
	case "list", "ls":
		res, err := mgr.Catalog(ctx, true)
		if err != nil {
			fmt.Fprintf(os.Stderr, "list official plugins: %v\n", err)
			return 1
		}
		if len(res.Plugins) == 0 {
			fmt.Printf("No official plugins found in %s (%s:%s).\n", res.Repo, res.Ref, res.Path)
			return 0
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tVERSION\tSTATUS\tNAME\tDESCRIPTION")
		for _, p := range res.Plugins {
			status := "available"
			if p.Installed {
				status = "installed"
			}
			if p.UpdateAvailable {
				status = "update available"
				if p.InstalledVersion != "" {
					status += " (" + p.InstalledVersion + " installed)"
				}
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", p.ID, cmp.Or(p.Version, "-"), status, p.Name, strings.Join(strings.Fields(p.Description), " "))
		}
		_ = tw.Flush()
		return 0

	case "update", "upgrade":
		res, err := mgr.Catalog(ctx, true)
		if err != nil {
			fmt.Fprintf(os.Stderr, "check for updates: %v\n", err)
			return 1
		}
		ids := fs.Args()
		all := len(ids) == 0
		published := map[string]plugins.CatalogEntry{}
		for _, p := range res.Plugins {
			published[p.ID] = p
			if all && p.UpdateAvailable {
				ids = append(ids, p.ID)
			}
		}
		if len(ids) == 0 {
			fmt.Println("No plugin updates available.")
			return 0
		}
		for _, id := range ids {
			p := published[id]
			// Without a published version there is nothing to compare, so the plugin is fetched again.
			if p.Installed && p.Version != "" && !p.UpdateAvailable {
				fmt.Printf("%s is up to date (%s)\n", id, p.InstalledVersion)
				continue
			}
			if err := mgr.InstallOfficial(ctx, id); err != nil {
				fmt.Fprintf(os.Stderr, "update %s: %v\n", id, err)
				return 1
			}
			fmt.Printf("Updated %s to %s\n", id, cmp.Or(p.Version, "the published version"))
			printAccess(mgr, id)
		}
		return 0

	case "install", "add":
		ids := fs.Args()
		if len(ids) == 0 {
			fmt.Fprintln(os.Stderr, "specify at least one plugin id to install")
			usage()
			return 2
		}
		for _, id := range ids {
			if err := mgr.InstallOfficial(ctx, id); err != nil {
				fmt.Fprintf(os.Stderr, "install %s: %v\n", id, err)
				return 1
			}
			fmt.Printf("Installed %s into %s/plugins/%s\n", id, homeDir, id)
			printAccess(mgr, id)
		}
		return 0

	case "remove", "rm", "uninstall":
		ids := fs.Args()
		if len(ids) == 0 {
			fmt.Fprintln(os.Stderr, "specify at least one plugin id to remove")
			usage()
			return 2
		}
		for _, id := range ids {
			if err := mgr.Uninstall(id); err != nil {
				fmt.Fprintf(os.Stderr, "remove %s: %v\n", id, err)
				return 1
			}
			fmt.Printf("Removed %s\n", id)
		}
		return 0

	default:
		fmt.Fprintf(os.Stderr, "unknown plugin subcommand %q\n", sub)
		usage()
		return 2
	}
}
