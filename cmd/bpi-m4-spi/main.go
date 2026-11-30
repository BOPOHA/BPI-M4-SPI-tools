// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"github.com/BOPOHA/BPI-M4-SPI-tools/internal/board"
	"os"
)

var version = "dev"

func main() { os.Exit(board.Run(os.Args[1:], os.Stdout, os.Stderr, version)) }
