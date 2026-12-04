from: 2026-12-04-coop-commander-skill

Test the commander CLI wiring that unit tests skip: realFleetLaunchOptions (cmd/coop/workfleet.go) is untested and TestCLILauncherIgnoresXDG cannot fail since cliLauncher never reads env; TestToolsPrepareResolvesRepo checks arity only, not repo resolution
