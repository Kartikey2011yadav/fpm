package main

import (
	"os"

	"github.com/Kartikey2011yadav/fpm/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}
