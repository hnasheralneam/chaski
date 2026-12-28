package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"

	"chaski/internal/backup"
	"chaski/internal/config"
	"chaski/internal/defaults"
	"chaski/internal/store"
)

func runBackupCmd(name string, args []string) int {
	fl := flag.NewFlagSet(name, flag.ContinueOnError)
	fl.Usage = func() {
		fmt.Fprintln(os.Stderr, `Usage:
  chaski export [-home DIR] [FILE.zip]   save everything to a new zip file; Chaski may be running
  chaski import [-home DIR] FILE.zip     replace everything with a backup; stop Chaski first

The file holds your sessions, settings, tools, plugins, and workspace, including API keys and saved logins. Keep it private.`)
	}
	home := fl.String("home", "", "path to CHASKI_HOME")
	if err := fl.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fl.NArg() > 1 || name == "import" && fl.NArg() != 1 {
		fl.Usage()
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := runBackup(ctx, name, *home, fl.Arg(0)); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		return 1
	}
	return 0
}

func runBackup(ctx context.Context, name, home, file string) error {
	home, err := config.ResolveHome(home)
	if err != nil {
		return err
	}
	if name == "import" {
		if err := backup.Check(file); err != nil {
			return err
		}
		if err := backup.Recover(home); err != nil {
			return err
		}
		if _, err := defaults.Install(home); err != nil { // so that a new machine needs no first start
			return err
		}
	}
	cfg, err := config.LoadFromHome(home)
	if err != nil {
		return err
	}
	if name == "import" {
		// Held until the end, so that Chaski does not start in the middle.
		l, err := net.Listen("tcp", cfg.Server.ListenAddr)
		if err != nil {
			return fmt.Errorf("stop Chaski first, or import on its Settings page: %w", err)
		}
		defer l.Close()
	}
	st, err := store.New(ctx, cfg.Database.DSN)
	if err != nil {
		return err
	}
	defer st.Close()
	if name == "export" {
		if file == "" {
			file = backup.FileName()
		}
		if err := backup.ExportFile(ctx, file, cfg, st, home, version); err != nil {
			return err
		}
		fmt.Printf("Saved %s. It contains API keys and saved logins, so keep it private.\n", file)
		return nil
	}
	before, err := backup.Import(ctx, file, cfg, st, home, version)
	if err != nil {
		return err
	}
	fmt.Printf("Imported %s. What was here before is in %s.\n", file, before)
	return nil
}
