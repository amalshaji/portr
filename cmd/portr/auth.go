package main

import (
	"fmt"
	"os/exec"
	"runtime"

	config "github.com/amalshaji/portr/internal/clientconfig"
	"github.com/labstack/gommon/color"

	"github.com/urfave/cli/v2"
)

func authCmd() *cli.Command {
	return &cli.Command{
		Name:  "auth",
		Usage: "Setup portr cli auth",
		Subcommands: []*cli.Command{
			{
				Name:  "login",
				Usage: "Connect this computer by approving it in the browser",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:        "remote",
						Aliases:     []string{"r"},
						Usage:       "The remote server url",
						DefaultText: "the server in your config, or " + config.HostedServer,
					},
				},
				Action: func(c *cli.Context) error {
					remote := c.String("remote")
					if remote == "" {
						remote = config.LoginRemote()
					}
					team, err := config.BrowserLogin(c.Context, remote, func(address string) {
						fmt.Println("Opening your browser to sign in. If it does not open, go to:")
						fmt.Printf("\n  %s\n\n", address)
						fmt.Println("Waiting for you to approve. No browser on this computer? Use portr auth set instead.")
						_ = openBrowser(address)
					})
					if err != nil {
						return err
					}

					fmt.Println(color.Green("Signed in to " + team))
					fmt.Println("Next: portr http 3000")
					return nil
				},
			},
			{
				Name:  "set",
				Usage: "Set the cli auth token",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:     "token",
						Aliases:  []string{"t"},
						Usage:    "The auth token",
						Required: true,
					},
					&cli.StringFlag{
						Name:     "remote",
						Aliases:  []string{"r"},
						Usage:    "The remote server url",
						Required: true,
					},
				},
				Action: func(c *cli.Context) error {
					err := config.GetConfig(c.String("token"), c.String("remote"))
					if err != nil {
						return err
					}

					fmt.Println(color.Green("Cli auth success!"))
					return nil
				},
			},
		},
	}
}

func openBrowser(address string) error {
	command := exec.Command("xdg-open", address)
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", address)
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", address)
	}
	if err := command.Start(); err != nil {
		return err
	}
	go func() { _ = command.Wait() }()
	return nil
}
