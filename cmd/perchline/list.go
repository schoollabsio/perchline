package main

import (
	"flag"
	"fmt"

	"github.com/schoollabsio/perchline/perchline"
)

func cmdList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	cf := &commonFlags{}
	cf.add(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfgPath := resolveConfigPath(cf)
	if cfgPath == "" {
		return fmt.Errorf("list: --config is required")
	}
	cfg, err := perchline.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	fmt.Printf("%-24s %-24s %s\n", "ID", "NAME", "SCHEDULE")
	fmt.Printf("%-24s %-24s %s\n", "--", "----", "----------")
	for _, a := range cfg.Operators {
		sched := ""
		if a.Schedule != nil {
			if a.Schedule.Cron != "" {
				sched = "cron: " + a.Schedule.Cron
			} else if a.Schedule.Interval != "" {
				sched = "interval: " + a.Schedule.Interval
			}
		} else {
			sched = "(on-demand)"
		}
		enabled := "*"
		if a.Enabled != nil && !*a.Enabled {
			enabled = ""
		}
		fmt.Printf("%-4s %-20s %-24s %s\n", enabled, a.ID, trunc(a.Name, 24), sched)
	}
	return nil
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
