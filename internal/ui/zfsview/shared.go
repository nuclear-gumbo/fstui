// SPDX-License-Identifier: GPL-3.0-or-later

package zfsview

import (
	"charm.land/bubbles/v2/key"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/ui/view"
)

// The views' poller and list cursor are shared with other backends'.
type (
	poller[T any] = view.Poller[T]
	listCursor    = view.Cursor
)

func listKeys() []key.Binding { return view.ListKeys() }

func errText(err error) termtext.Text { return view.ErrText(err) }
