package commands

import (
	"miren.dev/mflags"
)

func RegisterAll(d *mflags.Dispatcher) {
	// Core commands
	d.Dispatch("version", Infer("version", "Print the version", Version,
		WithGroup(GroupClient),
		WithExample(mflags.Example{
			Name: "Print version",
			Body: "miren version",
		}),
		WithExample(mflags.Example{
			Name: "JSON output",
			Body: "miren version --format json",
		}),
		WithExample(mflags.Example{
			Name: "Compare with the cluster's server",
			Body: "miren version --server",
		}),
	))
	d.Dispatch("cloud", Section("cloud", "Miren Cloud authentication", "", WithSectionGroup(GroupClient)))
	login := Infer("cloud login", "Authenticate with miren.cloud", Login,
		WithLocalOnly(),
		WithExample(mflags.Example{Name: "Login", Body: "miren cloud login"}),
		WithExample(mflags.Example{Name: "Login to a specific cloud instance", Body: "miren cloud login --url https://cloud.example.com"}),
		WithExample(mflags.Example{Name: "From a script or agent: print the URL, then finish once approved", Body: "miren login --json\nmiren login --wait 50s --json"}),
	)
	d.Dispatch("cloud login", login)
	d.Dispatch("login", login.Alias("login", WithGroup(GroupClient)))
	logout := Infer("cloud logout", "Remove local authentication credentials", Logout,
		WithLocalOnly(),
		WithExample(mflags.Example{Name: "Logout", Body: "miren cloud logout"}),
	)
	d.Dispatch("cloud logout", logout)
	d.Dispatch("logout", logout.Alias("logout", WithGroup(GroupClient)))
	whoami := Infer("cloud whoami", "Display information about the current authenticated user", Whoami,
		WithExample(mflags.Example{Name: "Show current user", Body: "miren cloud whoami"}),
		WithExample(mflags.Example{Name: "JSON output", Body: "miren cloud whoami --json"}),
	)
	d.Dispatch("cloud whoami", whoami)
	d.Dispatch("whoami", whoami.Alias("whoami", WithGroup(GroupClient)))
	d.Dispatch("detective", Infer("detective", "Debug with Workbench and read-only local source tools", Detective,
		WithGroup(GroupClient),
		WithDescription(workbenchDescription),
		WithExample(mflags.Example{Name: "Interactive chat", Body: "miren detective -C production"}),
		WithExample(mflags.Example{Name: "Ask about the cluster without local source", Body: `miren detective -C production --no-local-tools "Is the cluster healthy?"`}),
		WithExample(mflags.Example{Name: "Inspect an app's source", Body: `miren detective -C production -a myapp -d ./myapp "Why does startup fail?"`}),
	))

	// Doctor commands
	d.Dispatch("doctor", Infer("doctor", "Diagnose miren environment and connectivity", Doctor,
		WithGroup(GroupClient),
		WithExample(mflags.Example{
			Name: "Run all diagnostics",
			Body: "miren doctor",
		}),
	))

	// App lifecycle commands
	initApp := Infer("app init", "Initialize a new application", Init,
		WithExample(mflags.Example{Name: "Initialize in current directory", Body: "miren app init"}),
		WithExample(mflags.Example{Name: "Initialize with a specific name", Body: "miren app init --name myapp"}),
	)
	d.Dispatch("app init", initApp)
	d.Dispatch("init", initApp.Alias("init", WithGroup(GroupGettingStarted)))
	d.Dispatch("deployment", Section("deployment", "Manage deployments", "", WithSectionGroup(GroupGettingStarted)))
	deploy := Infer("deployment create", "Deploy an application", Deploy,
		WithDescription(deployDescription),
		WithExample(mflags.Example{Name: "Basic", Body: "miren deployment create"}),
		WithExample(mflags.Example{
			Name: "Analyze",
			Body: `Before deploying, the system can tell you how it's going
to treat your application by running:

miren deployment create --analyze
`,
		}),
		WithExample(mflags.Example{Name: "Set environment variables during deploy", Body: "miren deployment create -e DATABASE_URL=postgres://localhost/mydb"}),
		WithExample(mflags.Example{Name: "Deploy an existing version", Body: "miren deployment create --version v3"}),
		WithExample(mflags.Example{
			Name: "Deploy from a script or CI",
			Body: `Progress goes to stderr; stdout carries one JSON document
with the status, version, and URLs:

miren deployment create --format json | jq -r .app_version
`,
		}),
		WithExample(mflags.Example{
			Name: "Follow a deploy as a stream of events",
			Body: `One JSON object per line on stdout, nothing on stderr:

miren deployment create --format jsonl | jq -c 'select(.event == "build_step")'
`,
		}),
	)
	d.Dispatch("deployment create", deploy)
	d.Dispatch("deploy", deploy.Alias("deploy", WithGroup(GroupGettingStarted)))
	deployCancel := Infer("deployment cancel", "Cancel an in-progress deployment", DeployCancel,
		WithExample(mflags.Example{Name: "Cancel a specific deployment", Body: "miren deployment cancel dep_abc123"}),
	)
	d.Dispatch("deployment cancel", deployCancel)
	d.Dispatch("deploy cancel", deployCancel.DeprecatedAlias("deploy cancel"))
	d.Dispatch("target", Section("target", "Manage deployment targets", "", WithSectionGroup(GroupConfiguring)))
	targetList := Infer("target list", "List deployment targets", DeployTargetList, WithLocalOnly())
	d.Dispatch("target list", targetList)
	d.Dispatch("deploy target", targetList.DeprecatedAlias("deploy target"))
	d.Dispatch("deploy target list", targetList.DeprecatedAlias("deploy target list"))
	targetAdd := Infer("target add", "Add a deployment target", DeployTargetAdd,
		WithLocalOnly(),
		WithExample(mflags.Example{Name: "Select a configured cluster interactively", Body: "miren target add staging"}),
		WithExample(mflags.Example{Name: "Add a target non-interactively", Body: "miren target add prod my-prod-cluster"}),
		WithExample(mflags.Example{Name: "Add the default target", Body: "miren target add staging my-staging-cluster --default"}),
	)
	d.Dispatch("target add", targetAdd)
	d.Dispatch("deploy target add", targetAdd.DeprecatedAlias("deploy target add"))
	targetRemove := Infer("target remove", "Remove a deployment target", DeployTargetRemove,
		WithLocalOnly(),
		WithExample(mflags.Example{Name: "Remove a target", Body: "miren target remove staging"}),
	)
	d.Dispatch("target remove", targetRemove)
	d.Dispatch("deploy target remove", targetRemove.DeprecatedAlias("deploy target remove"))
	d.Dispatch("deploy target set-default", Infer("deploy target set-default", "Set the default deployment target", DeployTargetSetDefault,
		WithLocalOnly(),
		WithExample(mflags.Example{Name: "Make production the default", Body: "miren deploy target set-default prod"}),
	))
	rollback := Infer("app rollback", "Roll back to a previous version", Rollback,
		WithDescription(rollbackDescription),
		WithExample(mflags.Example{Name: "Rollback the app in the current directory", Body: "miren app rollback"}),
		WithExample(mflags.Example{Name: "Rollback a specific app", Body: "miren app rollback -a myapp"}),
	)
	d.Dispatch("app rollback", rollback)
	d.Dispatch("rollback", rollback.Alias("rollback", WithGroup(GroupGettingStarted)))
	d.Dispatch("logs", Infer("logs", "View logs (defaults to app logs)", LogsApp,
		WithGroup(GroupMonitoring),
		WithDescription(logsDescription),
		WithExample(mflags.Example{
			Name: "View logs for the current app",
			Body: "miren logs",
		}),
		WithExample(mflags.Example{
			Name: "Follow logs in real time",
			Body: "miren logs -f",
		}),
		WithExample(mflags.Example{
			Name: "Show logs from the last 5 minutes, filtered for errors",
			Body: "miren logs --last 5m -g error",
		}),
	))
	d.Dispatch("logs app", Infer("logs app", "View application logs", LogsApp,
		WithDescription(logsDescription),
		WithExample(mflags.Example{
			Name: "View logs for the current app",
			Body: "miren logs app",
		}),
		WithExample(mflags.Example{
			Name: "Follow logs for a specific app",
			Body: "miren logs app -a myapp -f",
		}),
		WithExample(mflags.Example{
			Name: "Filter logs by service",
			Body: "miren logs app --service web -f",
		}),
	))
	d.Dispatch("logs sandbox", Infer("logs sandbox", "View sandbox logs", LogsSandbox,
		WithExample(mflags.Example{
			Name: "View logs for a sandbox",
			Body: "miren logs sandbox sb_abc123",
		}),
		WithExample(mflags.Example{
			Name: "Follow sandbox logs",
			Body: "miren logs sandbox sb_abc123 -f",
		}),
	))
	d.Dispatch("logs build", Infer("logs build", "View build logs", LogsBuild,
		WithExample(mflags.Example{
			Name: "View build logs for a version",
			Body: "miren logs build v3",
		}),
		WithExample(mflags.Example{
			Name: "View build logs for a specific app",
			Body: "miren logs build v3 -a myapp",
		}),
	))
	d.Dispatch("logs system", Infer("logs system", "View system logs", LogsSystem,
		WithExample(mflags.Example{
			Name: "View all system logs",
			Body: "miren logs system",
		}),
		WithExample(mflags.Example{
			Name: "View logs for a specific component",
			Body: "miren logs system etcd",
		}),
		WithExample(mflags.Example{
			Name: "Follow system logs",
			Body: "miren logs system -f",
		}),
	))
	d.Dispatch("logs run", Infer("logs run", "View logs for a task run", LogsRun,
		WithGroup(GroupMonitoring),
		WithExample(mflags.Example{
			Name: "View a run's output",
			Body: "miren logs run run/myapp-migrate-4kq2np",
		}),
		WithExample(mflags.Example{
			Name: "Follow a running task",
			Body: "miren logs run run/myapp-reindex-8xh1dc -f",
		}),
	))

	// App management commands
	d.Dispatch("app", Infer("app", "Get information about an application", App,
		WithGroup(GroupMonitoring),
		WithExample(mflags.Example{
			Name: "Show app info for the current directory",
			Body: "miren app",
		}),
		WithExample(mflags.Example{
			Name: "Show info for a specific app",
			Body: "miren app -a myapp",
		}),
		WithExample(mflags.Example{
			Name: "Watch app stats in real time",
			Body: "miren app --watch",
		}),
	))
	appList := Infer("app list", "List all applications", AppList,
		WithExample(mflags.Example{
			Name: "List all apps",
			Body: "miren app list",
		}),
		WithExample(mflags.Example{
			Name: "List apps as JSON",
			Body: "miren app list --format json",
		}),
	)
	d.Dispatch("app list", appList)
	d.Dispatch("apps", appList.DeprecatedAlias("apps", WithGroup(GroupMonitoring)))
	d.Dispatch("app status", Infer("app status", "Show current status of an application", AppStatus,
		WithExample(mflags.Example{
			Name: "Show status for the current app",
			Body: "miren app status",
		}),
		WithExample(mflags.Example{
			Name: "Show status for a specific app",
			Body: "miren app status -a myapp",
		}),
	))
	d.Dispatch("app watch", Infer("app watch", "Watch application health and resource usage", AppWatch))
	d.Dispatch("app top", Infer("app top", "Show resource usage for an application", AppTop, WithDescription(topDescription)))
	d.Dispatch("app pool-size", Infer("app pool-size", "Show or set a service's active sandbox pool size", AppPoolSize,
		WithDescription("Changes the active pool's desired size without rebuilding or deploying. For autoscaled services this is temporary: the autoscaler may change it again. Set fixed concurrency in app.toml and deploy for a persistent size."),
		WithExample(mflags.Example{Name: "Keep three web instances ready", Body: "miren app pool-size 3"}),
	))
	d.Dispatch("app history", Infer("app history", "Show deployment history for an application", AppHistory,
		WithExample(mflags.Example{
			Name: "Show deployment history",
			Body: "miren app history",
		}),
		WithExample(mflags.Example{
			Name: "Show detailed history with git info",
			Body: "miren app history --detailed",
		}),
	))
	d.Dispatch("app versions", Infer("app versions", "Deprecated: use 'miren app history --versions'", AppVersions,
		WithDeprecated("app history --versions"),
		WithExample(mflags.Example{
			Name: "List all versions",
			Body: "miren app versions",
		}),
		WithExample(mflags.Example{
			Name: "List only ephemeral versions",
			Body: "miren app versions --ephemeral",
		}),
	))
	d.Dispatch("app restart", Infer("app restart", "Restart an application", AppRestart,
		WithDescription(appRestartDescription),
		WithExample(mflags.Example{
			Name: "Restart the current app",
			Body: "miren app restart",
		}),
		WithExample(mflags.Example{
			Name: "Restart a specific service",
			Body: "miren app restart -s web",
		}),
	))
	d.Dispatch("app disable", Infer("app disable", "Hold every service of an app at zero instances", AppDisable,
		WithDescription(appDisableDescription),
		WithExample(mflags.Example{
			Name: "Disable an app",
			Body: "miren app disable -a myapp --reason \"Moved to the new cluster\"",
		}),
	))
	d.Dispatch("app enable", Infer("app enable", "Start a disabled app again", AppEnable,
		WithDescription(appEnableDescription),
		WithExample(mflags.Example{
			Name: "Enable an app",
			Body: "miren app enable -a myapp",
		}),
	))
	d.Dispatch("app set-workload-role", Infer("app set-workload-role", "Set the API role for an app's sandbox identity tokens", AppSetWorkloadRole,
		WithExample(mflags.Example{
			Name: "Let an app's workloads read and deploy their own app",
			Body: "miren app set-workload-role -a myapp app-deployer",
		}),
		WithExample(mflags.Example{
			Name: "Grant a cluster-wide read role (operator only)",
			Body: "miren app set-workload-role -a tooling cluster-readonly",
		}),
	))
	d.Dispatch("app delete", Infer("app delete", "Delete an application and all its resources", AppDelete,
		WithExample(mflags.Example{
			Name: "Delete an app (with confirmation prompt)",
			Body: "miren app delete -a myapp",
		}),
		WithExample(mflags.Example{
			Name: "Delete without confirmation",
			Body: "miren app delete -a myapp --yes",
		}),
	))
	d.Dispatch("app run", Infer("app run", "Open interactive shell in a new sandbox", AppRun,
		WithDescription(appRunDescription),
		WithExample(mflags.Example{
			Name: "Open a shell in your app's environment",
			Body: "miren app run",
		}),
		WithExample(mflags.Example{
			Name: "Run a specific command",
			Body: "miren app run -- bin/rails console",
		}),
		WithExample(mflags.Example{
			Name: "Run database migrations",
			Body: "miren app run -- bin/rails db:migrate",
		}),
		WithExample(mflags.Example{
			Name: "Run a declared task",
			Body: "miren app run --task reindex",
		}),
		WithExample(mflags.Example{
			Name: "Start a task without holding a terminal",
			Body: "miren app run --task reindex --detach",
		}),
	))
	d.Dispatch("run", Section("run", "Manage application task runs", "", WithSectionGroup(GroupMonitoring)))
	runList := Infer("run list", "List recent task runs", AppRuns,
		WithExample(mflags.Example{Name: "Show recent runs", Body: "miren run list"}),
		WithExample(mflags.Example{Name: "Show runs of one task as JSON", Body: "miren run list --task migrate --format json"}),
	)
	d.Dispatch("run list", runList)
	d.Dispatch("app runs", runList.DeprecatedAlias("app runs", WithGroup(GroupMonitoring)))
	runCancel := Infer("run cancel", "End a run early", AppRunsCancel,
		WithExample(mflags.Example{Name: "Cancel a run", Body: "miren run cancel run/myapp-reindex-4kq2np"}),
	)
	d.Dispatch("run cancel", runCancel)
	d.Dispatch("app runs cancel", runCancel.DeprecatedAlias("app runs cancel"))
	runAttach := Infer("run attach", "Attach to a running task", AppAttach,
		WithDescription(appAttachDescription),
		WithExample(mflags.Example{Name: "Rejoin a run's terminal", Body: "miren run attach run/myapp-session-4kq2np"}),
	)
	d.Dispatch("run attach", runAttach)
	d.Dispatch("app attach", runAttach.DeprecatedAlias("app attach"))

	// Sandbox commands
	d.Dispatch("sandbox", Section("sandbox", "Sandbox management commands", "", WithSectionDescription(sandboxSectionDescription), WithSectionGroup(GroupMonitoring)))
	top := Infer("sandbox top", "Show cluster-wide resource usage", Top,
		WithDescription(topDescription),
		WithExample(mflags.Example{Name: "What is using the cluster's CPU", Body: "miren sandbox top"}),
		WithExample(mflags.Example{Name: "Which host is hot, and whether an app is to blame", Body: "miren sandbox top --nodes"}),
		WithExample(mflags.Example{Name: "Per-app totals, including each app's dedicated addons", Body: "miren sandbox top --apps"}),
		WithExample(mflags.Example{Name: "One app's usage", Body: "miren sandbox top --apps --app myapp"}),
		WithExample(mflags.Example{Name: "Narrow to one runner", Body: "miren sandbox top --runner miren-garden-runner-1"}),
		WithExample(mflags.Example{Name: "Find a spike that has already passed", Body: "miren sandbox top --since 1h --aggregate max"}),
		WithExample(mflags.Example{Name: "Watch continuously", Body: "miren sandbox top --watch"}),
		WithExample(mflags.Example{Name: "Machine-readable output", Body: "miren sandbox top --format json"}),
	)
	d.Dispatch("sandbox top", top)
	d.Dispatch("top", top.Alias("top", WithGroup(GroupMonitoring)))
	d.Dispatch("sandbox list", Infer("sandbox list", "List sandboxes (excludes dead by default)", SandboxList,
		WithDescription(sandboxListDescription),
		WithExample(mflags.Example{
			Name: "List running sandboxes",
			Body: "miren sandbox list",
		}),
		WithExample(mflags.Example{
			Name: "Include dead sandboxes",
			Body: "miren sandbox list --all",
		}),
		WithExample(mflags.Example{
			Name: "Show only one app's sandboxes",
			Body: "miren sandbox list --app myapp",
		}),
		WithExample(mflags.Example{
			Name: "Show only one service of an app",
			Body: "miren sandbox list --app myapp --service worker",
		}),
		WithExample(mflags.Example{
			Name: "List as JSON",
			Body: "miren sandbox list --format json",
		}),
	))
	d.Dispatch("sandbox stop", Infer("sandbox stop", "Stop a sandbox", SandboxStop,
		WithExample(mflags.Example{
			Name: "Stop a sandbox by ID",
			Body: "miren sandbox stop sb_abc123",
		}),
	))
	d.Dispatch("sandbox delete", Infer("sandbox delete", "Delete a dead sandbox", SandboxDelete,
		WithExample(mflags.Example{
			Name: "Delete a sandbox",
			Body: "miren sandbox delete sb_abc123",
		}),
		WithExample(mflags.Example{
			Name: "Delete without confirmation",
			Body: "miren sandbox delete sb_abc123 --yes",
		}),
	))
	d.Dispatch("sandbox inspect", Infer("sandbox inspect", "Show one sandbox's resource usage and failure history", SandboxInspect,
		WithExample(mflags.Example{
			Name: "Inspect a sandbox",
			Body: "miren sandbox inspect sb_abc123",
		}),
		WithExample(mflags.Example{
			Name: "Inspect over the last hour",
			Body: "miren sandbox inspect sb_abc123 --since 1h",
		}),
		WithExample(mflags.Example{
			Name: "Include CPU and memory history",
			Body: "miren sandbox inspect sb_abc123 --series",
		}),
	))
	d.Dispatch("sandbox exec", Infer("sandbox exec", "Open interactive shell in an existing sandbox", SandboxExec,
		WithDescription(sandboxExecDescription),
		WithExample(mflags.Example{
			Name: "Open a shell in a running sandbox",
			Body: "miren sandbox exec sb_abc123",
		}),
		WithExample(mflags.Example{
			Name: "Run a command in a sandbox",
			Body: "miren sandbox exec sb_abc123 -- ls -la /app",
		}),
		WithExample(mflags.Example{
			Name: "Let miren pick a running sandbox for an app",
			Body: "miren sandbox exec --app myapp",
		}),
		WithExample(mflags.Example{
			Name: "Run a command in one of an app's worker sandboxes",
			Body: "miren sandbox exec --app myapp --service worker -- ps aux",
		}),
	))

	// Sandbox pool commands
	d.Dispatch("sandbox-pool", Section("sandbox-pool", "Sandbox pool management commands", "", WithSectionGroup(GroupMonitoring)))

	// Environment variable commands
	d.Dispatch("env", Section("env", "Environment variable management commands", "", WithSectionGroup(GroupConfiguring)))
	d.Dispatch("env set", Infer("env set", "Set environment variables for an application", EnvSet,
		WithDescription(envSetDescription),
		WithExample(mflags.Example{
			Name: "Set an environment variable",
			Body: "miren env set -e DATABASE_URL=postgres://localhost/mydb",
		}),
		WithExample(mflags.Example{
			Name: "Set several variables without flags",
			Body: "miren env set LOG_LEVEL=debug ALLOWED_HOSTS=a.example.com,b.example.com",
		}),
		WithExample(mflags.Example{
			Name: "Set a sensitive variable (prompted with masking)",
			Body: "miren env set -s SECRET_KEY",
		}),
		WithExample(mflags.Example{
			Name: "Set a variable from a file",
			Body: "miren env set -e CONFIG=@config.json",
		}),
		WithExample(mflags.Example{
			Name: "Set a variable for a specific service",
			Body: "miren env set -e WORKERS=4 --service worker",
		}),
	))
	d.Dispatch("env get", Infer("env get", "Get an environment variable value", EnvGet,
		WithExample(mflags.Example{
			Name: "Get a variable value",
			Body: "miren env get DATABASE_URL",
		}),
	))
	d.Dispatch("env list", Infer("env list", "List all environment variables", EnvList,
		WithExample(mflags.Example{
			Name: "List all variables",
			Body: "miren env list",
		}),
		WithExample(mflags.Example{
			Name: "List as JSON",
			Body: "miren env list --format json",
		}),
	))
	d.Dispatch("env delete", Infer("env delete", "Delete environment variables", EnvDelete,
		WithDescription(envDeleteDescription),
		WithExample(mflags.Example{
			Name: "Delete a variable",
			Body: "miren env delete DATABASE_URL",
		}),
		WithExample(mflags.Example{
			Name: "Delete without confirmation",
			Body: "miren env delete DATABASE_URL --force",
		}),
		WithExample(mflags.Example{
			Name: "Delete a service-specific variable",
			Body: "miren env delete WORKERS --service worker",
		}),
	))

	// Secret commands
	d.Dispatch("secret", Section("secret", "Secret store management commands", "", WithSectionGroup(GroupConfiguring)))
	d.Dispatch("secret set", Infer("secret set", "Store a secret value", SecretSet,
		WithDescription(secretSetDescription),
		WithExample(mflags.Example{
			Name: "Store a secret, prompting with masking",
			Body: "miren secret set payments/stripe-key",
		}),
		WithExample(mflags.Example{
			Name: "Store a secret read from a file",
			Body: "miren secret set tls/cert --value @cert.pem",
		}),
		WithExample(mflags.Example{
			Name: "Store a secret that only one app can use",
			Body: "miren secret set shop/db-password --app shop",
		}),
	))
	d.Dispatch("secret list", Infer("secret list", "List stored secrets", SecretList,
		WithExample(mflags.Example{
			Name: "List all secrets",
			Body: "miren secret list",
		}),
		WithExample(mflags.Example{
			Name: "List as JSON",
			Body: "miren secret list --format json",
		}),
	))
	d.Dispatch("secret versions", Infer("secret versions", "Show a secret's versions", SecretVersions,
		WithExample(mflags.Example{
			Name: "Show every version of a secret",
			Body: "miren secret versions payments/stripe-key",
		}),
	))
	d.Dispatch("secret disable", Infer("secret disable", "Stop a version from resolving", SecretDisable,
		WithDescription(secretDisableDescription),
		WithExample(mflags.Example{
			Name: "Revoke a leaked version",
			Body: "miren secret disable payments/stripe-key@x1A",
		}),
	))
	d.Dispatch("secret enable", Infer("secret enable", "Let a disabled version resolve again", SecretEnable,
		WithExample(mflags.Example{
			Name: "Re-enable a version",
			Body: "miren secret enable payments/stripe-key@x1A",
		}),
	))
	secretDelete := Infer("secret delete", "Permanently delete a version's value", SecretDestroy,
		WithDescription(secretDestroyDescription),
		WithExample(mflags.Example{Name: "Destroy a version's value for good", Body: "miren secret delete payments/stripe-key@x1A"}),
	)
	d.Dispatch("secret delete", secretDelete)
	d.Dispatch("secret destroy", secretDelete.DeprecatedAlias("secret destroy"))

	d.Dispatch("secret keyring", Infer("secret keyring", "Show the cluster keyring and any rotation in flight", SecretKeyring,
		WithDescription(secretKeyringDescription),
		WithExample(mflags.Example{
			Name: "Show the cluster keys",
			Body: "miren secret keyring",
		}),
	))
	d.Dispatch("secret rotate-key", Infer("secret rotate-key", "Rotate the cluster key that encrypts stored secrets", SecretRotateKey,
		WithDescription(secretRotateKeyDescription),
		WithExample(mflags.Example{
			Name: "Rotate now, without waiting for the age policy",
			Body: "miren secret rotate-key",
		}),
	))

	// Addon commands
	d.Dispatch("addon", Section("addon", "Addon management commands", "", WithSectionGroup(GroupConfiguring)))
	d.Dispatch("addon list-available", Infer("addon list-available", "List available addons", AddonListAvailable,
		WithExample(mflags.Example{
			Name: "List available addons",
			Body: "miren addon list-available",
		}),
	))
	d.Dispatch("addon variants", Infer("addon variants", "Show variants for an addon", AddonVariants,
		WithExample(mflags.Example{
			Name: "Show variants for PostgreSQL",
			Body: "miren addon variants miren-postgresql",
		}),
	))
	d.Dispatch("addon create", Infer("addon create", "Attach an addon to an application", AddonCreate,
		WithDescription(addonCreateDescription),
		WithExample(mflags.Example{
			Name: "Attach a PostgreSQL addon",
			Body: "miren addon create miren-postgresql:small",
		}),
		WithExample(mflags.Example{
			Name: "Attach a PostgreSQL addon with a specific version",
			Body: "miren addon create miren-postgresql:small --version 16",
		}),
	))
	d.Dispatch("addon list", Infer("addon list", "List addons attached to an application", AddonList,
		WithExample(mflags.Example{
			Name: "List addons for the current app",
			Body: "miren addon list",
		}),
	))
	addonDelete := Infer("addon delete", "Remove an addon from an application", AddonDestroy,
		WithDescription(addonDestroyDescription),
		WithExample(mflags.Example{Name: "Remove an addon", Body: "miren addon delete miren-postgresql"}),
		WithExample(mflags.Example{Name: "Remove without confirmation", Body: "miren addon delete miren-postgresql --yes"}),
	)
	d.Dispatch("addon delete", addonDelete)
	d.Dispatch("addon destroy", addonDelete.DeprecatedAlias("addon destroy"))
	d.Dispatch("addon rotate", Infer("addon rotate", "Rotate an addon's backing credential", AddonRotate,
		WithDescription(addonRotateDescription),
		WithExample(mflags.Example{
			Name: "Rotate a Valkey addon's password",
			Body: "miren addon rotate miren-valkey",
		}),
		WithExample(mflags.Example{
			Name: "Rotate without confirmation",
			Body: "miren addon rotate miren-valkey --force",
		}),
	))

	// Route commands
	d.Dispatch("route", Section("route", "Manage HTTP routes", "", WithSectionGroup(GroupConfiguring)))
	d.Dispatch("route list", Infer("route list", "List all HTTP routes", RouteList,
		WithExample(mflags.Example{
			Name: "List all routes",
			Body: "miren route list",
		}),
		WithExample(mflags.Example{
			Name: "List as JSON",
			Body: "miren route list --format json",
		}),
	))
	d.Dispatch("route set", Infer("route set", "Create or update an HTTP route", RouteSet,
		WithExample(mflags.Example{
			Name: "Route a domain to an app",
			Body: "miren route set example.com -a myapp",
		}),
	))
	routeDelete := Infer("route delete", "Remove an HTTP route", RouteRemove,
		WithExample(mflags.Example{Name: "Remove a route", Body: "miren route delete example.com"}),
	)
	d.Dispatch("route delete", routeDelete)
	d.Dispatch("route remove", routeDelete.DeprecatedAlias("route remove"))
	d.Dispatch("route show", Infer("route show", "Show details of an HTTP route", RouteShow,
		WithExample(mflags.Example{
			Name: "Show route details",
			Body: "miren route show example.com",
		}),
	))
	d.Dispatch("route check", Infer("route check", "Check what's left before a hostname goes live", RouteCheck,
		WithExample(mflags.Example{
			Name: "Check a hostname's DNS, certificate, and app",
			Body: "miren route check shop.example.com",
		}),
	))
	d.Dispatch("route set-default", Infer("route set-default", "Set an app as the default route", RouteSetDefault,
		WithExample(mflags.Example{
			Name: "Set the default route",
			Body: "miren route set-default myapp",
		}),
	))
	d.Dispatch("route unset-default", Infer("route unset-default", "Remove the default route", RouteUnsetDefault,
		WithExample(mflags.Example{
			Name: "Remove the default route",
			Body: "miren route unset-default",
		}),
	))

	d.Dispatch("route protect", Infer("route protect", "Protect an HTTP route with an identity provider", RouteProtect,
		WithExample(mflags.Example{
			Name: "Protect a route with an OIDC provider",
			Body: "miren route protect example.com --provider my-google-oidc --claim-header email:X-User-Email",
		}),
		WithExample(mflags.Example{
			Name: "Protect a route with a password",
			Body: "miren route protect example.com --provider my-pw",
		}),
		WithExample(mflags.Example{
			Name: "Protect the default route",
			Body: "miren route protect --default --provider my-google-oidc",
		}),
	))
	d.Dispatch("route unprotect", Infer("route unprotect", "Remove identity-provider protection from an HTTP route", RouteUnprotect,
		WithExample(mflags.Example{
			Name: "Remove protection from a route",
			Body: "miren route unprotect example.com",
		}),
	))

	d.Dispatch("route waf", Infer("route waf", "Manage WAF protection on an HTTP route", RouteWaf,
		WithExample(mflags.Example{
			Name: "Enable WAF on a route with default paranoia level",
			Body: "miren route waf example.com",
		}),
		WithExample(mflags.Example{
			Name: "Enable WAF with a specific paranoia level",
			Body: "miren route waf example.com --level 2",
		}),
		WithExample(mflags.Example{
			Name: "Enable WAF on the default route",
			Body: "miren route waf --default",
		}),
		WithExample(mflags.Example{
			Name: "Disable WAF on a route",
			Body: "miren route waf example.com --disable",
		}),
	))

	d.Dispatch("route timeout", Infer("route timeout", "Override the ingress request timeout for an HTTP route", RouteTimeout,
		WithExample(mflags.Example{
			Name: "Give a long-poll route a 10-minute timeout",
			Body: "miren route timeout example.com 10m",
		}),
		WithExample(mflags.Example{
			Name: "Show the current timeout for a route",
			Body: "miren route timeout example.com",
		}),
		WithExample(mflags.Example{
			Name: "Set a timeout on the default route",
			Body: "miren route timeout --default 5m",
		}),
		WithExample(mflags.Example{
			Name: "Go back to the server default timeout",
			Body: "miren route timeout example.com --clear",
		}),
	))

	d.Dispatch("route tls-check", Infer("route tls-check", "Ask an app before issuing certificates for names under its route", RouteTLSCheck,
		WithExample(mflags.Example{
			Name: "Let a wildcard app vouch for its own subdomains",
			Body: "miren route tls-check '*.example.com' /tls-check",
		}),
		WithExample(mflags.Example{
			Name: "Show the current check for a route",
			Body: "miren route tls-check '*.example.com'",
		}),
		WithExample(mflags.Example{
			Name: "Remove the check",
			Body: "miren route tls-check '*.example.com' --clear",
		}),
	))

	d.Dispatch("route down", Infer("route down", "Put an HTTP route into maintenance", RouteDown,
		WithDescription(routeDownDescription),
		WithExample(mflags.Example{
			Name: "Take a route down with an explanation",
			Body: `miren route down example.com --reason "Upgrading the database"`,
		}),
		WithExample(mflags.Example{
			Name: "Take a route down with an expected return time",
			Body: `miren route down example.com --reason "DB migration" --back-at 15:00`,
		}),
		WithExample(mflags.Example{
			Name: "Take the default route down",
			Body: `miren route down --default --reason "Cluster upgrade"`,
		}),
	))
	d.Dispatch("route up", Infer("route up", "Bring an HTTP route out of maintenance", RouteUp,
		WithDescription(routeUpDescription),
		WithExample(mflags.Example{
			Name: "Bring a route back",
			Body: "miren route up example.com",
		}),
		WithExample(mflags.Example{
			Name: "Bring the default route back",
			Body: "miren route up --default",
		}),
	))

	// Config commands
	d.Dispatch("config", Section("config", "Configuration file management", "", WithSectionGroup(GroupClient)))
	d.Dispatch("config info", Infer("config info", "Show configuration file locations and format", ConfigInfo,
		WithLocalOnly(),
		WithExample(mflags.Example{
			Name: "Show config info",
			Body: "miren config info",
		}),
	))
	d.Dispatch("config load", Infer("config load", "Load config and merge it with your current config", ConfigLoad,
		WithLocalOnly(),
		WithExample(mflags.Example{
			Name: "Load a config file",
			Body: "miren config load --input cluster-config.yaml",
		}),
		WithExample(mflags.Example{
			Name: "Load and set as active cluster",
			Body: "miren config load --input cluster-config.yaml --set-active",
		}),
	))

	// Cluster commands
	d.Dispatch("cluster", Section("cluster", "Manage configured clusters", "", WithSectionGroup(GroupClient)))
	d.Dispatch("cluster list", Infer("cluster list", "List all configured clusters", ClusterList,
		WithLocalOnly(),
		WithExample(mflags.Example{
			Name: "List all clusters",
			Body: "miren cluster list",
		}),
		WithExample(mflags.Example{
			Name: "List as JSON",
			Body: "miren cluster list --format json",
		}),
	))
	d.Dispatch("cluster switch", Infer("cluster switch", "Switch to a different cluster", ClusterSwitch,
		WithLocalOnly(),
		WithExample(mflags.Example{
			Name: "Switch to a cluster",
			Body: "miren cluster switch production",
		}),
	))
	d.Dispatch("cluster restart", Infer("cluster restart", "Restart the active cluster's server and wait for it to report ready", ClusterRestart,
		WithExample(mflags.Example{
			Name: "Restart a named cluster",
			Body: "miren cluster restart -C production",
		}),
	))
	d.Dispatch("cluster upgrade", Infer("cluster upgrade", "A remote cluster: upgrade its server and wait for it to report ready", ClusterUpgrade,
		WithExample(mflags.Example{
			Name: "Upgrade a named cluster to the latest release",
			Body: "miren cluster upgrade -C production",
		}),
		WithExample(mflags.Example{
			Name: "Upgrade to a specific version without prompting",
			Body: "miren cluster upgrade --version v0.16.0 --yes",
		}),
	))
	d.Dispatch("cluster available", Infer("cluster available", "List the clusters Miren Cloud has for your account", ClusterAvailable,
		WithLocalOnly(),
		WithExample(mflags.Example{
			Name: "List clusters you could add",
			Body: "miren cluster available",
		}),
		WithExample(mflags.Example{
			Name: "List as JSON",
			Body: "miren cluster available --format json",
		}),
		WithExample(mflags.Example{
			Name: "Ask cloud whether it can reach the clusters with no address",
			Body: "miren cluster available --check",
		}),
	))
	d.Dispatch("cluster add", Infer("cluster add", "Add a new cluster configuration", ClusterAdd,
		WithLocalOnly(),
		WithDescription(clusterAddJSONDoc),
		WithExample(mflags.Example{
			Name: "Add a cluster interactively",
			Body: "miren cluster add",
		}),
		WithExample(mflags.Example{
			Name: "Add a cluster by name, without the picker",
			Body: "miren cluster add --cluster my-cluster",
		}),
		WithExample(mflags.Example{
			Name: "Add a cluster by name under a different local name",
			Body: "miren cluster add --cluster my-cluster --as staging",
		}),
		WithExample(mflags.Example{
			Name: "Add a cluster, reporting the result (and any failure) as JSON",
			Body: "miren cluster add --cluster my-cluster --format json",
		}),
		WithExample(mflags.Example{
			Name: "Add a cluster with a specific address",
			Body: "miren cluster add --cluster my-cluster --address 10.0.0.1:8443",
		}),
	))
	d.Dispatch("cluster remove", Infer("cluster remove", "Remove a cluster from the configuration", ClusterRemove,
		WithLocalOnly(),
		WithExample(mflags.Example{
			Name: "Remove a cluster",
			Body: "miren cluster remove my-cluster",
		}),
	))
	d.Dispatch("cluster current", Infer("cluster current", "Show the globally selected cluster", ClusterCurrent,
		WithLocalOnly(),
		WithExample(mflags.Example{
			Name: "Show current cluster",
			Body: "miren cluster current",
		}),
	))
	d.Dispatch("cluster export-address", Infer("cluster export-address",
		"Export cluster address with TLS fingerprint for MIREN_CLUSTER",
		ClusterExportAddress,
		WithExample(mflags.Example{
			Name: "Export active cluster",
			Body: "miren cluster export-address",
		}),
		WithExample(mflags.Example{
			Name: "Export specific cluster",
			Body: "miren cluster export-address -C my-cluster",
		}),
	))

	// Runner commands
	d.Dispatch("runner", Section("runner", "Runner management commands", "", WithSectionGroup(GroupServer)))
	d.Dispatch("runner token", Section("runner token", "Manage join tokens", ""))
	d.Dispatch("runner token create", Infer("runner token create", "Create a join token for a runner", RunnerTokenCreate,
		WithExample(mflags.Example{
			Name: "Create a one-time join token",
			Body: "miren runner token create",
		}),
		WithExample(mflags.Example{
			Name: "Create a reusable token for automation",
			Body: "miren runner token create --reusable --name infra-terraform --ttl 0",
		}),
		WithExample(mflags.Example{
			Name: "Create a token with a specific coordinator address",
			Body: "miren runner token create --addr 10.0.0.5:8443",
		}),
	))
	d.Dispatch("runner join", Infer("runner join", "Join this machine to a coordinator as a runner", RunnerJoin,
		WithExample(mflags.Example{
			Name: "Join using a token",
			Body: "miren runner join mren_...",
		}),
		WithExample(mflags.Example{
			Name: "Join with coordinator address override",
			Body: "miren runner join mren_... --coordinator 10.0.0.5:8443",
		}),
	))
	d.Dispatch("runner reissue", Infer("runner reissue", "Rotate this runner's certificate in place (requires a still-valid cert), keeping its identity", RunnerReissue,
		WithExample(mflags.Example{
			Name: "Rotate this runner's certificate",
			Body: "miren runner reissue",
		}),
	))
	d.Dispatch("runner start", Infer("runner start", "Start this machine as a distributed runner", RunnerStart,
		WithDaemon(),
		WithExample(mflags.Example{
			Name: "Start the runner",
			Body: "miren runner start",
		}),
	))
	d.Dispatch("runner list", Infer("runner list", "List all registered runners", RunnerList,
		WithExample(mflags.Example{
			Name: "List runners",
			Body: "miren runner list",
		}),
	))
	d.Dispatch("runner status", Infer("runner status", "Show runner health and configuration", RunnerStatus,
		WithExample(mflags.Example{
			Name: "Check runner status",
			Body: "miren runner status",
		}),
	))
	d.Dispatch("runner query", Infer("runner query", "Query a runner's live host activity and print the JSON result", RunnerQuery,
		WithDescription("Observe what is happening right now or during the query window, never historical data. Use --reference to print query syntax and Miren source fields without connecting to a cluster."),
		WithExample(mflags.Example{
			Name: "Show the offline query reference",
			Body: "miren runner query --reference",
		}),
		WithExample(mflags.Example{
			Name: "Inspect runner memory",
			Body: "miren runner query my-runner memory",
		}),
		WithExample(mflags.Example{
			Name: "Sample memory usage over ten seconds",
			Body: "miren runner query my-runner \"memory avg(used) over 10s every 1s\"",
		}),
	))
	d.Dispatch("runner token revoke", Infer("runner token revoke", "Revoke a join token", RunnerTokenRevoke,
		WithExample(mflags.Example{
			Name: "Revoke a token",
			Body: "miren runner token revoke inv_abc123",
		}),
	))
	d.Dispatch("runner token list", Infer("runner token list", "List all join tokens", RunnerTokenList,
		WithExample(mflags.Example{
			Name: "List tokens",
			Body: "miren runner token list",
		}),
	))
	runnerDelete := Infer("runner delete", "Remove a registered runner and clean up resources", RunnerRemove,
		WithExample(mflags.Example{Name: "Remove a runner by name", Body: "miren runner delete my-runner"}),
		WithExample(mflags.Example{Name: "Force remove a runner with active sandboxes", Body: "miren runner delete my-runner --force"}),
	)
	d.Dispatch("runner delete", runnerDelete)
	d.Dispatch("runner remove", runnerDelete.DeprecatedAlias("runner remove"))
	d.Dispatch("runner cordon", Infer("runner cordon", "Mark a runner unschedulable without stopping its sandboxes", RunnerCordon,
		WithExample(mflags.Example{
			Name: "Cordon a runner",
			Body: "miren runner cordon my-runner",
		}),
		WithExample(mflags.Example{
			Name: "Cordon with a reason",
			Body: "miren runner cordon my-runner --reason \"cert rotation\"",
		}),
	))
	d.Dispatch("runner uncordon", Infer("runner uncordon", "Make a cordoned runner eligible for scheduling again", RunnerUncordon,
		WithExample(mflags.Example{
			Name: "Uncordon a runner",
			Body: "miren runner uncordon my-runner",
		}),
	))
	d.Dispatch("runner drain", Infer("runner drain", "Cordon a runner and evict its sandboxes onto other nodes", RunnerDrain,
		WithExample(mflags.Example{
			Name: "Drain a runner before maintenance",
			Body: "miren runner drain my-runner",
		}),
		WithExample(mflags.Example{
			Name: "Drain with a timeout",
			Body: "miren runner drain my-runner --timeout 300",
		}),
	))
	d.Dispatch("runner install", Infer("runner install", "Install systemd service for miren runner", RunnerInstall,
		WithExample(mflags.Example{
			Name: "Install interactively",
			Body: "miren runner install",
		}),
		WithExample(mflags.Example{
			Name: "Install with token (for automation)",
			Body: "miren runner install --token mren_...",
		}),
	))
	d.Dispatch("runner uninstall", Infer("runner uninstall", "Remove systemd service for miren runner", RunnerUninstall,
		WithExample(mflags.Example{
			Name: "Uninstall the runner service",
			Body: "miren runner uninstall",
		}),
		WithExample(mflags.Example{
			Name: "Uninstall and remove all runner data",
			Body: "miren runner uninstall --remove-data",
		}),
	))
	d.Dispatch("runner service-status", Infer("runner service-status", "Show miren-runner systemd service status", RunnerServiceStatus,
		WithExample(mflags.Example{
			Name: "Show service status",
			Body: "miren runner service-status",
		}),
		WithExample(mflags.Example{
			Name: "Follow service logs",
			Body: "miren runner service-status --follow",
		}),
	))
	d.Dispatch("runner upgrade", Infer("runner upgrade", "Upgrade miren runner to the latest or specified version", RunnerUpgrade,
		WithExample(mflags.Example{
			Name: "Upgrade to the latest version",
			Body: "miren runner upgrade",
		}),
		WithExample(mflags.Example{
			Name: "Check for available updates",
			Body: "miren runner upgrade --check",
		}),
		WithExample(mflags.Example{
			Name: "Upgrade to a specific version",
			Body: "miren runner upgrade --version v0.2.0",
		}),
	))
	d.Dispatch("runner upgrade rollback", Infer("runner upgrade rollback", "Rollback runner to previous version", RunnerUpgradeRollback,
		WithExample(mflags.Example{
			Name: "Rollback to the previous version",
			Body: "miren runner upgrade rollback",
		}),
	))
	d.Dispatch("runner operations", Section("runner operations", "Durable runner restart and upgrade operations", ""))
	d.Dispatch("runner operations list", Infer("runner operations list", "List recorded restart and upgrade operations", RunnerOperationsList,
		WithExample(mflags.Example{
			Name: "List operations",
			Body: "miren runner operations list",
		}),
	))
	d.Dispatch("runner operations show", Infer("runner operations show", "Show one restart or upgrade operation", RunnerOperationsShow,
		WithExample(mflags.Example{
			Name: "Show an operation",
			Body: "miren runner operations show 01J8X2M0QK4V6Z9W1N3RB5T7YC",
		}),
	))
	d.Dispatch("runner operations run", Infer("runner operations run", "Execute or resume an operation in the foreground (normally launched by miren upgrade)", RunnerOperationsRun))
	d.Dispatch("runner operations abandon", Infer("runner operations abandon", "Give up on an unfinished operation", RunnerOperationsAbandon,
		WithExample(mflags.Example{
			Name: "Abandon a stuck operation",
			Body: "sudo miren runner operations abandon 01J8X2M0QK4V6Z9W1N3RB5T7YC",
		}),
	))

	// Server commands
	server := Infer("server start", "Start the miren server", Server,
		WithDaemon(),
		WithExample(mflags.Example{
			Name: "Start the server",
			Body: "sudo miren server start",
		}),
	)
	d.Dispatch("server start", server)
	d.Dispatch("server", server.Alias("server", WithGroup(GroupServer)))
	downloadRelease := Infer("server download-release", "Download and extract miren release", DownloadRelease,
		WithExample(mflags.Example{Name: "Download the latest release", Body: "miren server download-release"}),
	)
	d.Dispatch("server download-release", downloadRelease)
	d.Dispatch("server config", Section("server config", "Server configuration management commands", ""))
	d.Dispatch("server config generate", Infer("server config generate", "Generate a server configuration file from current settings", ServerConfigGenerate,
		WithExample(mflags.Example{
			Name: "Generate config with defaults",
			Body: "miren server config generate --defaults",
		}),
		WithExample(mflags.Example{
			Name: "Generate and save to file",
			Body: "miren server config generate --defaults --output server.toml",
		}),
	))
	d.Dispatch("server config validate", Infer("server config validate", "Validate a server configuration file", ServerConfigValidate,
		WithExample(mflags.Example{
			Name: "Validate a config file",
			Body: "miren server config validate --file server.toml",
		}),
	))
	d.Dispatch("server restart", Infer("server restart", "Restart the systemd-managed miren server and wait for it to report ready", ServerRestart,
		WithExample(mflags.Example{
			Name: "Restart the server",
			Body: "sudo miren server restart",
		}),
	))
	d.Dispatch("server operations", Section("server operations", "Durable server restart and upgrade operations", ""))
	d.Dispatch("server operations list", Infer("server operations list", "List recorded restart and upgrade operations", ServerOperationsList,
		WithExample(mflags.Example{
			Name: "List operations",
			Body: "miren server operations list",
		}),
	))
	d.Dispatch("server operations show", Infer("server operations show", "Show one restart or upgrade operation", ServerOperationsShow,
		WithExample(mflags.Example{
			Name: "Show an operation",
			Body: "miren server operations show 01J8X2M0QK4V6Z9W1N3RB5T7YC",
		}),
	))
	d.Dispatch("server operations run", Infer("server operations run", "Execute or resume an operation in the foreground (normally launched by miren upgrade)", ServerOperationsRun))
	d.Dispatch("server operations abandon", Infer("server operations abandon", "Give up on an unfinished operation, including a data restore that keeps the server from starting", ServerOperationsAbandon,
		WithExample(mflags.Example{
			Name: "Abandon an operation whose executor died",
			Body: "sudo miren server operations abandon 01J8X2M0QK4V6Z9W1N3RB5T7YC",
		}),
	))
	d.Dispatch("server upgrade", Infer("server upgrade", "Upgrade miren server (deprecated: use 'miren upgrade')", ServerUpgrade,
		WithExample(mflags.Example{
			Name: "Upgrade to the latest version",
			Body: "sudo miren server upgrade",
		}),
		WithExample(mflags.Example{
			Name: "Check for available updates",
			Body: "sudo miren server upgrade --check",
		}),
		WithExample(mflags.Example{
			Name: "Upgrade to a specific version",
			Body: "sudo miren server upgrade --version v0.2.0",
		}),
	))
	d.Dispatch("server upgrade rollback", Infer("server upgrade rollback", "Rollback server to previous version", ServerUpgradeRollback,
		WithExample(mflags.Example{
			Name: "Rollback to the previous version",
			Body: "miren server upgrade rollback",
		}),
	))
	d.Dispatch("server container", Section("server container", "Run the miren server in a container (Docker or Podman)", ""))
	d.Dispatch("server container install", Infer("server container install", "Install miren server in a container", ServerInstallContainer,
		WithExample(mflags.Example{
			Name: "Install with cloud registration",
			Body: "miren server container install",
		}),
		WithExample(mflags.Example{
			Name: "Install without cloud (local only)",
			Body: "miren server container install --without-cloud",
		}),
		WithExample(mflags.Example{
			Name: "Install with a custom HTTP port",
			Body: "miren server container install --http-port 8080",
		}),
		WithExample(mflags.Example{
			Name: "Install behind a TLS-terminating proxy (e.g. tailscale serve)",
			Body: "miren server container install --ingress-mode behind-proxy-http",
		}),
		WithExample(mflags.Example{
			Name: "Force a specific runtime",
			Body: "miren server container install --runtime podman",
		}),
		WithExample(mflags.Example{
			Name: "Install a specific release",
			Body: "miren server container install --version v0.15.0",
		}),
	))
	d.Dispatch("server container uninstall", Infer("server container uninstall", "Uninstall miren server container", ServerUninstallContainer,
		WithExample(mflags.Example{
			Name: "Uninstall the container",
			Body: "miren server container uninstall",
		}),
		WithExample(mflags.Example{
			Name: "Uninstall and remove all data",
			Body: "miren server container uninstall --remove-volume",
		}),
	))
	d.Dispatch("server container status", Infer("server container status", "Show status of miren server container", ServerStatusContainer,
		WithExample(mflags.Example{
			Name: "Show status",
			Body: "miren server container status",
		}),
		WithExample(mflags.Example{
			Name: "Follow logs",
			Body: "miren server container status --follow",
		}),
	))

	// Deprecated `server docker` aliases. The container-install path used to be
	// docker-only and shipped under this name; keep it working (pointing at the
	// same handlers) so existing scripts and docs don't break, but steer new
	// users to `server container`. These are marked deprecated in help rather
	// than hidden, since mflags doesn't filter hidden groups below the top level.
	d.Dispatch("server docker", Section("server docker", "Deprecated alias for 'server container'", ""))
	d.Dispatch("server docker install", Infer("server docker install", "Deprecated: use 'miren server container install'", ServerInstallContainer))
	d.Dispatch("server docker uninstall", Infer("server docker uninstall", "Deprecated: use 'miren server container uninstall'", ServerUninstallContainer))
	d.Dispatch("server docker status", Infer("server docker status", "Deprecated: use 'miren server container status'", ServerStatusContainer))

	// CLI management commands
	d.Dispatch("download", Section("download", "Download management commands", "", WithSectionGroup(GroupServer)))
	d.Dispatch("download release", downloadRelease.DeprecatedAlias("download release"))
	d.Dispatch("upgrade", Infer("upgrade", "This machine: upgrade miren (server or runner and CLI on a systemd host, otherwise CLI)", Upgrade,
		WithGroup(GroupClient),
		WithExample(mflags.Example{
			Name: "Upgrade the CLI on a client machine",
			Body: "miren upgrade",
		}),
		WithExample(mflags.Example{
			Name: "Upgrade the server or runner and the CLI on the host that runs it (offers to re-run with sudo)",
			Body: "miren upgrade",
		}),
		WithExample(mflags.Example{
			Name: "The same from a script or other non-interactive shell, which gets no sudo prompt",
			Body: "sudo miren upgrade",
		}),
		WithExample(mflags.Example{
			Name: "Check for updates without installing",
			Body: "miren upgrade --check",
		}),
		WithExample(mflags.Example{
			Name: "Upgrade to a specific version",
			Body: "miren upgrade --version v0.2.0",
		}),
	))

	// Auth commands
	d.Dispatch("auth", Section("auth", "Authentication commands", "", WithSectionGroup(GroupConfiguring)))
	d.Dispatch("auth generate", Infer("auth generate", "Generate authentication config file", AuthGenerate,
		WithExample(mflags.Example{
			Name: "Generate auth config",
			Body: "miren auth generate",
		}),
	))
	d.Dispatch("auth revoke", Infer("auth revoke", "Revoke a client certificate so the cluster refuses it", AuthRevoke,
		WithDescription(authRevokeDescription),
		WithExample(mflags.Example{
			Name: "Revoke a leaked certificate",
			Body: "miren auth revoke 4f1a9c3e7b2d8a6f0c5e1d3b9a7f2e64 --reason \"leaked\"",
		}),
	))
	d.Dispatch("auth revocation", Section("auth revocation", "Inspect revoked client certificates", ""))
	d.Dispatch("auth revocation list", Infer("auth revocation list", "List revoked client certificates", AuthRevocationList))
	d.Dispatch("auth ci", Section("auth ci", "CI authentication binding management", ""))
	d.Dispatch("auth ci add", Infer("auth ci add", "Add a CI authentication binding to an application", AuthCIAdd))
	d.Dispatch("auth ci list", Infer("auth ci list", "List CI authentication bindings for an application", AuthCIList))
	d.Dispatch("auth ci remove", Infer("auth ci remove", "Remove a CI authentication binding", AuthCIRemove))

	d.Dispatch("auth provider", Section("auth provider", "Identity provider management", ""))
	d.Dispatch("auth provider add", Section("auth provider add", "Add an identity provider for route protection", ""))
	d.Dispatch("auth provider add oidc", Infer("auth provider add oidc", "Add an OIDC identity provider", AuthProviderAddOIDC,
		WithExample(mflags.Example{
			Name: "Add a Google OIDC provider",
			Body: `miren auth provider add oidc my-google \
  --provider-url https://accounts.google.com \
  --client-id $CLIENT_ID \
  --client-secret $CLIENT_SECRET \
  --scope email --scope profile`,
		}),
	))
	d.Dispatch("auth provider add github", Infer("auth provider add github", "Add a GitHub identity provider", AuthProviderAddGitHub,
		WithExample(mflags.Example{
			Name: "Add a GitHub provider scoped to a team",
			Body: `miren auth provider add github my-gh \
  --client-id $CLIENT_ID \
  --client-secret $CLIENT_SECRET \
  --org mirendev:platform,eng`,
		}),
	))
	d.Dispatch("auth provider add password", Infer("auth provider add password", "Add a shared-password identity provider", AuthProviderAddPassword,
		WithExample(mflags.Example{
			Name: "Add a password provider",
			Body: `miren auth provider add password my-pw --password hunter2`,
		}),
	))
	d.Dispatch("auth provider list", Infer("auth provider list", "List identity providers", AuthProviderList))
	d.Dispatch("auth provider show", Infer("auth provider show", "Show an identity provider", AuthProviderShow))
	d.Dispatch("auth provider remove", Infer("auth provider remove", "Remove an identity provider", AuthProviderRemove))

	// Admin commands
	d.Dispatch("app admin", Section("app admin", "Application-defined admin methods", ""))
	d.Dispatch("app admin list", Infer("app admin list", "List application-defined admin methods", AdminList))
	admin := Infer("app admin run", "Call an admin method on an application", Admin,
		WithDescription(adminDescription),
		WithExample(mflags.Example{Name: "List available admin methods", Body: "miren app admin run --list -a myapp"}),
		WithExample(mflags.Example{Name: "Call an admin method", Body: "miren app admin run health -a myapp"}),
		WithExample(mflags.Example{Name: "Call a method with JSON output", Body: "miren app admin run stats -a myapp --json"}),
		WithExample(mflags.Example{Name: "Call a method with params from a file", Body: "miren app admin run migrate -a myapp -f params.json"}),
	)
	d.Dispatch("app admin run", admin)
	d.Dispatch("admin", admin.Alias("admin", WithGroup(GroupConfiguring)))

	// Debug commands (unstable, may change without notice)
	d.Dispatch("debug", Section("debug", "Debug and troubleshooting commands", `
Use these commands to help diagnose issues with the miren runtime.

Warning: These commands are intended for advanced users and developers. They may change or be removed without notice.

`, WithSectionGroup(GroupServer)))
	d.Dispatch("debug sandbox-pool", Section("debug sandbox-pool", "Sandbox pool diagnostics", ""))
	poolList := Infer("debug sandbox-pool list", "List all sandbox pools", SandboxPoolList,
		WithExample(mflags.Example{Name: "List all pools", Body: "miren debug sandbox-pool list"}),
	)
	d.Dispatch("debug sandbox-pool list", poolList)
	d.Dispatch("sandbox-pool list", poolList.DeprecatedAlias("sandbox-pool list"))
	poolSetDesired := Infer("debug sandbox-pool set-desired", "Set desired instance count for a sandbox pool", SandboxPoolSetDesired,
		WithExample(mflags.Example{Name: "Scale a pool to 3 instances", Body: "miren debug sandbox-pool set-desired web 3"}),
	)
	d.Dispatch("debug sandbox-pool set-desired", poolSetDesired)
	d.Dispatch("sandbox-pool set-desired", poolSetDesired.DeprecatedAlias("sandbox-pool set-desired"))
	d.Dispatch("debug connection", Infer("debug connection", "Test connectivity and authentication with a server", DebugConnection))
	d.Dispatch("debug advertise", Infer("debug advertise", "Show which addresses the server would advertise and why", DebugAdvertise))
	d.Dispatch("debug reindex", Infer("debug reindex", "Rebuild all entity indexes from scratch", DebugReindex))
	d.Dispatch("debug ctr", Infer("debug ctr", "Run ctr with miren defaults", DebugCtr))
	d.Dispatch("debug ctr nuke", Infer("debug ctr nuke", "Nuke a containerd namespace", CtrNuke))
	d.Dispatch("debug etcdctl", Infer("debug etcdctl", "Run etcdctl against Miren's embedded etcd", DebugEtcdctl,
		WithDescription(debugEtcdctlDescription),
		WithExample(mflags.Example{
			Name: "Show endpoint status",
			Body: "miren debug etcdctl endpoint status --write-out=table",
		}),
		WithExample(mflags.Example{
			Name: "List every key",
			Body: "miren debug etcdctl get / --prefix --keys-only",
		}),
	))
	d.Dispatch("debug colors", Infer("debug colors", "Print some colors", Colors))
	d.Dispatch("debug deploy-events", Infer("debug deploy-events", "Render a 'miren deploy --format jsonl' stream as readable output", DebugDeployEvents,
		WithDescription(debugDeployEventsDescription),
		WithExample(mflags.Example{
			Name: "Read a captured deploy",
			Body: "miren debug deploy-events deploy.jsonl",
		}),
		WithExample(mflags.Example{
			Name: "With elapsed times and build output",
			Body: "miren debug deploy-events -t --build-logs deploy.jsonl",
		}),
		WithExample(mflags.Example{
			Name: "Watch a deploy live",
			Body: "miren deploy --format jsonl | tee deploy.jsonl | miren debug deploy-events",
		}),
	))
	d.Dispatch("debug bundle", Infer("debug bundle", "Create a support bundle with system debug information", DebugBundle))
	d.Dispatch("debug cloud-sync", Infer("debug cloud-sync", "Show runtime entity sync diagnostics", DebugCloudSync))

	// Debug RBAC commands
	d.Dispatch("debug rbac", Infer("debug rbac", "Fetch and display RBAC rules from miren.cloud", DebugRBAC))
	d.Dispatch("debug rbac test", Infer("debug rbac test", "Test RBAC evaluation with fetched rules", DebugRBACTest))

	// Debug entity commands
	d.Dispatch("debug entity", Section("debug entity", "Entity store debug commands", "", WithSectionDescription(entitySectionDescription)))
	d.Dispatch("debug entity get", Infer("debug entity get", "Get an entity", EntityGet))
	d.Dispatch("debug entity put", Infer("debug entity put", "Put an entity", EntityPut,
		WithDescription(entityPutDescription),
	))
	d.Dispatch("debug entity delete", Infer("debug entity delete", "Delete an entity", EntityDelete))
	d.Dispatch("debug entity list", Infer("debug entity list", "List entities", EntityList))
	d.Dispatch("debug entity create", Infer("debug entity create", "Create a new entity", EntityCreate))
	d.Dispatch("debug entity replace", Infer("debug entity replace", "Replace an existing entity", EntityReplace))
	d.Dispatch("debug entity patch", Infer("debug entity patch", "Patch an existing entity", EntityPatch))
	d.Dispatch("debug entity ensure", Infer("debug entity ensure", "Ensure an entity exists", EntityEnsure))

	// Disk commands
	d.Dispatch("disk", Section("disk", "Disk backup, recovery, and acceleration", "", WithSectionGroup(GroupServer)))
	d.Dispatch("disk backup", Infer("disk backup", "Backup a disk to a snapshot file", DiskBackup))
	d.Dispatch("disk restore", Infer("disk restore", "Restore a disk from a snapshot file", DiskRestore))
	d.Dispatch("disk undelete", Infer("disk undelete", "Restore a recently deleted disk", DiskUndelete))
	d.Dispatch("disk list-deleted", Infer("disk list-deleted", "List deleted disks available for recovery", DiskListDeleted))

	// Accelerator mode. These build and load the lbd kernel module, so they
	// only do anything on Linux; the non-Linux builds register stubs that say
	// so rather than leaving the command missing.
	d.Dispatch("disk accelerator", Section("disk accelerator", "Faster block-device disks via the lbd kernel module", "",
		WithSectionGroup(GroupServer),
		WithSectionDescription(acceleratorSectionDescription)))
	d.Dispatch("disk accelerator status", Infer("disk accelerator status", "Show whether accelerator mode can run on this host", DiskAcceleratorStatus,
		WithExample(mflags.Example{
			Name: "Check accelerator mode",
			Body: "miren disk accelerator status",
		}),
	))
	d.Dispatch("disk accelerator install", Infer("disk accelerator install", "Build and load the lbd kernel module on a running node", DiskAcceleratorInstall,
		WithExample(mflags.Example{
			Name: "Enable accelerator mode on this server or runner",
			Body: "sudo miren disk accelerator install",
		}),
		WithExample(mflags.Example{
			Name: "Enable accelerator mode on a runner",
			Body: "miren disk accelerator install runner1",
		}),
		WithExample(mflags.Example{
			Name: "Rebuild after a kernel upgrade",
			Body: "miren disk accelerator install runner1 --force",
		}),
	))
	d.Dispatch("disk accelerator uninstall", Infer("disk accelerator uninstall", "Unload and remove the lbd kernel module", DiskAcceleratorUninstall,
		WithExample(mflags.Example{
			Name: "Go back to loop devices",
			Body: "sudo miren disk accelerator uninstall",
		}),
	))

	// Debug disk commands
	d.Dispatch("debug disk", Section("debug disk", "Disk entity debug commands", "", WithSectionDescription(diskSectionDescription)))
	d.Dispatch("debug disk create", Infer("debug disk create", "Create a disk entity for testing", DebugDiskCreate,
		WithDescription(diskCreateDescription),
	))
	d.Dispatch("debug disk adopt", Infer("debug disk adopt", "Create a disk bound to an existing cloud volume", DebugDiskAdopt))
	d.Dispatch("debug disk rewind", Infer("debug disk rewind", "Create a disk from a cloud volume as of a point in time", DebugDiskRewind))
	d.Dispatch("debug disk list", Infer("debug disk list", "List all disk entities", DebugDiskList))
	d.Dispatch("debug disk delete", Infer("debug disk delete", "Delete a disk entity", DebugDiskDelete,
		WithDescription(diskDeleteDescription),
	))
	d.Dispatch("debug disk status", Infer("debug disk status", "Show status of a disk entity", DebugDiskStatus))
	d.Dispatch("debug disk lease", Infer("debug disk lease", "Create a disk lease for testing", DebugDiskLease))
	d.Dispatch("debug disk lease-list", Infer("debug disk lease-list", "List all disk lease entities", DebugDiskLeaseList))
	d.Dispatch("debug disk lease-release", Infer("debug disk lease-release", "Release a disk lease", DebugDiskLeaseRelease))
	d.Dispatch("debug disk lease-delete", Infer("debug disk lease-delete", "Delete a disk lease entity", DebugDiskLeaseDelete))
	d.Dispatch("debug disk lease-status", Infer("debug disk lease-status", "Show detailed status of a disk lease", DebugDiskLeaseStatus))
	d.Dispatch("debug disk mounts", Infer("debug disk mounts", "List all mounted disks from /proc/mounts", DebugDiskMounts))
	// Break-glass: `miren disk backup`/`restore` drive the server and are the
	// supported commands. These touch the image directly, for a host whose RPC
	// listener is down, and so must run on the server.
	d.Dispatch("debug disk backup", Infer("debug disk backup", "Back up a disk by reading its image directly (break-glass)", DebugDiskBackup))
	d.Dispatch("debug disk restore", Infer("debug disk restore", "Restore a disk by writing its image directly (break-glass)", DebugDiskRestore))
	d.Dispatch("debug disk undelete", Infer("debug disk undelete", "Recover a deleted disk by moving its data directly (break-glass)", DebugDiskUndelete))
	d.Dispatch("debug disk list-deleted", Infer("debug disk list-deleted", "Read the soft-delete holding area directly (break-glass)", DebugDiskListDeleted))

	// Debug saga commands
	d.Dispatch("debug saga", Section("debug saga", "Saga execution debug commands", "", WithSectionDescription(sagaSectionDescription)))
	d.Dispatch("debug saga list", Infer("debug saga list", "List saga executions", DebugSagaList,
		WithDescription(sagaListDescription),
	))
	d.Dispatch("debug saga show", Infer("debug saga show", "Show a saga execution in detail", DebugSagaShow,
		WithDescription(sagaShowDescription),
	))
	d.Dispatch("debug saga abandon", Infer("debug saga abandon", "Give up a blocked saga execution (break-glass)", DebugSagaAbandon,
		WithDescription(sagaAbandonDescription),
	))

	// Debug netdb commands
	d.Dispatch("debug netdb", Section("debug netdb", "Network database debug commands", ""))
	d.Dispatch("debug netdb list", Infer("debug netdb list", "List all IP leases from netdb", DebugNetDBList))
	d.Dispatch("debug netdb status", Infer("debug netdb status", "Show IP allocation status by subnet", DebugNetDBStatus))
	d.Dispatch("debug netdb release", Infer("debug netdb release", "Manually release IP leases", DebugNetDBRelease))
	d.Dispatch("debug netdb gc", Infer("debug netdb gc", "Find and release orphaned IP leases", DebugNetDBGC))

	// Internal commands (hidden from help, used by miren internals)
	d.Dispatch("internal", Section("internal", "Internal commands used by miren components", "", WithSectionGroup(GroupHidden)))

	// Alias commands
	d.Dispatch("alias", Section("alias", "CLI alias management", "", WithSectionGroup(GroupClient)))
	d.Dispatch("alias list", Infer("alias list", "List configured CLI aliases", AliasList))

	// Help command (registered last so it can reference all other commands)
	d.Dispatch("help", NewHelpCommand(d))

	addCommands(d)
}

// Extended markdown descriptions for lifecycle commands. These render in the
// generated command docs (docs/docs/command/*.md) and clarify which operations
// roll out automatically versus require a rebuild.

const deployDescription = `Deploy uploads your project files and configuration, selects the app's primary image, and activates the resulting version. A Dockerfile selected by ` + "`" + `[build].dockerfile` + "`" + ` or discovered as ` + "`" + `Dockerfile.miren` + "`" + ` is built first. Without one, a configured web image is resolved directly; otherwise Miren builds an image from automatically detected source. When source needs rebuilding, this is the command that does it.

To activate an existing version without selecting or building another image, pass ` + "`" + `--version` + "`" + `:
` + "```" + `bash
miren deployment create --version myapp-vCVkjR6u7744AsMebwMjGU
` + "```" + `
This reuses the existing image and rolls it out immediately. It is useful for rolling forward to a known-good version without waiting for an image to resolve or build. Find version IDs with ` + "`" + `miren app history` + "`" + `.

Use ` + "`" + `-m "describe this deploy"` + "`" + ` to attach a description to this deployment (including an existing-version deploy). It appears in ` + "`" + `miren app history` + "`" + ` and is separate from the Git commit message.

## Scripting and CI

When stdout is not a terminal (a CI job, a pipe, a file), deploy prints plain text with no cursor-control escape codes, condenses the build to one summary line, and always ends with an explicit verdict and the full version ID on its own line:

` + "```" + `
✓ Deploy successful
Version: myapp-vCVkjR6u7744AsMebwMjGU
` + "```" + `

Use ` + "`" + `--format json` + "`" + ` to get the result as a single JSON document on stdout (` + "`" + `status` + "`" + `, ` + "`" + `app_version` + "`" + `, ` + "`" + `deploy_id` + "`" + `, ` + "`" + `urls` + "`" + `); progress text moves to stderr, no prompts are shown, and the document is still written when the deploy fails, with ` + "`" + `status` + "`" + ` set to ` + "`" + `failed` + "`" + ` and an ` + "`" + `error` + "`" + ` field. ` + "`" + `status` + "`" + ` uses the deployment record's own vocabulary (` + "`" + `succeeded` + "`" + `, ` + "`" + `failed` + "`" + `, ` + "`" + `cancelled` + "`" + `), the same values ` + "`" + `miren app history --format json` + "`" + ` reports for the same ` + "`" + `deploy_id` + "`" + `. Add ` + "`" + `--quiet` + "`" + ` to drop upload and build progress and keep only the phase summaries and the result.

Use ` + "`" + `--format jsonl` + "`" + ` to follow the deploy as it happens. Nothing unstructured is printed at all: stdout is one JSON object per line, each with an ` + "`" + `event` + "`" + ` name and a ` + "`" + `time` + "`" + `, and stderr stays empty. Events are ` + "`" + `start` + "`" + `, ` + "`" + `message` + "`" + `, ` + "`" + `upload` + "`" + `, ` + "`" + `upload_complete` + "`" + `, ` + "`" + `build_step` + "`" + ` (with ` + "`" + `status` + "`" + ` started, done, cached, or error), ` + "`" + `build_log` + "`" + `, ` + "`" + `build_error` + "`" + `, ` + "`" + `build_complete` + "`" + `, ` + "`" + `deployment` + "`" + ` (phase changes, using the deployment record's phase names), ` + "`" + `warning` + "`" + `, ` + "`" + `health` + "`" + ` (an ` + "`" + `outcome` + "`" + ` of waiting, healthy, scaled_to_zero, task_only, crashed, or timeout, an ` + "`" + `ok` + "`" + ` flag, and the app's health classification with its instance counts), ` + "`" + `port_warning` + "`" + `, ` + "`" + `app_log` + "`" + ` (recent crash output on a failed rollout), ` + "`" + `log` + "`" + ` (the CLI's own log records, which would otherwise go to stderr), and finally ` + "`" + `result` + "`" + `, which carries the same fields as the ` + "`" + `--format json` + "`" + ` document.

:::note[Config changes deploy on their own]
Changing environment variables (` + "`" + `miren env set` + "`" + ` / ` + "`" + `miren env delete` + "`" + `) or addons (` + "`" + `miren addon create` + "`" + ` / ` + "`" + `miren addon delete` + "`" + `) already creates and rolls out a new version. You only need ` + "`" + `miren deployment create` + "`" + ` when your code or ` + "`" + `app.toml` + "`" + ` has changed.
:::`

const debugDeployEventsDescription = `A deploy run with ` + "`" + `--format jsonl` + "`" + ` writes one JSON object per line and nothing a person would want to read. This command turns that stream back into the output the deploy would have printed: the phase summaries, build steps, health verdict, routes, and final status. Point it at a saved file, or pipe a live deploy through it.

Build step log lines are hidden unless ` + "`" + `--build-logs` + "`" + ` is set; ` + "`" + `--timestamps` + "`" + ` prefixes every line with the time since the first event, which is the quickest way to see where a slow deploy spent its time. Lines that are not JSON (stderr text mixed into the same file, say) are shown as they are.`

const authRevokeDescription = `Serials can be given in either base. Digits alone are read as decimal, which is how audit logs print them. A letter, a colon, or a ` + "`0x`" + ` prefix means hex, which is how openssl prints them. The confirmation prompt shows both forms so you can catch a wrong guess.

The cluster keeps no record of the certificates it issued, so it cannot tell a typo from a real serial. Check the serial against the certificate or the audit log first.

A revocation cannot be undone from the CLI. To restore someone's access, issue them a new certificate with ` + "`miren auth generate`" + `.

The command refuses to revoke the certificate it is running with, and the coordinator's own API certificate.

A leaked runner certificate needs more than this command. It can renew itself into a new certificate with a new serial, and revoking the old serial does not touch the new one. Also run ` + "`miren runner delete`" + ` to stop further renewals, then check the audit log for other serials with that runner's subject and revoke those too.`

const rollbackDescription = `Rollback re-activates a previous version by reusing its already-resolved image. No image selection or build happens. It presents a picker of recent successful deployments and rolls out the one you choose immediately. The currently active version is excluded since rolling back to it would be a no-op.

Rollback creates a new deployment record; it does not erase history.`

const appRestartDescription = `Restart stops your app's running sandboxes and lets the pool manager re-create them from the *current* active version. It does not create a new version, change any configuration, or select or build another image. The app comes back on exactly the spec it was already running.

Use restart to:
- Clear stuck or wedged process state
- Reset the crash-loop cooldown so a crashing app is retried immediately
- Pick up data restored out-of-band (for example, after ` + "`" + `miren disk restore` + "`" + `)

:::note[Config and env changes restart on their own]
You do not need to restart after ` + "`" + `miren env set` + "`" + `, ` + "`" + `miren env delete` + "`" + `, ` + "`" + `miren addon create` + "`" + `, or ` + "`" + `miren addon delete` + "`" + `. Each of those already creates a new version and rolls out new sandboxes automatically. A manual restart on top only adds a redundant rollout.
:::`

const appDisableDescription = `Disable turns an app off. Every service is held at zero instances: running sandboxes shut down, scheduled tasks pause, and visitors get a 503 holding page. The app is frozen until you enable it: deploys, rollbacks, and config changes are refused. The app keeps its versions, routes, environment, disks, and addons, so ` + "`" + `miren app enable` + "`" + ` brings it back as it was. Task runs already in progress finish, and addons keep running.

Disabled is an explicit state, so ` + "`" + `miren app list` + "`" + ` and ` + "`" + `miren app status` + "`" + ` report it as such rather than as an app that failed to start.

:::note[Manual tasks still run]
` + "`" + `miren app run` + "`" + ` keeps working, which leaves room for a backup or a migration while the app is off. Scheduled tasks don't fire while the app is disabled, and enabling it resumes the schedule from that moment without running the ticks it missed.
:::

:::tip[Taking only traffic down?]
To show visitors a holding page while the app keeps running, for a migration for example, put its routes into maintenance with ` + "`" + `miren route down` + "`" + ` instead.
:::`

const appEnableDescription = `Enable turns a disabled app back on. Fixed-mode services return to their configured count right away; autoscaled services stay at zero and start on the next request.`

const secretSetDescription = `Stores a value in the cluster's secret store. The value is encrypted at rest and is never echoed, logged, or written to disk by this command — it travels to the server, which holds the only key.

Each write mints a new immutable version and prints its handle, e.g. ` + "`" + `payments/stripe-key@x1A` + "`" + `. Storing a value identical to the current one is reported as unchanged rather than minting a duplicate, so re-running the command is safe.

:::note[Rotation does not touch running apps]
Rotating a secret mints a new version but leaves anything already running on the value it started with. Old versions stay resolvable, so a rollback comes back on the value it originally shipped with.
:::

With ` + "`" + `--app` + "`" + `, a new secret belongs to that app, and no other app's config can reference it. The app is assigned only when the secret is created; naming one for an existing secret fails unless the secret already belongs to it.`

const secretKeyringDescription = `Shows the keys that encrypt this cluster's stored secrets: which one new writes use, how old each is, and how many stored versions are still wrapped by each.

A key other than the current one with versions still on it means a rotation is part-way through. That is normal and safe — every key in the ring can still decrypt what it wrapped, so nothing is unreadable while the backfill runs. The old key is retired only once its count reaches zero.`

const secretRotateKeyDescription = `Rotates the cluster key that encrypts stored secrets, without waiting for the automatic age policy. This is what an incident calls for.

Rotation is not disruptive. A new key is minted and new writes use it immediately, then existing versions are re-wrapped onto it in the background — only the small wrapped data key is rewritten, never the secret values themselves, so the cost does not depend on how large your secrets are. Every version stays readable throughout, and the old key is retired only once nothing references it.

Watch progress with ` + "`" + `miren secret keyring` + "`" + `.

:::note[Your secrets do not change]
Rotating the cluster key re-encrypts how values are stored. It does not change any secret's value or mint new versions, so nothing referencing a secret needs redeploying.
:::`

const secretDisableDescription = `Stops a specific version from resolving. Anything still referencing it fails closed on its next resolve rather than falling back to a different value — a revoked secret must never silently become a working one.

Disabling is reversible with ` + "`" + `miren secret enable` + "`" + `; the value itself is untouched. To delete the value outright, use ` + "`" + `miren secret destroy` + "`" + `.`

const secretDestroyDescription = `Permanently deletes a version's value. Unlike ` + "`" + `miren secret disable` + "`" + `, this cannot be undone: the encrypted payload is dropped, so anything still referencing the version can never resolve again.

Prefer ` + "`" + `miren secret disable` + "`" + ` when revoking a leaked credential — it fails closed just as hard, and leaves you able to recover if something still needed the value.`

const envSetDescription = `Setting an environment variable creates a new app version and rolls it out automatically — you do not need to run ` + "`" + `miren deploy` + "`" + ` or ` + "`" + `miren app restart` + "`" + ` afterward. The new version reuses your existing container image (no rebuild); Miren boots new sandboxes with the updated environment and drains the old ones. The command waits for the new version to become healthy before returning.

Use ` + "`" + `-e` + "`" + ` for plain values and ` + "`" + `-s` + "`" + ` for sensitive values (masked in output and logs). Bare ` + "`" + `KEY=VALUE` + "`" + ` arguments without a flag are treated as plain values, the same as ` + "`" + `-e` + "`" + `. Values may contain commas. Note that ` + "`" + `-s` + "`" + ` affects display only — the value itself is stored in the clear. For a credential that should be encrypted at rest, store it with ` + "`" + `miren secret set` + "`" + ` instead. Pass ` + "`" + `--service` + "`" + ` to scope the change to a single service instead of all services.

:::note[No restart needed]
Environment variable changes take effect on their own. Running ` + "`" + `miren app restart` + "`" + ` afterward only triggers a redundant second rollout.
:::`

const envDeleteDescription = `Deleting an environment variable creates a new app version and rolls it out automatically — you do not need to run ` + "`" + `miren deploy` + "`" + ` or ` + "`" + `miren app restart` + "`" + ` afterward. The new version reuses your existing container image (no rebuild), and the command waits for it to become healthy before returning.

:::warning[Deploy app.toml changes first]
` + "`" + `miren env delete` + "`" + ` builds the new version by copying the *current server-side* spec, not your local ` + "`" + `app.toml` + "`" + `. If you have pending ` + "`" + `app.toml` + "`" + ` changes, deploy them first, then delete the stale variable — otherwise the delete rolls out the server-side spec and your local edits won't be included. Variables declared in ` + "`" + `app.toml` + "`" + ` drop automatically when you remove them from the file and redeploy.
:::`

const addonCreateDescription = `Attaching an addon provisions the backing resource and injects its connection details as environment variables into your app. Once provisioning completes, Miren creates a new app version with those variables and rolls it out automatically — you do not need to run ` + "`" + `miren deploy` + "`" + ` or ` + "`" + `miren app restart` + "`" + `. The rollout is deferred until the addon finishes provisioning, so it may not be immediate.`

const addonDestroyDescription = `Removing an addon deprovisions the backing resource and strips its injected environment variables from your app. Miren creates a new app version without those variables and rolls it out automatically — you do not need to run ` + "`" + `miren deploy` + "`" + ` or ` + "`" + `miren app restart` + "`" + `.`

const addonRotateDescription = `Rotating an addon credential generates a new secret, applies it to the running backing engine, and updates the value Miren stores. Consuming apps that embed the credential are redeployed automatically to pick up the new connection details — you do not need to run ` + "`" + `miren deploy` + "`" + ` or ` + "`" + `miren app restart` + "`" + `. Rotation runs asynchronously: the command returns a request id and the rotation controller carries it out.`

const routeDownDescription = `Puts a route into maintenance. Visitors get HTTP 503 and a holding page instead of reaching the app; nothing else changes.

Maintenance is a routing decision and only a routing decision. The app's sandboxes keep running, so ` + "`" + `miren app run` + "`" + ` and one-shot migrations still work during the window — which is the whole point of taking traffic off the route first. Other hostnames pointing at the same app keep serving, and internal service-to-service calls are unaffected.

` + "`" + `--reason` + "`" + ` is shown to visitors, so write it for them rather than for your team. ` + "`" + `--back-at` + "`" + ` accepts a clock time (` + "`" + `15:00` + "`" + `), a duration (` + "`" + `30m` + "`" + `), or an RFC 3339 timestamp; it drives both the holding page copy and the ` + "`" + `Retry-After` + "`" + ` header that crawlers and uptime monitors read.

:::note[Ephemeral preview URLs are covered]
Preview subdomains resolve through their base route, so taking ` + "`" + `app.example.com` + "`" + ` down also holds ` + "`" + `feat-x.app.example.com` + "`" + `. Previews share the app's database, so a migration window that left them serving would not be a window at all.
:::`

const routeUpDescription = `Brings a route out of maintenance and back to serving normally.

This clears the whole maintenance record, including the reason and the operator who set it — a stale "Upgrading the database" hanging off a healthy route is a trap for whoever reads it next.

Running this on a route that is already serving succeeds and says so, rather than erroring.`
