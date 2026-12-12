// SPDX-License-Identifier: GPL-3.0-or-later

package check

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/format"
)

// A rule is a condition on one measure of a pool or Btrfs filesystem
// (how full it is, how many devices are down), its severity and the line
// fstui check prints while it holds.
type rule struct {
	Name   string
	Metric string
	Op     string
	Value  string // the threshold, in the metric's unit: 80, 500G, 24h, ONLINE
	// ErrorValue, if set, is a second threshold past which the problem is
	// an error, as a pool going from nearly full to full.
	ErrorValue string
	Severity   string // info, warning, error
	Text       string // with placeholders: {pool}, {value}, {threshold}, {detail}
}

// rules are the rules fstui check applies, with the thresholds the views
// warn at, so the two never disagree.
func rules(th config.Thresholds) []rule {
	set := map[string]func(*rule){
		"pool-unhealthy": nil, "data-errors": nil, "version-mismatch": nil,
		"capacity":             func(r *rule) { r.Value, r.ErrorValue = strconv.Itoa(th.CapacityWarn), strconv.Itoa(th.CapacityError) },
		"fragmentation":        func(r *rule) { r.Value = strconv.Itoa(th.FragmentationWarn) },
		"scrub-overdue":        func(r *rule) { r.Value = strconv.Itoa(th.ScrubOverdueDays) },
		"checkpoint-held":      func(r *rule) { r.Value = config.FormatDuration(th.CheckpointAge) },
		"kernel-events":        func(r *rule) { r.Value, r.Severity = "error", "error" },
		"btrfs-device-missing": nil, "btrfs-device-errors": nil, "btrfs-raid56-metadata": nil,
		"btrfs-unfinished-conversion": nil, "btrfs-scrub-errors": nil,
		"btrfs-low-unallocated": func(r *rule) { r.Value = strconv.Itoa(max(th.BtrfsUnallocated, 1)) + "G" },
		"btrfs-scrub-overdue":   func(r *rule) { r.Value = strconv.Itoa(th.ScrubOverdueDays) },
	}
	var out []rule
	for _, r := range builtin {
		adjust, on := set[r.Name]
		if !on {
			continue
		}
		if adjust != nil {
			adjust(&r)
		}
		out = append(out, r)
	}
	return out
}

// metric is a measure a backend reports for each pool, or for the
// system, that a rule compares; Kind is its unit.
type metric struct {
	Name, Kind string // Kind: percent, bytes, count, days, duration, ms, state, events
}

// metrics are the measures rules use. A backend reports what it can; a
// pool without a measure never matches a rule on it.
var metrics = []metric{
	{"capacity", "percent"},
	{"free", "bytes"},
	{"fragmentation", "percent"},
	{"health", "state"},
	{"devices_down", "count"},
	{"device_errors", "count"},
	{"data_errors", "count"},
	{"scrub_age", "days"},
	{"resilvering", "count"},
	{"checkpoint_age", "duration"},
	{"read_wait", "ms"},
	{"write_wait", "ms"},
	{"versions_differ", "count"},
	{"btrfs_missing", "count"},
	{"btrfs_device_errors", "count"},
	{"btrfs_metadata_room", "bytes"},
	{"btrfs_parity_metadata", "count"},
	{"btrfs_scrub_errors", "count"},
	{"btrfs_scrub_age", "days"},
	{"btrfs_profiles", "count"},
	{"events", "events"},
}

// metricNamed returns a metric by name.
func metricNamed(name string) (metric, bool) {
	i := slices.IndexFunc(metrics, func(m metric) bool { return m.Name == name })
	if i < 0 {
		return metric{}, false
	}
	return metrics[i], true
}

// builtin are the rules fstui check knows, by name; rules picks those it
// applies and gives them the views' thresholds.
var builtin = []rule{
	{
		Name: "pool-unhealthy", Metric: "health", Op: "!=", Value: "ONLINE", Severity: "error",
		Text: "{pool} is {value}{detail}",
	},
	{
		Name: "device-down", Metric: "devices_down", Op: ">", Value: "0", Severity: "error",
		Text: "{pool} has devices that are not online{detail}",
	},
	{
		Name: "device-errors", Metric: "device_errors", Op: ">", Value: "0", Severity: "warning",
		Text: "{pool}: devices report {value} read, write or checksum errors",
	},
	{
		Name: "data-errors", Metric: "data_errors", Op: ">", Value: "0", Severity: "error",
		Text: "{pool} has {value} data errors; zpool status -v {pool} lists the files",
	},
	{
		Name: "capacity", Metric: "capacity", Op: ">=", Value: "80", ErrorValue: "90", Severity: "warning",
		Text: "{pool} is {value} full (from {threshold})",
	},
	{
		Name: "low-free-space", Metric: "free", Op: "<", Value: "100G", Severity: "warning",
		Text: "{pool} has {value} free (below {threshold})",
	},
	{
		Name: "fragmentation", Metric: "fragmentation", Op: ">=", Value: "50", Severity: "warning",
		Text: "free space in {pool} is {value} fragmented",
	},
	{
		Name: "scrub-overdue", Metric: "scrub_age", Op: ">", Value: "35", Severity: "warning",
		Text: "{pool} was last scrubbed {value} ago (overdue after {threshold})",
	},
	{
		Name: "resilvering", Metric: "resilvering", Op: ">", Value: "0", Severity: "info",
		Text: "{pool} is resilvering{detail}",
	},
	{
		Name: "checkpoint-held", Metric: "checkpoint_age", Op: ">", Value: "24h", Severity: "warning",
		Text: "{pool} has held a checkpoint for {value}; remove, attach, detach, split and reguid are blocked until it is discarded",
	},
	{
		Name: "slow-reads", Metric: "read_wait", Op: ">", Value: "50", Severity: "warning",
		Text: "reads on {pool} wait {value} on average (over {threshold})",
	},
	{
		Name: "slow-writes", Metric: "write_wait", Op: ">", Value: "50", Severity: "warning",
		Text: "writes on {pool} wait {value} on average (over {threshold})",
	},
	{
		Name: "version-mismatch", Metric: "versions_differ", Op: ">", Value: "0", Severity: "warning",
		Text: "the ZFS userland and kernel module differ{detail}; reboot or reload the module",
	},
	{
		Name: "btrfs-device-missing", Metric: "btrfs_missing", Op: ">", Value: "0", Severity: "error",
		Text: "{name} is missing a device{detail}",
	},
	{
		Name: "btrfs-device-errors", Metric: "btrfs_device_errors", Op: ">", Value: "0", Severity: "warning",
		Text: "{name}: {value} device errors{detail}",
	},
	{
		Name: "btrfs-low-unallocated", Metric: "btrfs_metadata_room", Op: "<", Value: "1G", Severity: "warning",
		Text: "{name} is running out of room for new metadata: {value} unallocated per device (upstream asks for {threshold})",
	},
	{
		Name: "btrfs-raid56-metadata", Metric: "btrfs_parity_metadata", Op: ">", Value: "0", Severity: "error",
		Text: "{name} keeps its metadata in RAID5 or RAID6; upstream says to use raid1 or raid1c3",
	},
	{
		Name: "btrfs-unfinished-conversion", Metric: "btrfs_profiles", Op: ">", Value: "0", Severity: "warning",
		Text: "{name} has two profiles for the same data: a conversion did not finish",
	},
	{
		Name: "btrfs-scrub-errors", Metric: "btrfs_scrub_errors", Op: ">", Value: "0", Severity: "warning",
		Text: "the last scrub of {name} found {value} errors{detail}",
	},
	{
		Name: "btrfs-scrub-overdue", Metric: "btrfs_scrub_age", Op: ">", Value: "35", Severity: "warning",
		Text: "{name} was last scrubbed {value} ago (overdue after {threshold})",
	},
	{
		Name: "kernel-events", Metric: "events", Op: ">=", Value: "error", Severity: "warning",
		Text: "{detail}",
	},
}

// threshold reads a rule's value in its metric's unit: a number for
// percent, count, days, ms and ratio; a size such as 500G for bytes; a
// duration such as 24h, in hours; a word for a state; a severity for
// events. A number comes back as number, a word as word.
func threshold(metric, value string) (number float64, word string, err error) {
	m, ok := metricNamed(metric)
	if !ok {
		return 0, "", fmt.Errorf("unknown measure %q", metric)
	}
	switch m.Kind {
	case "state":
		if !stateWord.MatchString(value) {
			return 0, "", fmt.Errorf("want a state such as ONLINE or DEGRADED")
		}
		return 0, strings.ToUpper(value), nil
	case "events":
		if !slices.Contains(config.SeverityNames, value) {
			return 0, "", fmt.Errorf("want one of %v", config.SeverityNames)
		}
		return 0, value, nil
	case "bytes":
		b, err := parseBytes(value)
		return float64(b), "", err
	case "duration":
		d, err := time.ParseDuration(value)
		if err != nil || d < 0 {
			return 0, "", fmt.Errorf("want a duration such as 24h")
		}
		return d.Hours(), "", nil
	}
	f, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0, "", fmt.Errorf("want a number of %s", m.Kind)
	}
	return f, "", nil
}

var stateWord = regexp.MustCompile(`^[A-Za-z]{2,16}$`)

// parseBytes reads a size: a number of bytes, or one with K, M, G, T or
// P (powers of 1024), optionally followed by iB or B.
func parseBytes(s string) (uint64, error) {
	t := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(s), "B"), "i")
	mult := uint64(1)
	if t != "" {
		if i := strings.IndexByte("KMGTP", t[len(t)-1]); i >= 0 {
			mult = 1 << (10 * (i + 1))
			t = t[:len(t)-1]
		}
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil || f < 0 || f*float64(mult) > float64(1<<62) {
		return 0, fmt.Errorf("want a size such as 500G")
	}
	return uint64(f * float64(mult)), nil
}

// formatThreshold writes a threshold in its unit: 80%, 100 GiB, 24h.
func formatThreshold(metric, value string) string {
	num, word, err := threshold(metric, value)
	m, _ := metricNamed(metric)
	switch {
	case err != nil || word != "" || m.Kind == "duration":
		return value // as typed: 24h reads better than 1d
	case m.Kind == "days" && num == 1:
		return "1 day"
	case m.Kind == "days":
		return strconv.FormatFloat(num, 'f', -1, 64) + " days"
	}
	return formatValue(metric, num)
}

// formatValue writes a measure in its unit, the way messages show it.
func formatValue(metric string, v float64) string {
	m, _ := metricNamed(metric)
	switch m.Kind {
	case "percent":
		return fmt.Sprintf("%.0f%%", v)
	case "bytes":
		return format.Size(uint64(math.Max(v, 0)), false)
	case "days":
		return format.Age(time.Duration(v * 24 * float64(time.Hour)))
	case "duration":
		return format.Age(time.Duration(v * float64(time.Hour)))
	case "ms":
		if v == math.Trunc(v) {
			return fmt.Sprintf("%.0f ms", v)
		}
		return fmt.Sprintf("%.1f ms", v)
	}
	return fmt.Sprintf("%.0f", v)
}

// fill puts a subject's values into a message's placeholders: the pool
// ("" is the system), the measured value as written, and the backend's
// detail.
func (t rule) fill(text, subject, value, detail string) string {
	if subject == "" {
		subject = "the system"
	}
	return strings.NewReplacer(
		"{pool}", subject, "{name}", subject, "{value}", value, "{threshold}", formatThreshold(t.Metric, t.Value),
		"{metric}", t.Metric, "{severity}", t.Severity, "{detail}", detail,
	).Replace(text)
}
