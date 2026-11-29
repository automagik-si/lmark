package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"automagik.si/lmark/internal/arena"
)

func arenaCommand(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Println(`lmark arena init --dir PRIVATE [--closes RFC3339] [--withhold-media]
lmark arena serve --dir PRIVATE [--port 8443]
lmark arena refit --dir PRIVATE --cut arena/YYYY-MM-DD/NUMBER [--ledger]
lmark arena review --dir PRIVATE --receipt PRIVATE --decision hold|revoke|purge`)
		return nil
	}
	fs := flag.NewFlagSet("arena "+args[0], flag.ContinueOnError)
	dir := fs.String("dir", "", "private directory outside Git (0700)")
	switch args[0] {
	case "init":
		closes := fs.String("closes", "", "closing time in RFC3339, defaults to 24 hours from now")
		withhold := fs.Bool("withhold-media", false, "exercise the withheld-media state")
		if err := arenaFlags(fs, args[1:], dir); err != nil {
			return err
		}
		t := time.Now().Add(24 * time.Hour)
		if *closes != "" {
			var err error
			t, err = time.Parse(time.RFC3339, *closes)
			if err != nil {
				return err
			}
		}
		if err := arena.Init(*dir, t, !*withhold); err != nil {
			return err
		}
		fmt.Println("Private batch frozen. Local credentials are in local-codes.json under the arena directory.")
		return nil
	case "serve":
		port := fs.Int("port", 8443, "port used on the three loopback hosts (zero for an available port)")
		if err := arenaFlags(fs, args[1:], dir); err != nil {
			return err
		}
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		return arena.Serve(ctx, *dir, *port, func(origin string) {
			fmt.Printf("Private loopback arena at %s\nTrust anchor: trust.pem in the arena directory\n", origin)
		})
	case "refit":
		id := fs.String("cut", "", "private cut ID")
		check := fs.Bool("ledger", false, "also reproduce the cutoff from retained private events")
		if err := arenaFlags(fs, args[1:], dir); err != nil {
			return err
		}
		cut, err := arena.Refit(*dir, *id, *check)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(cut)
	case "review":
		receipt := fs.String("receipt", "", "private ballot or completion receipt")
		decision := fs.String("decision", "", "hold, revoke, or purge")
		if err := arenaFlags(fs, args[1:], dir); err != nil {
			return err
		}
		return arena.Review(*dir, *receipt, *decision)
	default:
		return errors.New("unknown arena operation")
	}
}

func arenaFlags(fs *flag.FlagSet, args []string, dir *string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dir == "" || fs.NArg() != 0 {
		return errors.New("a private --dir and named options are required")
	}
	return nil
}
