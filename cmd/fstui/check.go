// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/nuclear-gumbo/fstui/internal/check"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/problem"
	"github.com/nuclear-gumbo/fstui/internal/statedir"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

const checkUsage = `Usage: fstui check [options]

Look at every pool and Btrfs filesystem once, print what is wrong, and
exit. It changes nothing and sends nothing: run it from cron, a systemd
timer or a monitoring system, which act on its output and exit status
(docs/check.md).

With --new it prints only what changed since the last run, and nothing
when nothing did: cron mails a job's output, so a scheduled check tells
of a problem once, and once more when it clears.

Exit status, the same with --new: 0 nothing wrong, 1 a warning, 2 an
error, 3 a machine could not be read. Wrong options also exit 2.
`

// The exit status of fstui check, as monitoring systems read it.
const (
	checkOK = iota
	checkWarning
	checkError
	checkUnread
)

// runCheck is fstui check.
func runCheck(args []string, stdout, stderr io.Writer) int {
	fs := pflag.NewFlagSet("fstui check", pflag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {}
	onlyNew := fs.Bool("new", false, "print only problems that are new or cleared since the last run")
	fs.BoolP("help", "h", false, "print this help, then exit")
	switch err := fs.Parse(args); {
	case errors.Is(err, pflag.ErrHelp):
		return report(stdout, 0, "%s\nOptions:\n%s", checkUsage, optionList(fs))
	case err != nil:
		return report(stderr, exitUsage, "fstui check: %v\n", err)
	case fs.NArg() > 0:
		return report(stderr, exitUsage, "fstui check: unexpected argument %q\n", fs.Arg(0))
	}
	if help, _ := fs.GetBool("help"); help {
		return report(stdout, 0, "%s\nOptions:\n%s", checkUsage, optionList(fs))
	}
	runs, local, notices, err := checkRuns()
	for _, n := range notices {
		_, _ = fmt.Fprintf(stderr, "fstui check: %s\n", n) // a failed write shows in the status below
	}
	if err != nil {
		return report(stderr, checkUnread, "fstui check: %v\n", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), runs[0].Config.Check.Timeout)
	defer cancel()
	status := checkOK
	for _, r := range runs {
		r.Keep = *onlyNew
		res := r.Once(ctx)
		text := resultText(r, res, *onlyNew)
		if (len(runs) > 1 || !local) && text != "" { // a report without a heading is this machine's
			text = r.Host + ":\n" + text
		}
		if code := report(stdout, statusOf(res), "%s", text); code != statusOf(res) {
			return checkUnread // the report could not be written
		}
		status = max(status, statusOf(res))
	}
	return status
}

// checkRuns builds the runs of a check, one per machine in check.hosts,
// this machine first. Their connections to other hosts close by
// themselves once unused (remote.persist).
// onHere reports whether this machine is one of them; its backends'
// notices are given only then.
func checkRuns() (runs []check.Run, onHere bool, notices []string, err error) {
	local, unchecked, here, notices, err := checkRun()
	if err != nil {
		return nil, false, notices, err
	}
	onHere, hosts, problems := local.Config.CheckedHosts()
	notices = append(notices, problems...)
	switch {
	case onHere && unchecked == nil:
		runs = append(runs, local)
		notices = append(notices, here...)
	case onHere && len(hosts) == 0:
		return nil, false, notices, fmt.Errorf("%w; to check other hosts, list them in check.hosts", unchecked)
	case onHere:
		notices = append(notices, "this machine is not checked: "+unchecked.Error())
	}
	remote, more := remoteRuns(local, hosts)
	notices = append(notices, more...)
	runs = append(runs, remote...)
	switch {
	case len(runs) == 0 && len(hosts) > 0:
		return nil, false, notices, errors.New("no host is left to check")
	case len(runs) == 0:
		return nil, false, notices, errors.New("check.hosts names no host to check")
	}
	return runs, onHere && unchecked == nil, notices, nil
}

// checkRun builds this machine's run from the configuration and the
// backends. unchecked is why this machine has nothing to check (its
// Source is then nil); its configuration and state directory still
// serve the other hosts' runs. here are notices about this machine's
// backends, for when it is checked.
func checkRun() (r check.Run, unchecked error, here, notices []string, err error) {
	user, err := config.UserFile()
	if err != nil {
		user = ""
	}
	cfg, problems := config.Load(config.Files(user)...)
	for _, p := range problems {
		notices = append(notices, p.String())
	}
	src, err := checkSource(cfg)
	switch btr := btrfsCheckSource(cfg); {
	case btr != nil && errors.Is(err, execute.ErrNotFound): // no ZFS here: nothing to say
		src = btr
	case btr != nil && err != nil: // Btrfs is checked without ZFS
		first, _, _ := strings.Cut(err.Error(), "\n")
		here = append(here, "ZFS is not checked: "+first)
		src = btr
	case err != nil:
		src, unchecked = nil, err
	case btr != nil && src != nil:
		src = check.Combined{src, btr}
	case btr != nil:
		src = btr
	case src == nil:
		unchecked = errors.New("neither ZFS nor Btrfs is here to check")
	}
	dir, err := statedir.Dir()
	if err != nil {
		return check.Run{}, nil, nil, notices, err
	}
	host, _ := os.Hostname()
	boot, _ := os.ReadFile(bootIDPath)
	return check.Run{
		Source: src, Config: cfg, StateDir: checkStateDir(filepath.Join(dir, "check")),
		Host: host, Boot: strings.TrimSpace(string(boot)), ZED: check.DetectZED(procDir, check.ZEDConfig),
		Now: time.Now,
	}, unchecked, here, notices, nil
}

// resultText is a run's report: one line per problem, worst first, and
// what else is worth knowing; with onlyNew, the problems new since the
// last run and those that cleared, or nothing.
func resultText(r check.Run, res check.Result, onlyNew bool) string {
	var b strings.Builder
	line := func(word, text string) { fmt.Fprintf(&b, "%-7s  %s\n", word, termtext.New(text).Display()) }
	ps := res.Problems
	if onlyNew {
		ps = res.New()
	} else if len(ps) == 0 {
		b.WriteString("No problems.\n")
	}
	for _, sev := range []problem.Severity{problem.Error, problem.Warning, problem.Info} {
		for _, p := range ps {
			if p.Severity == sev {
				line(p.Severity.String(), p.Text)
			}
		}
	}
	if onlyNew {
		for _, text := range res.Cleared() {
			line("cleared", text)
		}
	} else {
		for _, note := range []string{res.EventsNote, r.ZED.Describe()} {
			if note != "" {
				b.WriteString(note + "\n")
			}
		}
	}
	if res.StateErr != nil {
		fmt.Fprintf(&b, "%v\n", res.StateErr)
	}
	return b.String()
}

// statusOf is a run's exit status.
func statusOf(res check.Result) int {
	switch {
	case res.Unread:
		return checkUnread
	case res.Worst() == problem.Error:
		return checkError
	case res.Worst() == problem.Warning:
		return checkWarning
	}
	return checkOK
}
