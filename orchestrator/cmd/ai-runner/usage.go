package main

import (
	"fmt"
	"io"
)

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "usage: ai-runner <command> [flags]")
	fmt.Fprintln(w, "commands:")
	fmt.Fprintln(w, "  run       execute a sprint until done or blocked")
	fmt.Fprintln(w, "  daemon    poll the sprint queue until SIGINT or SIGTERM")
	fmt.Fprintln(w, "  version   print the ai-runner version")
	printRunUsage(w)
	printDaemonUsage(w)
}

func printRunUsage(w io.Writer) {
	fmt.Fprintln(w, "run flags:")
	fmt.Fprintln(w, "  --sprint=<sprint-id>      required sprint identifier")
	fmt.Fprintln(w, "  --max-workers=<n>         maximum parallel tasks")
	fmt.Fprintln(w, "  --config=<path>           configuration file path")
	fmt.Fprintln(w, "  --workspace=<dir>         workspace root override")
	fmt.Fprintln(w, "  --model <role>=<name>     model override per role, repeatable")
	fmt.Fprintln(w, "  --dry-run                 print the resolved plan without running")
}

func printDaemonUsage(w io.Writer) {
	fmt.Fprintln(w, "daemon flags:")
	fmt.Fprintln(w, "  --sprint=<sprint-id>      required sprint identifier")
	fmt.Fprintln(w, "  --interval=<duration>     queue polling interval, default 30s")
	fmt.Fprintln(w, "  --max-workers=<n>         maximum parallel tasks")
	fmt.Fprintln(w, "  --config=<path>           configuration file path, relative to cwd")
	fmt.Fprintln(w, "  --workspace=<dir>         workspace root override")
}
