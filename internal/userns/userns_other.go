// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux

package userns

// userNS: only Linux has user namespaces, so every owner is mapped.
func userNS() namespace { return namespace{} }
