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
	cli.VersionPrinter = func(*cli.Command) { fmt.Println(versionLine()) }
	cmd := &cli.Command{
		Version: versionLine(),
		Commands: []*cli.Command{
			{
				Name:  "init",
				Usage: "create " + configPath + " in the current folder, empty or with the iFlows of tenant packages at version active",
				Flags: []cli.Flag{
					&cli.StringSliceFlag{
						Name:  "packages",
						Usage: "declare the iFlows of these package IDs, repeatable or comma-separated (reads the tenant of the selected profile, or with the CPI_* variables)",
					},
				},
				Action: func(_ context.Context, cmd *cli.Command) error {
					if cmd.Args().Present() {
						return fmt.Errorf("inco init takes no argument: it creates %s in the current folder", configPath)
					}
					return runInit(cmd.IsSet("packages"), cmd.StringSlice("packages"))
				},
			},
			{
				Name:  "pull",
				Usage: "use config to download artifacts into packages/<package>/<id>/",
				Flags: syncSelectionFlags("pull"),
				Action: func(_ context.Context, cmd *cli.Command) error {
					return runPull(readSelection(cmd))
				},
			},
			{
				Name:  "push",
				Usage: "use config to send packages/<package>/<id>/ to the iflow draft (active version)",
				Flags: syncSelectionFlags("push"),

				Action: func(_ context.Context, cmd *cli.Command) error {
					return runPush(readSelection(cmd))
				},
			},
			{
				Name:      "promote",
				Usage:     "promote iFlows from the tenant of one profile to the tenant of another, keeping the configured parameters of the target and backing up what is replaced",
				ArgsUsage: "[iFlow ID...]",
				Description: "Promotes the iFlows given as IDs, or with no ID the iFlows of " + configPath + " (narrowed by --artifacts and --packages).\n" +
					"On the source, an iFlow must run its current version, with no change saved after its deployment; --version allows an undeployed iFlow.\n" +
					"On the target, an iFlow already at the promoted content is skipped, one changed by hand is refused unless --force is given,\n" +
					"and a missing one is created, with its package, but never deployed. The replaced content is kept in ~/.inco/backups.\n" +
					"Only iFlows are promoted: the script collections and value mappings they use must already be on the target.",
				Flags: append(selectionFlags(
					"with no ID, only promote these artifact IDs of "+configPath+", repeatable or comma-separated",
					"with no ID, only promote the artifacts of "+configPath+" in these package IDs, repeatable or comma-separated",
				),
					&cli.StringFlag{Name: "from", Required: true, Usage: "profile of the source tenant"},
					&cli.StringFlag{Name: "to", Required: true, Usage: "profile of the target tenant"},
					&cli.StringFlag{Name: "version", Usage: "promote the current version of a single iFlow only if it is x.y.z, even if it is not deployed"},
					&cli.StringFlag{Name: "as", Usage: "promote a single iFlow under this ID on the target; the only way to promote within one tenant"},
					&cli.StringFlag{Name: "as-package", Usage: "with --as, create the iFlow in this package ID (letters, digits and _) instead of the package of the source"},
					&cli.BoolFlag{Name: "deploy", Usage: "deploy each promoted iFlow and wait until it is started or in error (never a created one)"},
					&cli.BoolFlag{Name: "force", Usage: "replace an iFlow changed by hand on the target (it is still backed up)"},
					&cli.StringFlag{Name: "backup-dir", Usage: "keep the backups in this folder instead of ~/.inco/backups"},
					&cli.DurationFlag{Name: "timeout", Value: 5 * time.Minute, Usage: "with --deploy, maximum wait for each deployment"},
				),
				Action: func(_ context.Context, cmd *cli.Command) error {
					return runPromote(promoteRequest{
						ids: cmd.Args().Slice(), selection: readSelection(cmd),
						from: cmd.String("from"), to: cmd.String("to"), version: cmd.String("version"),
						as: cmd.String("as"), asPackage: cmd.String("as-package"), asPackageSet: cmd.IsSet("as-package"),
						deploy: cmd.Bool("deploy"), force: cmd.Bool("force"), backupDir: cmd.String("backup-dir"),
						timeout: cmd.Duration("timeout"),
					})
				},
			},
			projectCompareCommand("status",
				"compare every artifact of "+configPath+" with the tenant at its version; exits with 0 if all identical, 1 if one differs or is missing locally, 2 on error",
				"compare", runStatus),
			projectCompareCommand("diff",
				"show the lines of every artifact of "+configPath+" that differ from the tenant at its version: - tenant, + local; exits with 0 if all identical, 1 if one differs or is missing locally, 2 on error",
				"diff", runDiff),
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
				Name:  "profile",
				Usage: "manage the connection profiles kept in ~/.inco (or $" + internal.EnvIncoHome + "); none of these commands contacts a tenant",
				Commands: []*cli.Command{
					{
						Name:      "add",
						Usage:     "add a profile; the client secret is asked without echo, or read from stdin with --client-secret-stdin",
						ArgsUsage: "<name>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "token-url", Usage: "OAuth token URL of the tenant API client", Required: true},
							&cli.StringFlag{Name: "api-url", Usage: "API URL of the tenant", Required: true},
							&cli.StringFlag{Name: "client-id", Usage: "client ID of the tenant API client", Required: true},
							&cli.BoolFlag{Name: "client-secret-stdin", Usage: "read the client secret from stdin, up to the first line break"},
							&cli.BoolFlag{Name: "force", Usage: "replace the profile if it exists"},
						},
						Action: func(_ context.Context, cmd *cli.Command) error {
							if cmd.Args().Len() != 1 {
								return fmt.Errorf("inco profile add takes exactly one profile name")
							}
							return runProfileAdd(cmd.Args().First(), internal.ProfileURLs{TokenURL: cmd.String("token-url"), APIURL: cmd.String("api-url")},
								cmd.String("client-id"), cmd.Bool("client-secret-stdin"), cmd.Bool("force"))
						},
					},
					{
						Name:  "list",
						Usage: "list the profiles, the active one marked with *",
						Action: func(_ context.Context, cmd *cli.Command) error {
							if cmd.Args().Present() {
								return fmt.Errorf("inco profile list takes no argument")
							}
							return runProfileList()
						},
					},
					{
						Name:      "use",
						Usage:     "make a profile active for every command",
						ArgsUsage: "<name>",
						Action: func(_ context.Context, cmd *cli.Command) error {
							if cmd.Args().Len() != 1 {
								return fmt.Errorf("inco profile use takes exactly one profile name")
							}
							return runProfileUse(cmd.Args().First())
						},
					},
					{
						Name:  "current",
						Usage: "show the profile the commands use, and where this choice comes from",
						Action: func(_ context.Context, cmd *cli.Command) error {
							if cmd.Args().Present() {
								return fmt.Errorf("inco profile current takes no argument")
							}
							return runProfileCurrent()
						},
					},
					{
						Name:      "remove",
						Usage:     "remove a profile and its credentials",
						ArgsUsage: "<name>",
						Action: func(_ context.Context, cmd *cli.Command) error {
							if cmd.Args().Len() != 1 {
								return fmt.Errorf("inco profile remove takes exactly one profile name")
							}
							return runProfileRemove(cmd.Args().First())
						},
					},
				},
			},
			{
				Name:  "config",
				Usage: "commands on " + configPath,
				Commands: []*cli.Command{
					{
						Name:  "validate",
						Usage: "check " + configPath + " offline: YAML syntax, unknown keys, value types and the rules of inco; exits with 0 if valid, 1 if invalid, 2 if it cannot be checked",
						OnUsageError: func(_ context.Context, _ *cli.Command, err error, _ bool) error {
							return cli.Exit(err, compareExitError)
						},
						Action: func(_ context.Context, cmd *cli.Command) error {
							if cmd.Args().Present() {
								return cli.Exit("inco config validate takes no argument: it checks "+configPath+" in the current folder", compareExitError)
							}
							exit, err := runConfigValidate()
							if err != nil {
								return cli.Exit(err, compareExitError)
							}
							if exit != 0 {
								return cli.Exit("", exit)
							}
							return nil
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
					{
						Name:      "inspect",
						Usage:     "show the designtime information of an iFlow on the tenant: version, package, authors and dates, externalized parameters",
						ArgsUsage: "<id>",
						Flags: []cli.Flag{
							&cli.StringFlag{
								Name:  "version",
								Usage: "tenant version to inspect: active or x.x.x (default: version of the inco.yaml entry, otherwise active)",
							},
							&cli.BoolFlag{
								Name:  "resources",
								Usage: "also list the resources of the iFlow (one more request to the tenant)",
							},
							&cli.BoolFlag{
								Name:  "json",
								Usage: "print a JSON object instead of text",
							},
						},
						Action: func(_ context.Context, cmd *cli.Command) error {
							if cmd.Args().Len() != 1 {
								return fmt.Errorf("inco artifacts inspect takes exactly one artifact ID")
							}
							return runArtifactsInspect(cmd.Args().First(), cmd.String("version"), cmd.Bool("resources"), cmd.Bool("json"))
						},
					},
					{
						Name:      "revert",
						Usage:     "restore a backup of an iFlow made by inco promote or inco artifacts revert, on the tenant of the selected profile",
						ArgsUsage: "<iFlow ID>",
						Description: "Restores the most recent backup of the iFlow for the selected profile, or the one dated --backup (see --list).\n" +
							"It shows what it replaces and asks for confirmation; --yes skips the question, and without a terminal --yes is required.\n" +
							"The current content is backed up first, the configured parameters of the tenant are kept, and the tenant shows\n" +
							"the version of the backup. A second revert without --backup undoes the first one.\n" +
							"inco promote then refuses, without --force, to promote again the content that the revert replaced.",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "backup", Usage: "restore the backup with this date, as shown by --list (default: the most recent)"},
							&cli.BoolFlag{Name: "list", Usage: "list the backups of the iFlow for the profile, without calling the tenant"},
							&cli.BoolFlag{Name: "deploy", Usage: "deploy the iFlow after the restore and wait until it is started or in error"},
							&cli.BoolFlag{Name: "yes", Aliases: []string{"y"}, Usage: "restore without asking for confirmation"},
							&cli.StringFlag{Name: "backup-dir", Usage: "read and keep the backups in this folder instead of ~/.inco/backups"},
							&cli.DurationFlag{Name: "timeout", Value: 5 * time.Minute, Usage: "with --deploy, maximum wait for the deployment"},
						},
						Action: func(_ context.Context, cmd *cli.Command) error {
							if cmd.Args().Len() != 1 {
								return fmt.Errorf("inco artifacts revert takes exactly one iFlow ID")
							}
							return runArtifactsRevert(revertRequest{
								id: cmd.Args().First(), backup: cmd.String("backup"), list: cmd.Bool("list"),
								deploy: cmd.Bool("deploy"), yes: cmd.Bool("yes"), backupDir: cmd.String("backup-dir"),
								timeout: cmd.Duration("timeout"),
							})
						},
					},
					{
						Name:      "runtime",
						Usage:     "show the runtime state of a deployed artifact: status, deployed version, error, entry points, and for an iFlow whether its draft changed since",
						ArgsUsage: "<id>",
						Flags: []cli.Flag{
							&cli.BoolFlag{
								Name:  "json",
								Usage: "print a JSON object instead of text",
							},
						},
						Action: func(_ context.Context, cmd *cli.Command) error {
							if cmd.Args().Len() != 1 {
								return fmt.Errorf("inco artifacts runtime takes exactly one artifact ID")
							}
							return runArtifactsRuntime(cmd.Args().First(), cmd.Bool("json"))
						},
					},
				},
			},
			{
				Name:  "version",
				Usage: "print the version, commit and platform of this inco binary",
				Action: func(context.Context, *cli.Command) error {
					fmt.Println(versionLine())
					return nil
				},
			},
		},
		Name:  "inco",
		Usage: "pull, push, compare and deploy the SAP Integration Suite artifacts declared in " + configPath,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:  "profile",
				Usage: "connection profile to use, before " + internal.EnvIncoProfile + " and the active profile (see inco profile)",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Args().Present() {
				return fmt.Errorf("unknown command %q, see inco --help", cmd.Args().First())
			}
			return cli.ShowRootCommandHelp(cmd)
		},
	}
	captureProfileFlag(cmd)
	if err := cmd.Run(context.Background(), os.Args); err != nil {
		log.Fatal(err)
	}
}

// captureProfileFlag makes every command record the --profile flag before its
// action. --profile is a flag of the root command, accepted before or after the
// subcommand; reading it in the command that runs sees both places.
func captureProfileFlag(cmd *cli.Command) {
	before := cmd.Before
	cmd.Before = func(ctx context.Context, c *cli.Command) (context.Context, error) {
		profileFlag = c.String("profile")
		if before != nil {
			return before(ctx, c)
		}
		return ctx, nil
	}
	for _, sub := range cmd.Commands {
		captureProfileFlag(sub)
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

// syncSelectionFlags are the --artifacts and --packages flags of pull and push.
func syncSelectionFlags(verb string) []cli.Flag {
	return selectionFlags(
		"only "+verb+" these artifact IDs of "+configPath+" that differ from the tenant, repeatable or comma-separated",
		"only "+verb+" the artifacts of "+configPath+" in these package IDs that differ from the tenant, repeatable or comma-separated",
	)
}

// selectionFlags are the --artifacts and --packages flags read by readSelection.
func selectionFlags(artifactsUsage, packagesUsage string) []cli.Flag {
	return []cli.Flag{
		&cli.StringSliceFlag{Name: "artifacts", Usage: artifactsUsage},
		&cli.StringSliceFlag{Name: "packages", Usage: packagesUsage},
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

// projectCompareCommand is a top-level command that compares the artifacts of
// the manifest with the tenant. run returns the exit status of the comparison.
func projectCompareCommand(name, usage, verb string, run func(artifactSelection) (int, error)) *cli.Command {
	return &cli.Command{
		Name:  name,
		Usage: usage,
		Flags: selectionFlags(
			"only "+verb+" these artifact IDs of "+configPath+", repeatable or comma-separated",
			"only "+verb+" the artifacts of "+configPath+" in these package IDs, repeatable or comma-separated",
		),
		OnUsageError: func(_ context.Context, _ *cli.Command, err error, _ bool) error {
			return cli.Exit(err, compareExitError)
		},
		Action: func(_ context.Context, cmd *cli.Command) error {
			exit, err := run(readSelection(cmd))
			if err != nil {
				return cli.Exit(err, compareExitError)
			}
			if exit != 0 {
				return cli.Exit("", exit)
			}
			return nil
		},
	}
}
