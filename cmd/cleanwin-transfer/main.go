//go:build windows

package main

import (
	"cleanwin/internal/ui"
)

func main() {
	_ = ui.RunTransferWindow()
}
