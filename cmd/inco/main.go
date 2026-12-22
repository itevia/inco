package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/itevia/inco/internal"
	"github.com/urfave/cli/v3"
)

// Exit codes of `inco artifacts status` and `inco artifacts diff`, as diff and grep.
const (
	compareExitDifferent = 1
	compareExitError     = 2
)

func main() {
	cmd := &cli.Command{
		Commands: []*cli.Command{
			{
				Name:  "test",
				Usage: "use config to run tests",
				Action: func(context.Context, *cli.Command) error {
					return runTests()
				},
			},
			{
				Name:  "update-resources",
				Usage: "use config to send scripts to upload iflow scripts",
				Action: func(context.Context, *cli.Command) error {
					return runUploads()
				},
			},
			{
				Name:  "pull",
				Usage: "use config to download artifacts into packages/<package>/<id>/",
				Flags: selectionFlags("pull"),
				Action: func(_ context.Context, cmd *cli.Command) error {
					return runPull(readSelection(cmd))
				},
			},
			{
				Name:  "push",
				Usage: "use config to send packages/<package>/<id>/ to the iflow draft (active version)",
				Flags: selectionFlags("push"),
				Action: func(_ context.Context, cmd *cli.Command) error {
					return runPush(readSelection(cmd))
				},
			},
			{
				Name:  "e2e",
				Usage: "end-to-end test commands",
				Commands: []*cli.Command{
					{
						Name:  "deploy",
						Usage: "deploy the purpose: e2e iFlows and the mock copies (suite mock), then the live copies and the e2e_live originals (suite live), and update " + internal.E2EContractPath,
						Flags: []cli.Flag{
							&cli.StringFlag{
								Name:  "suite",
								Usage: "deploy only this suite: mock or live (default: both)",
							},
							&cli.DurationFlag{
								Name:  "timeout",
								Value: 5 * time.Minute,
								Usage: "maximum wait for each deployment to start",
							},
						},
						Action: func(_ context.Context, cmd *cli.Command) error {
							return runE2EDeploy(cmd.String("suite"), cmd.Duration("timeout"))
						},
					},
				},
			},
			{
				Name:  "packages",
				Usage: "integration packages of the tenant",
				Commands: []*cli.Command{
					{
						Name:  "list",
						Usage: "list the integration packages of the tenant",
						Flags: []cli.Flag{
							&cli.BoolFlag{
								Name:  "json",
								Usage: "print a JSON array instead of a table",
							},
						},
						Action: func(_ context.Context, cmd *cli.Command) error {
							return runPackagesList(cmd.Bool("json"))
						},
					},
				},
			},
			{
				Name:  "artifacts",
				Usage: "designtime artifacts of the tenant",
				Commands: []*cli.Command{
					{
						Name:  "list",
						Usage: "list the designtime artifacts of the tenant packages",
						Flags: []cli.Flag{
							&cli.StringSliceFlag{
								Name:  "packages",
								Usage: "list only these package IDs, repeatable or comma-separated (default: every package)",
							},
							&cli.StringSliceFlag{
								Name:  "type",
								Usage: "list only these types, repeatable or comma-separated: " + strings.Join(artifactTypeNames(), ", ") + " (default: every type)",
							},
							&cli.BoolFlag{
								Name:  "json",
								Usage: "print a JSON array instead of a table",
							},
						},
						Action: func(_ context.Context, cmd *cli.Command) error {
							return runArtifactsList(cmd.StringSlice("packages"), cmd.StringSlice("type"), cmd.Bool("json"))
						},
					},
					compareCommand("status", "list the files of an iFlow that differ from the tenant", runArtifactsStatus),
					compareCommand("diff", "show the lines of an iFlow that differ from the tenant: - tenant, + local", runArtifactsDiff),
				},
			},
		},
		Name:  "inco",
		Usage: "make groovy script manipulation easy",
		Action: func(context.Context, *cli.Command) error {
			fmt.Println("inco !!")
			return nil
		},
	}
	if err := cmd.Run(context.Background(), os.Args); err != nil {
		log.Fatal(err)
	}
}

// compareCommand is a subcommand of artifacts that compares the local content
// of an iFlow with the tenant. run reports whether both are identical.
func compareCommand(name, usage string, run func(id, path, version string) (bool, error)) *cli.Command {
	return &cli.Command{
		Name:      name,
		Usage:     usage + "; exits with 0 if identical, 1 if different, 2 on error",
		ArgsUsage: "<id>",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:  "path",
				Usage: "local folder of the iFlow (default: packages/<package>/<id>/ of the inco.yaml entry)",
			},
			&cli.StringFlag{
				Name:  "version",
				Usage: "tenant version to compare with: active or x.x.x (default: version of the inco.yaml entry, otherwise active)",
			},
		},
		OnUsageError: func(_ context.Context, _ *cli.Command, err error, _ bool) error {
			return cli.Exit(err, compareExitError)
		},
		Action: func(_ context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() != 1 {
				return cli.Exit("inco artifacts "+name+" takes exactly one artifact ID", compareExitError)
			}
			identical, err := run(cmd.Args().First(), cmd.String("path"), cmd.String("version"))
			if err != nil {
				return cli.Exit(err, compareExitError)
			}
			if !identical {
				return cli.Exit("", compareExitDifferent)
			}
			return nil
		},
	}
}

// selectionFlags are the --artifacts and --packages flags of pull and push.
func selectionFlags(verb string) []cli.Flag {
	return []cli.Flag{
		&cli.StringSliceFlag{
			Name:  "artifacts",
			Usage: "only " + verb + " these artifact IDs of " + configPath + " that differ from the tenant, repeatable or comma-separated",
		},
		&cli.StringSliceFlag{
			Name:  "packages",
			Usage: "only " + verb + " the artifacts of " + configPath + " in these package IDs that differ from the tenant, repeatable or comma-separated",
		},
	}
}

func readSelection(cmd *cli.Command) artifactSelection {
	return artifactSelection{
		artifactsSet: cmd.IsSet("artifacts"),
		artifacts:    cmd.StringSlice("artifacts"),
		packagesSet:  cmd.IsSet("packages"),
		packages:     cmd.StringSlice("packages"),
	}
}
