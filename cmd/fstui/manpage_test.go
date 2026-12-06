// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every option fstui, fstui check and fstui watch print in their help is
// in the manual page, docs/fstui.1.
func TestManPageListsEveryOption(t *testing.T) {
	page, err := os.ReadFile("../../docs/fstui.1")
	if err != nil {
		t.Fatal(err)
	}
	man := strings.ReplaceAll(string(page), `\-`, "-")
	option := regexp.MustCompile(`--[a-z][a-z-]*`)
	for _, args := range [][]string{{"--help"}, {"check", "--help"}, {"watch", "--help"}} {
		var out bytes.Buffer
		run(args, &out, &out)
		for _, o := range option.FindAllString(out.String(), -1) {
			if !strings.Contains(man, o) {
				t.Errorf("fstui %s shows %s, which docs/fstui.1 lacks", strings.Join(args[:len(args)-1], " "), o)
			}
		}
	}
}
