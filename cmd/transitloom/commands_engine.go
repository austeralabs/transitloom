package main

import (
	"context"
	"fmt"
	"os"

	"github.com/transitloom/transitloom/internal/engine"
	"github.com/transitloom/transitloom/internal/platform/config"
)

func init() {
	commands["engine"] = command{1, "import|start|run|stop <engine>, or list", "Manage MOTIS engines; the server runs these itself.",
		func(ctx context.Context, a []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			self, err := os.Executable()
			if err != nil {
				return err
			}
			e := engine.Engines{Motis: cfg.Motis(), ReleasesDir: cfg.ReleasesDir(), Self: self}
			if a[0] == "list" {
				names, err := e.List()
				for _, n := range names {
					fmt.Println(n)
				}
				return err
			}
			if len(a) != 2 {
				return fmt.Errorf("usage: transitloom engine import|start|run|stop <engine>")
			}
			switch a[0] {
			case "import":
				return e.Import(ctx, a[1])
			case "start":
				url, err := e.Start(a[1])
				if err == nil {
					fmt.Println(url)
				}
				return err
			case "run":
				return e.Run(ctx, a[1])
			case "stop":
				return e.Stop(a[1])
			}
			return fmt.Errorf("unknown engine command %q", a[0])
		}}
}
