package main

import (
	"fmt"
	"os"

	"media-backup/internal/bootstrap"
)

func main() {
	if err := bootstrap.Run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "media-backup:", err)
		os.Exit(1)
	}
}
