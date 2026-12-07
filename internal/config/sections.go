// SPDX-License-Identifier: GPL-3.0-or-later

package config

import "strings"

// Section is a group of settings the Config view shows together, by the
// first part of their paths.
type Section struct {
	Title string
	Desc  string   // what the section covers, in a line
	Paths []string // path prefixes ("refresh."), or whole paths ("theme")
}

// Sections are the Config view's groups, in the order it lists them.
// Every setting is in exactly one; a test checks it.
var Sections = []Section{
	{
		"Display", "Theme, sizes, characters, mouse, the first view",
		[]string{"theme", "units", "ascii", "mouse", "natural_scrolling", "ui."},
	},
	{
		"Warnings", "Capacity, fragmentation, scrub, checkpoint and Btrfs space warnings",
		[]string{"thresholds.", "expert"},
	},
	{"Refresh", "How often each view reads ZFS or Btrfs again", []string{"refresh."}},
	{"Charts", "How much time the ARC and I/O graphs show", []string{"charts."}},
	{"Dashboard", "When the dashboard uses two or three columns", []string{"dashboard."}},
	{"Events", "How many kernel events are kept", []string{"events."}},
	{"Limits", "Timeouts and how much of a long listing is kept", []string{"limits."}},
	{"Notifications", "Repeats, how often the service checks, retries", []string{"notifications."}},
	{"Schedules", "When scheduled checks, scrubs and trims run", []string{"schedules."}},
	{"Tune", "How long the Tune tab measures, and its margins", []string{"tune."}},
	{"Remote Hosts", "How fstui connects to other hosts over SSH", []string{"remote."}},
	{"Btrfs", "How Btrfs filesystems are scrubbed and balanced", []string{"btrfs."}},
}

// PlaceIn is where a setting comes within its section: the index of the
// path or prefix that names it.
func PlaceIn(path string) int {
	if i := SectionOf(path); i >= 0 {
		for k, p := range Sections[i].Paths {
			if path == p || strings.HasSuffix(p, ".") && strings.HasPrefix(path, p) {
				return k
			}
		}
	}
	return 0
}

// SectionOf is the section a setting belongs to.
func SectionOf(path string) int {
	for i, s := range Sections {
		for _, p := range s.Paths {
			if path == p || strings.HasSuffix(p, ".") && strings.HasPrefix(path, p) {
				return i
			}
		}
	}
	return -1
}

// labels are what the Config view calls each setting: a name a person
// would use, with its unit. The path is shown beside the selected one.
var labels = map[string]string{
	"theme":                        "Colour Theme",
	"units":                        "Size Units",
	"ascii":                        "Plain Characters Only",
	"mouse":                        "Mouse",
	"natural_scrolling":            "Natural Scrolling",
	"ui.start_view":                "Open on View",
	"ui.storage":                   "Open on ZFS or Btrfs",
	"btrfs.scrub_priority":         "Scrub Priority",
	"btrfs.scrub_read_only":        "Scrub Without Repairing",
	"btrfs.balance_data_usage":     "Balance Steps for Data (%)",
	"btrfs.balance_metadata_usage": "Balance Steps for Metadata (%)",
	"ui.cursor_blink":              "Blinking Cursor",
	"ui.split_from":                "Side-by-Side Detail from Width",
	"ui.text_width":                "Text Wraps at Width",
	"remote.connect_timeout":       "Connect Timeout",
	"remote.alive_interval":        "Check a Quiet Connection Every",
	"remote.persist":               "Keep an Unused Connection For",
	"remote.identity_file":         "Key File",

	"thresholds.capacity_warn":      "Capacity Warning At (%)",
	"thresholds.capacity_error":     "Capacity Full At (%)",
	"thresholds.fragmentation_warn": "Fragmentation Warning At (%)",
	"thresholds.scrub_overdue_days": "Scrub Overdue After (days)",
	"thresholds.checkpoint_age":     "Checkpoint Held Too Long After",
	"thresholds.btrfs_unallocated":  "Btrfs Unallocated Space per Device (GiB)",
	"expert":                        "Hide Advisory Warnings",

	"refresh.pools":            "Pools (seconds)",
	"refresh.datasets":         "Datasets and Volumes (seconds)",
	"refresh.btrfs":            "Btrfs Filesystems (seconds)",
	"refresh.btrfs_subvolumes": "Btrfs Subvolumes (seconds)",
	"refresh.arc":              "ARC, While Shown (seconds)",
	"refresh.arc_hidden":       "ARC, in the Background (seconds)",
	"refresh.dataset_detail":   "A Dataset's Detail (seconds)",
	"refresh.properties":       "A Pool's Properties (seconds)",
	"refresh.schedules":        "Scrub Timers and cron (seconds)",
	"refresh.events":           "Kernel Events, While Shown (seconds)",
	"refresh.events_hidden":    "Kernel Events, in the Background (seconds)",
	"refresh.tune":             "Tune Measurements (seconds)",
	"refresh.hosts":            "Other Hosts on the Dashboard (seconds)",

	"charts.arc_window": "ARC Graphs Span",
	"charts.io_window":  "I/O Rates Span",
	"charts.io_keep":    "I/O History Kept",

	"dashboard.columns":            "Columns (0 by width)",
	"dashboard.two_columns_from":   "Two Columns from Width",
	"dashboard.three_columns_from": "Three Columns from Width",

	"events.retention": "Events Kept",

	"limits.read_timeout":     "Read Timeout",
	"limits.list_timeout":     "Listing Timeout",
	"limits.history_timeout":  "Pool History Timeout",
	"limits.slow_read_factor": "Pause After a Slow Read (times its length)",
	"limits.history_entries":  "Pool History Entries Kept, Each Kind",
	"limits.diff_entries":     "Changes Shown by zfs diff",
	"limits.audit_entries":    "Audit Records Shown",

	"notifications.repeat":          "Repeat an Open Problem Every",
	"notifications.resolved":        "Say When a Problem Clears",
	"notifications.events":          "Kernel Events Sent By",
	"notifications.events_min":      "Kernel Events from Severity",
	"notifications.host":            "This System's Name in Messages",
	"notifications.heartbeat_url":   "Heartbeat URL",
	"notifications.attempt_timeout": "One Try at Sending May Take",
	"notifications.send_timeout":    "All Tries of a Message May Take",
	"notifications.retries":         "Tries Again After a Failure",
	"notifications.check_timeout":   "One Check May Take",
	"notifications.watch_interval":  "The Service Checks Pools Every",
	"notifications.watch_events":    "The Service Looks for Events Every",

	"schedules.check_every":    "Scheduled fstui Check Every",
	"schedules.cron_time":      "Cron Runs Scrubs and Trims At",
	"schedules.scrub_weekday":  "Weekly Scrub On",
	"schedules.scrub_monthday": "Monthly Scrub on Day",
	"schedules.trim_weekday":   "Weekly Trim On",
	"schedules.trim_monthday":  "Monthly Trim on Day",

	"tune.min_window":             "Measure at Least",
	"tune.min_written_mib":        "Written Before Judging Amplification (MiB)",
	"tune.min_requests":           "Requests Before Judging Record Size",
	"tune.min_moved_mib":          "Moved Before Judging Record Size (MiB)",
	"tune.min_lookups":            "ARC Lookups Before Judging Memory",
	"tune.min_operations":         "Device Operations Before Judging Limits",
	"tune.min_prefetch":           "Prefetched Blocks Before Judging Prefetch",
	"tune.compression_gib":        "Data Before Judging Compression (GiB)",
	"tune.walk_files":             "Files Read for Compression, at Most",
	"tune.walk_time":              "Time Reading Files, at Most",
	"tune.slow_txg":               "Transaction Group Slow After",
	"tune.small_ratio":            "Records Too Large At (times the request)",
	"tune.large_ratio":            "Requests Too Large At (times the record)",
	"tune.l2_headers_mib":         "L2ARC Headers Worth Judging (MiB)",
	"tune.amplification_fits":     "Amplification Fits up To (times the layout)",
	"tune.amplification_mismatch": "Amplification Mismatch From (times the layout)",
	"tune.ghost_share":            "Ghost Hits Pointing at More Memory (share)",
	"tune.prefetch_use":           "Prefetch Wasted Below (share used)",
	"tune.metadata_miss":          "Metadata Crowded Out From (share missed)",
	"tune.l2_share":               "L2ARC Not Worth It Below (share hit)",
	"tune.slow_device":            "Slow Device At (times the others)",
	"tune.queueing":               "Queueing in ZFS At (times disk wait)",
	"tune.poor_ratio":             "Poor Compression Below (ratio)",
	"tune.incompressible":         "Incompressible File Below (ratio)",
}

// Label is what the Config view calls a setting; its path when it has no
// label.
func (s Spec) Label() string {
	if l, ok := labels[s.Path]; ok {
		return l
	}
	return s.Path
}
