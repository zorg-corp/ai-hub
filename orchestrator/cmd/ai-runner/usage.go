package main

import (
	"fmt"
	"io"
)

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "usage: ai-runner <command> [flags]")
	fmt.Fprintln(w, "commands:")
	fmt.Fprintln(w, "  run       execute a sprint until done or blocked")
	fmt.Fprintln(w, "  daemon    plan incoming statements and poll the sprint queue until SIGINT or SIGTERM")
	fmt.Fprintln(w, "  plan      draft, iterate on and approve a statement plan")
	fmt.Fprintln(w, "  version   print the ai-runner version")
	printRunUsage(w)
	printDaemonUsage(w)
	printPlanUsage(w)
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

func printPlanUsage(w io.Writer) {
	fmt.Fprintln(w, "plan flags:")
	fmt.Fprintln(w, "  --sprint=<sprint-id>      required sprint identifier")
	fmt.Fprintln(w, "  --statement=<NNNN>        required statement identifier")
	fmt.Fprintln(w, "  --feedback=<path.json>    feedback file, incompatible with --prompt and --approve")
	fmt.Fprintln(w, "  --prompt=<text>           free-form feedback prompt")
	fmt.Fprintln(w, "  --approve                 slice tasks from the approved plan")
	fmt.Fprintln(w, "  --config=<path>           configuration file path, relative to cwd")
	fmt.Fprintln(w, "  --workspace=<dir>         workspace root override")
	fmt.Fprintln(w, "state-aware flags:")
	fmt.Fprintln(w, "  New, Drafting, Blocked    no flags (draft, resume or no-op)")
	fmt.Fprintln(w, "  AwaitingFeedback          no flags, --feedback, --prompt, --approve, --approve --prompt")
	fmt.Fprintln(w, "  Slicing, ReadyToRun       no flags or --approve")
}
