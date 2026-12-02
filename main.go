package main

import (
	"context"
	"os"

	"docker-image-labeler/commands"

	"github.com/josegonzalez/cli-skeleton/command"
	"github.com/mitchellh/cli"
)

// The name of the cli tool
var AppName = "docker-image-labeler"

// Holds the version
var Version string

func main() {
	os.Exit(Run(os.Args[1:]))
}

// Executes the specified subcommand
func Run(args []string) int {
	return command.Main(context.Background(), AppName, Version, args, Commands,
		command.WithUi(func(u cli.Ui) cli.Ui {
			return command.HumanZerologUiWithFields(u, make(map[string]interface{}, 0))
		}),
	)
}

// Returns a list of implemented commands
func Commands(ctx context.Context, meta command.Meta) map[string]cli.CommandFactory {
	return map[string]cli.CommandFactory{
		"relabel": func() (cli.Command, error) {
			return &commands.RelabelCommand{Meta: meta}, nil
		},
		"version": func() (cli.Command, error) {
			return &command.VersionCommand{Meta: meta}, nil
		},
	}
}
