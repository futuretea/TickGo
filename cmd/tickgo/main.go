package main

import (
	"context"
	"os"

	"github.com/futuretea/tickgo/internal/client/cli"
)

func main() {
	os.Exit(cli.Run(context.Background(), os.Args[1:], cli.DefaultEnv()))
}
