package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"chaski/internal/config"
	"chaski/internal/plugins"
)

func runPluginCmd(args []string) int {
	usage := func() {
		fmt.Fprintln(os.Stderr, `Usage:
  chaski plugin list [-home DIR]
  chaski plugin install [-home DIR] <id> [<id>...]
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
		fmt.Fprintln(tw, "ID\tSTATUS\tNAME\tDESCRIPTION")
		for _, p := range res.Plugins {
			status := "available"
			if p.Installed {
				status = "installed"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", p.ID, status, p.Name, strings.Join(strings.Fields(p.Description), " "))
		}
		_ = tw.Flush()
		return 0

	case "install", "add", "update":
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
