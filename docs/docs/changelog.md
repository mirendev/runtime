---
title: Changelog
description: All notable changes to Miren Runtime, organized by release version.
keywords: [changelog, releases, updates, version history]
---

# Changelog

All notable changes to Miren Runtime will be documented in this file.

## Unreleased
*main*

**Upgrade Notes**
- **Dockerfile builds no longer get sensitive env vars as build args** - A build arg is saved in the image's layers and cache, so sensitive env vars now reach a build only as secrets. A Dockerfile `ARG` named after one is empty, and the build prints a warning with the line to use instead: `RUN --mount=type=secret,id=NAME,env=NAME`. Automatic language builds need no changes. See [Sensitive env vars during a build](./secrets.md#sensitive-env-vars-during-a-build).
- **`miren env get --unmask` is gone** - Sensitive values are now stored as secrets, and secrets are write-only. Passing `--unmask` fails with an explanation. To change a value, set it again with `miren env set -s`.
- **Rotate credentials that sat in plaintext** - Older app versions keep their sensitive values inline until they are pruned, and so do etcd snapshots taken before this upgrade. If that matters for a credential, rotate it after upgrading. A deploy's own workflow record (its saga) also holds the sensitive values it was given until saga retention removes it, including deploys after this upgrade. That's being fixed separately.
- **Commands that forward SIGTERM themselves can drop the trap** - If a `command` works around the shell with its own forwarding trap, such as `trap 'kill $child' TERM; app & child=$!; wait`, the app now gets SIGTERM twice: once from the trap and once from Miren. Remove the trap. ([#1451](https://github.com/mirendev/runtime/pull/1451))

**Features**
- **Safer sensitive env vars** - A sensitive env var, set with `-s` or `sensitive = true` in `app.toml`, is now stored as a secret that belongs to its app, encrypted at rest, instead of sitting in the app's config in plaintext. Builds get it as a secret rather than a build arg, so it never lands in an image layer. Existing apps switch over the next time they deploy or change their env. See [Sensitive env vars are stored as secrets](./secrets.md#sensitive-env-vars-are-stored-as-secrets).

**Features**
- **Coding agents can sign you in without being told when you're done** - Without a terminal, `miren login` now prints the login URL and returns at once, exiting 75 while the login awaits approval; running it again resumes the same login, and `--wait 50s` waits up to that long for approval. At a terminal it still waits as before. It also leaves a login that still works alone, and signs in again with a fresh key when the cloud has revoked a persistent key, instead of demanding `--force`. `miren whoami` now always lists your cloud logins and any pending login, even with no cluster configured. ([#1454](https://github.com/mirendev/runtime/pull/1454))

**Bug Fixes**
- **Apps behind a shell get SIGTERM on stop** - Miren runs a `command` as `/bin/sh -c`, and on Debian-based images that shell is dash, which stays at PID 1 and drops SIGTERM. Apps never heard about shutdowns and were killed when `shutdown_timeout` ran out. That included the valkey and memcached addons, so stopping a valkey addon skipped its final snapshot and could lose up to a minute of writes. Miren now passes SIGTERM on to the shell's direct children. ([#1451](https://github.com/mirendev/runtime/pull/1451))

---

## v0.18.0
*2026-11-16*

**Upgrade Notes**
- **Scripts in multi-target apps need an explicit target** - In directories with several targets in `.miren/deploy.toml`, unattended app commands such as `logs` and `env set` now require `-C <target>` or `MIREN_CLUSTER`. Target order no longer selects a default. Deploys without targets also require explicit cluster selection when several clusters are configured, rather than using the global active cluster. Existing command names and deprecated flags remain available during the transition; see [CLI compatibility](./cli-compatibility.md). ([#1419](https://github.com/mirendev/runtime/pull/1419))
- **Back up the new cluster sealing key** - The coordinator now keeps its CA, secret keyring, registration, and other small metadata in etcd, so an etcd snapshot can bring a coordinator back without its original credential files. That metadata is encrypted under a host-only key that Miren generates on first start at `<data-path>/server/cluster-sealing.key` and never sends anywhere. Back it up separately from your snapshots. Without it, a snapshot can't decrypt your secrets, and a restore with a missing or wrong key refuses to start. See [Coordinator metadata](./server-config.md#coordinator-metadata). ([#1349](https://github.com/mirendev/runtime/pull/1349))
- **Re-join runners from before v0.10.0 before upgrading the coordinator** - The coordinator's etcd now checks each runner's certificate name, and a runner only gets to the networking data it needs. Runners that joined before v0.10.0 were issued a shortened certificate name (`runner-` plus the first 8 characters of the runner ID) and keep it through renewals, so their networking may stop after the upgrade. Re-join any such runner with `miren runner remove` and then `miren runner join` with the same runner ID before upgrading the coordinator. To roll back afterward, use the managed rollback, which restores the pre-upgrade etcd snapshot. Swapping in the old binary leaves the new checks on. See [Etcd settings](./server-config.md#etcd). ([#1349](https://github.com/mirendev/runtime/pull/1349))
- **The experimental `distributed` server mode is gone** - Servers always run their own etcd, containerd, BuildKit, VictoriaLogs, and VictoriaMetrics. A server whose config still sets `mode = "distributed"` or any `start_embedded = false` refuses to start and names the setting, so it never comes up on empty stores in place of your data, and `miren upgrade` rolls it back. Leftover external addresses are ignored. Distributed runners are unaffected. See [Embedded components](./server-config.md#embedded-components). ([#1410](https://github.com/mirendev/runtime/pull/1410))
- **`miren debug test load` is gone** - Run [hey](https://github.com/rakyll/hey) instead. Its short flags, like `-n`, `-c`, and `-z`, match the old command's. ([#1434](https://github.com/mirendev/runtime/pull/1434))

**Features**
- **Turn an app off without deleting it** - `miren app disable` scales every service to zero, pauses scheduled tasks, and shows visitors a holding page with a 503. `miren app enable` brings it back as it was. While disabled, the app refuses deploys, rollbacks, and env or config changes, so it comes back exactly as you left it. `miren app run` still works and addons keep running. Anyone who can deploy an app can disable it. See [Disabling an app](./scaling.md#disabling-an-app). Thanks to [@jcasimir](https://github.com/jcasimir) for building it. ([#1431](https://github.com/mirendev/runtime/pull/1431))
- **Deploy apps independently from one monorepo** - Give each service its own `.miren` directory and set `[build] source_root = "../.."` to build from the repository root. Each app keeps its own build, scaling, and deploy targets, and `miren deploy -d services/api` ships just that one. See [Monorepos](./deployment.md#monorepos-independent-deployment-strategies). ([#1412](https://github.com/mirendev/runtime/pull/1412))
- **A loading page for slow cold starts** - When an app takes more than a second and a half to boot, browsers get a Miren loading page that retries on its own instead of a blank wait. API calls, form posts, and assets still wait for the app as before. ([#1422](https://github.com/mirendev/runtime/pull/1422))
- **Workload identity tokens name the service** - Tokens now carry a `service` claim alongside `app`, so an external verifier like GCP workload identity federation can tell an app's services apart. The cluster sets it from the sandbox, and the workload can't choose it. It only separates services when no role can deploy or exec into the app, so check the limits in the docs before relying on it. `sub` is unchanged, so existing trust configs keep working. See [What's in a token](./workload-identity.md#whats-in-a-token). ([#1439](https://github.com/mirendev/runtime/pull/1439))

**Improvements**
- **Previews last a week** - `--ttl` now takes days and weeks (`3d`, `2w`) and defaults to a week, so a preview deployed on Friday is still there Monday. An expired preview's URL shows a page saying so, pointing back to the pull request, instead of a certificate warning. See [TTL and cleanup](./pr-environments.md#ttl-and-cleanup). ([#1401](https://github.com/mirendev/runtime/pull/1401))
- **The CLI follows you between networks** - The CLI remembers which route last reached a cluster and only probes again when that route fails, trying direct first and then Miren Cloud. A laptop that changes networks no longer gets stuck on an unreachable address or relays through Cloud when it doesn't need to. Clusters saved with `via_cloud: true` stay forced through Cloud. Re-add them to get automatic routing. See [Cloud-routed clusters](./miren-cloud/cloud-routed-clusters.md#limits-worth-knowing). ([#1424](https://github.com/mirendev/runtime/pull/1424))
- **`journalctl -p warning` finds miren's warnings** - journald used to file every miren line at info, whatever level it printed. Lines now carry their real priority, and output to journald drops color escapes, so `journalctl -o json` shows plain strings. ([#1405](https://github.com/mirendev/runtime/pull/1405))
- **Servers come back faster after a restart** - The API and ingress no longer wait for BuildKit to start. Builds and deploys open once it's ready. ([#1409](https://github.com/mirendev/runtime/pull/1409))
- **Fewer false alarms at Error** - Crash-looping apps, clients hanging up, lost write races, and pools left over from a deleted app version no longer log at Error, so a healthy cluster's Error output stays meaningful. ([#1381](https://github.com/mirendev/runtime/pull/1381), [#1384](https://github.com/mirendev/runtime/pull/1384), [#1386](https://github.com/mirendev/runtime/pull/1386))
- **Faster `debug sandbox-pool list`, with filters** - Listing pools on a cluster with a few hundred app versions drops from about ten seconds to under one. The command gains `--app` and `--service` filters and an APP column, and addon pools now show the app they belong to. Its JSON output now lists pool summaries rather than raw records. ([#1372](https://github.com/mirendev/runtime/pull/1372), [#1426](https://github.com/mirendev/runtime/pull/1426))
- **See where a slow sandbox start went** - `miren debug saga show` breaks container startup into image lookup, pull, container creation, and task start, and says whether the image was cached. ([#1417](https://github.com/mirendev/runtime/pull/1417))
- **Disk accelerator backups recover from checkpoints** - Accelerator disks now upload checkpoints at detach and hourly while attached, and a restore validates the full log before installing anything. Log uploads also catch up faster after an outage and keep going when one volume is stuck. A refused upload marks the disk blocked so `miren doctor` flags it, with recovery steps in the [disk accelerator](./disk-accelerator.md#recovering-from-a-sequence-gap) docs. Two new operator commands build on this: `miren debug disk adopt` binds a new disk to an existing cloud volume, with `--takeover` to break a lost writer's lease, and `miren debug disk rewind` restores into a new disk as of a point in time. ([#1353](https://github.com/mirendev/runtime/pull/1353), [#1418](https://github.com/mirendev/runtime/pull/1418), [#1423](https://github.com/mirendev/runtime/pull/1423), [#1433](https://github.com/mirendev/runtime/pull/1433), [#1436](https://github.com/mirendev/runtime/pull/1436), [#1440](https://github.com/mirendev/runtime/pull/1440))

**Security**
- **Removed the unused `setHost` app RPC** - Its route writes skipped hostname ownership checks, and it was reachable by workloads running as `app-admin`. Its REST form, `PUT /apps/{app}/host`, is gone too. ([#1378](https://github.com/mirendev/runtime/pull/1378))
- **App-scoped deploy identities see only their own app** - An OIDC deploy identity bound to one app could list every app in the cluster. It now sees only its own. ([#1397](https://github.com/mirendev/runtime/pull/1397), [#1421](https://github.com/mirendev/runtime/pull/1421))
- **CLI commands use permission-checked APIs** - Route, identity provider, sandbox, sandbox pool, addon catalog, version history, and `miren doctor` commands no longer read raw cluster records. Each goes through an API that checks ownership and returns only what the command shows, so provider secrets and app environments stay on the server. An app admin can manage routes it owns but can't claim a hostname that shadows another app's. Against older servers, the CLI falls back to the previous behavior. ([#1367](https://github.com/mirendev/runtime/pull/1367), [#1369](https://github.com/mirendev/runtime/pull/1369), [#1370](https://github.com/mirendev/runtime/pull/1370), [#1371](https://github.com/mirendev/runtime/pull/1371), [#1372](https://github.com/mirendev/runtime/pull/1372), [#1373](https://github.com/mirendev/runtime/pull/1373), [#1374](https://github.com/mirendev/runtime/pull/1374), [#1385](https://github.com/mirendev/runtime/pull/1385))

**Bug Fixes**
- **Upgrades work on clusters using DNS-01 certificates** - On clusters that set `tls.acme_dns_provider`, every upgrade failed its ready check and rolled back, Cloud-scheduled upgrades included, even while the new version was serving every route. The fix is in the server, so an affected cluster can take this release through a normal upgrade. ([#1448](https://github.com/mirendev/runtime/pull/1448))
- **`-C` no longer changes later app commands** - Selecting a cluster applies only to that invocation instead of silently rewriting a per-app cluster pin. Existing pins are ignored but left on disk; `miren cluster switch` changes only the global active cluster. ([#1419](https://github.com/mirendev/runtime/pull/1419))
- **`miren app run` delivers all of a command's output** - It could drop the end of the output and still exit 0, so a script dumping a database got half a dump and was told it succeeded. Output now arrives complete. If a slow client does fall too far behind, the command exits non-zero and points at `miren logs run <id>` for the rest. ([#1391](https://github.com/mirendev/runtime/pull/1391))
- **Idle autoscaled sandboxes scale down** - A sandbox that started but never served a request was invisible to idle detection and could hold capacity forever. Idle time now starts when a sandbox becomes ready. Long-idle sandboxes left over from earlier releases may retire right after upgrading. ([#1411](https://github.com/mirendev/runtime/pull/1411))
- **Upgrades don't trip over a release mid-publish** - Downloads are now checked against the checksum in the release's own version manifest, so one landing while a build is publishing can't pair a new checksum with an old tarball. Server and runner upgrades wait and retry. `miren upgrade` on the CLI and `miren server install` ask you to try again in a minute. ([#1406](https://github.com/mirendev/runtime/pull/1406))
- **Workloads can submit runs** - Workload identities were denied every Runs API call, even as `cluster-admin`. Read roles can now list and get runs, and exec roles can submit and cancel them, each confined to its own app unless it's cluster-wide. `cluster-admin` can also rotate addon credentials. ([#1420](https://github.com/mirendev/runtime/pull/1420))
- **Deleting an app keeps its disks recoverable** - `miren app delete` now soft-deletes the app's disks the same way `miren disk delete` does, so they stay restorable for the retention period. ([#1436](https://github.com/mirendev/runtime/pull/1436))
- **A containerd outage no longer floods the log** - When containerd went away, sandbox exit monitoring retried in a tight loop, logging a warning on every attempt. It now backs off and warns once per outage. ([#1390](https://github.com/mirendev/runtime/pull/1390))
- **Watching a server operation stops on a permission denial** - A denied request no longer looks like a server restarting, so following an upgrade or other operation reports the denial instead of polling until it times out. ([#1415](https://github.com/mirendev/runtime/pull/1415))

---

## v0.17.4
*2026-11-10*

**Bug Fixes**
- **Client certificates can be revoked** - A certificate from `miren auth generate` couldn't be cut off before it expired, so a leaked one stayed good for its whole lifetime. `miren auth revoke <serial>` now makes the cluster refuse a certificate, on the coordinator and on runners, and `miren auth revocation list` shows what's been revoked. The serial can come from the certificate or the audit log, and a revocation can't be undone from the CLI, so check it first. A runner renews its certificate under a new serial, so for a leaked runner certificate also run `miren runner remove` and check the audit log for other serials with that runner's subject. ([#1430](https://github.com/mirendev/runtime/pull/1430))

---

## v0.17.3
*2026-11-04*

**Bug Fixes**
- **Busy autoscaled services keep serving at capacity instead of hanging** - When every sandbox hit its `requests_per_instance` target, requests parked in the activator waiting for a new sandbox, and failed with "no sandbox became available within 120 seconds" even when the sandboxes had room. Once a service reached its maximum of 20 instances, no new sandbox could come, so requests hung until they timed out. Requests now go to the least-loaded sandbox and the pool grows in the background. At the maximum, requests keep spreading across the sandboxes a service has. A response cut off partway, by a client hanging up or a silent stream timing out, also no longer leaks capacity for the life of the sandbox, and a scale-down can no longer overwrite a scale-up that happened at the same moment. ([#1387](https://github.com/mirendev/runtime/pull/1387))
- **Metrics forwarding refuses certificates from the compromised eMudhra intermediates** - vmagent was the last component Miren ships that still verified public certificates on a Go release without the distrust. It sends metrics with a bearer token, so a certificate chained through those intermediates could have captured that token. Miren now ships vmagent v1.155.0, built on Go 1.27.3, with no change to how vmagent behaves. ([#1425](https://github.com/mirendev/runtime/pull/1425))
- **Servers clean up leftover containerd daemons** - If Miren exited without running its stop hooks, after a panic for example, its containerd kept running. Every containerd started after that hung waiting for the lock while the old one kept answering, so a host could quietly run a months-old containerd and collect a stuck daemon for each restart. Miren now stops leftovers before starting its own, and a second server on the same data directory refuses to start. Sandboxes keep running throughout. The first restart on this release cleans up a host that's already in this state. ([#1416](https://github.com/mirendev/runtime/pull/1416))
- **Servers stop promptly instead of stalling on dead connections** - Every upgrade sat idle for about 16 seconds after SIGTERM with public ingress already down, waiting on connections whose peers had gone away. Shutdown now waits only for handlers that are still running, and `miren` CLI commands close their connections when they exit. ([#1408](https://github.com/mirendev/runtime/pull/1408))

---

## v0.17.2
*2026-10-21*

**Bug Fixes**
- **Image builds refuse certificates from the compromised eMudhra intermediates** - v0.17.1 rebuilt Miren on Go 1.26.10 but noted that image builds weren't covered yet, because BuildKit fetches base images with its own TLS stack. Miren now runs BuildKit v0.34.1, which is built on the same fixed Go, so builds get the same protection. Servers replace their BuildKit container on upgrade and keep the build cache. ([#1403](https://github.com/mirendev/runtime/pull/1403))
- **Builds fetch base images only over verified connections** - Miren's BuildKit config told it to reach Docker Hub over plain HTTP. Docker Hub redirected every request to HTTPS, so pulls worked, but each lookup started in the clear, where someone on the network path could answer it with a different image. BuildKit now goes to Docker Hub over HTTPS from the first request. Stack builds (the ones Miren builds for you without a Dockerfile) also pin each base image to a digest Miren resolves itself, so BuildKit only accepts content that matches it. ([#1400](https://github.com/mirendev/runtime/pull/1400))

---

## v0.17.1
*2026-10-20*

**Bug Fixes**
- **Miren refuses certificates from eight compromised eMudhra intermediates** - The private keys of eight eMudhra intermediate certificate authorities were compromised, so whoever holds them can issue a certificate for any site. Miren is now built with Go 1.26.10, which refuses any certificate chain through those intermediates. That covers Miren's own TLS connections, such as image pulls, Miren Cloud, and ACME. Image builds aren't covered yet: BuildKit fetches base images with its own TLS stack, and it gets the same fix once a BuildKit release built on a fixed Go is available. ([#1392](https://github.com/mirendev/runtime/pull/1392))

---

## v0.17.0
*2026-10-15*

**Upgrade Notes**
- **Embedded VictoriaLogs upgrade** - To search every log field, this release upgrades the embedded VictoriaLogs. Its new data lives in a separate `victorialogs-v2` directory, so rolling back to an older release still boots on its own logs. The old `victorialogs` directory keeps its disk space until you delete it, which is safe once you no longer need to roll back. Hosts close to full should check free space before upgrading. See [VictoriaLogs upgrade and rollback](./victorialogs-upgrade.md). ([#1258](https://github.com/mirendev/runtime/pull/1258))

**Features**
- **Previews with their own database** - Set `clone = true` on an addon in `.miren/app.toml` and each preview gets its own copy of the primary's PostgreSQL data, with its own credentials, so it can write freely without touching production. The copy is taken online, with production staying connected throughout. `clone_variant` picks a different variant for the copy, like a shared server for a dedicated primary. Addons without `clone` keep sharing as before. See [PR environments](./pr-environments.md#giving-previews-their-own-database). ([#1327](https://github.com/mirendev/runtime/pull/1327))
- **Elixir and Phoenix without a Dockerfile** - `miren init && miren deploy` now builds a Mix release from `mix.exs`. Phoenix apps get their assets built, including umbrella apps under `apps/`, plus `PHX_SERVER`, a generated `SECRET_KEY_BASE`, and a nudge to set `PHX_HOST`. Phoenix apps with release migrations run them before each deploy goes live, and clustered releases connect only to replicas of the same version, so a rollout never mixes old and new nodes. The Elixir version comes from `build.version`, `.tool-versions`, or `mise.toml`. See [Elixir](./guides/elixir.md). ([#1271](https://github.com/mirendev/runtime/pull/1271), [#1341](https://github.com/mirendev/runtime/pull/1341), [#1350](https://github.com/mirendev/runtime/pull/1350))
- **Private dependencies on every language stack** - `[[build.secrets]]` now reach the dependency install step of every language stack, not just Dockerfile builds. A secret can land as an environment variable (for the `${NPM_TOKEN}` a committed `.npmrc` reads) or a file (a `~/.netrc` for private Git repos over https). A committed `.npmrc` or `bunfig.toml` now applies to the install, so JavaScript apps rebuild their dependency layer once after upgrading. See [Secrets](./secrets.md#automatic-language-builds). ([#1315](https://github.com/mirendev/runtime/pull/1315))
- **Run tasks from Dagster** - The [dagster-miren](https://github.com/mirendev/integrations/tree/main/dagster-miren) adapter runs your Dagster jobs as tasks on Miren. Underneath is a new Runs API for workflow orchestrators: a scheduler submits a finite run of an app's task, pinned to an exact version, can retry the submission without running it twice, and watches it finish. ([#1328](https://github.com/mirendev/runtime/pull/1328))
- **Error pages that belong to your site** - When your app is down or unreachable, visitors now get a page that explains what happened. Operators can replace it cluster-wide, and an app can ship its own from its `static.dir`. API clients still get JSON or plain text. See [Custom error pages](./server-config.md#custom-error-pages) and [Static error pages](./app-toml.md#static-error-pages). ([#1260](https://github.com/mirendev/runtime/pull/1260))
- **Disk accelerator mode you can install** - `miren disk accelerator install <node>` builds accelerator mode's kernel module against that node's kernel inside your cluster and loads it, rebuilding after kernel upgrades. `miren server install --disk-accelerator` turns it on from the first boot. It's experimental, and feedback is welcome. Secure Boot must be off, and Fedora and RHEL need `kernel-devel` installed first. See [Disk accelerator](./disk-accelerator.md). ([#1157](https://github.com/mirendev/runtime/pull/1157), [#1289](https://github.com/mirendev/runtime/pull/1289))
- **Say why you deployed** - `miren deploy -m "..."` records the reason for a deploy, separate from the commit message, and `miren app history` shows it. ([#1259](https://github.com/mirendev/runtime/pull/1259))
- **See who deployed** - `miren app history`, `miren app status`, deploy-lock messages, and `miren server operations` now name the person behind a deploy or upgrade, like `Ada Lovelace (ada@example.com)`. If you parse their JSON, `deployed_by` is now an object (subject, auth method, email, name, and a display string) replacing the `deployed_by` string and `deployed_by_user_name`, and `miren whoami --format json` drops `groups`. ([#1283](https://github.com/mirendev/runtime/pull/1283), [#1319](https://github.com/mirendev/runtime/pull/1319))
- **Query a node's host** - `miren runner query` runs a short, bounded observation on any node in your cluster, the server included (cgroup I/O, CPU, network, and more), and can scope it to one app's sandboxes. It's experimental and limited to cluster operators. See [Host queries](./host-queries.md). ([#1323](https://github.com/mirendev/runtime/pull/1323))

**Improvements**
- **Permission changes reach clusters right away** - Role and group changes in Miren Cloud now apply to your clusters as soon as you make them. A cluster that loses touch with Cloud keeps the permissions it last received and picks up any changes when it reconnects. ([#1314](https://github.com/mirendev/runtime/pull/1314), [#1361](https://github.com/mirendev/runtime/pull/1361))
- **Back up and restore disks from your laptop** - `miren disk backup`, `restore`, `undelete`, and `list-deleted` now run from any client, so you can recover a disk even when its server is gone, and long transfers resume after a dropped connection. `disk backup --cloud` uploads the snapshot without also writing a local copy, and `--data-path` is gone. Restores go into unmounted disks, and a mounted one is refused. The on-host versions live under `miren debug disk`. ([#1156](https://github.com/mirendev/runtime/pull/1156))
- **Search every log field** - `miren logs -g` now matches across all of a log line's fields, not just the message. See the upgrade notes above. ([#1258](https://github.com/mirendev/runtime/pull/1258))
- **Go and Rust builds keep their compiled dependencies** - Go and Rust dependencies now build in a layer keyed on your manifest and lockfile, like the other stacks, so a source edit reuses them however long the builder has been idle. Rust images also leave out `target/`. ([#1304](https://github.com/mirendev/runtime/pull/1304))
- **`miren app status` shows why instances are failing** - Status now shows running and dead counts per service, any crash cooldown, the last exit code, and an excerpt of the failure log. `miren doctor` flags crash-looping apps. ([#1270](https://github.com/mirendev/runtime/pull/1270))
- **Forced shutdowns show up in your app's logs** - When an instance outlives its `shutdown_timeout`, the app's own log now says it was stopped and names the setting to raise. The new [Graceful shutdown](./services.md#graceful-shutdown) section explains why a raised timeout takes effect a deploy later. ([#1300](https://github.com/mirendev/runtime/pull/1300))
- **`miren app run` understands shell syntax** - A single quoted command like `miren app run -- 'echo $HOME | wc -c'` now runs through a shell in the sandbox, with expansion, pipes, and redirects. Multiple arguments still pass through literally. ([#1263](https://github.com/mirendev/runtime/pull/1263))
- **`miren upgrade` offers to use sudo** - On a server or runner host, `miren upgrade` now explains what it needs root for and offers to re-run itself under sudo. ([#1273](https://github.com/mirendev/runtime/pull/1273))
- **CI deploys from pull requests by default** - New CI bindings allow `pull_request` events alongside `push` and `workflow_dispatch`, ready for PR previews. Existing bindings keep their events. For production apps, restrict with `--allowed-events push,workflow_dispatch` or `--allowed-refs`. See [CI deploys](./ci-deploy.md). ([#1325](https://github.com/mirendev/runtime/pull/1325))
- **Request arrival time for your app** - Ingress now sets `X-Request-Start` to when the request reached Miren, in epoch milliseconds, so you can measure routing and queueing time. See [Request start time](./observability.md#request-start-time). ([#1340](https://github.com/mirendev/runtime/pull/1340))
- **Cleaner logs** - Build logs show the app version once, in its own lane, and router logs arrive as structured fields with the query string split out of `path`. The server logs routine repeats (etcd bloat, service rule re-applies) once or at Debug, and failures that belong to your app, like exiting before binding its port, log at Warn, so Error stays meaningful. ([#1339](https://github.com/mirendev/runtime/pull/1339), [#1309](https://github.com/mirendev/runtime/pull/1309), [#1278](https://github.com/mirendev/runtime/pull/1278), [#1284](https://github.com/mirendev/runtime/pull/1284), [#1313](https://github.com/mirendev/runtime/pull/1313))
- **Metrics and trace forwarding** - For clusters [forwarding metrics](./observability.md#managed-application-metrics), every sandbox now gets a Pushgateway-compatible push URL with OTLP beside it, so background workers can send metrics from an unmodified Prometheus client or OpenTelemetry SDK. An app scope keeps a gauge every replica reports, like a row count, as one series. See [Pushing metrics](./observability.md#pushing-metrics). Traces can export with short-lived cluster tokens by setting `telemetry.traces.workload_identity_audience` (see [Trace export](./server-config.md#telemetry-traces)), and forwarding settings now live under one `[telemetry]` section, with `[metrics.remote_write]` still accepted alongside a deprecation warning. ([#1288](https://github.com/mirendev/runtime/pull/1288), [#1292](https://github.com/mirendev/runtime/pull/1292), [#1295](https://github.com/mirendev/runtime/pull/1295))
- **More runtime health in your metrics** - Distributed runners now send their own health series (memory, restarts, build version) along with the coordinator's, and `miren_log_messages_total` counts log lines by level and source so you can alert on error rates. The docs add [saga health](./observability.md#saga-health) metrics and starting-point alert rules. ([#1287](https://github.com/mirendev/runtime/pull/1287), [#1294](https://github.com/mirendev/runtime/pull/1294), [#1307](https://github.com/mirendev/runtime/pull/1307), [#1335](https://github.com/mirendev/runtime/pull/1335))
- **Miren Cloud sees your routes** - Clusters now report their hostnames to Cloud, so it can warn you before enabling Miren Anywhere would affect a custom domain. ([#1320](https://github.com/mirendev/runtime/pull/1320))

**Security**
- **The image registry stays on the private network** - The coordinator's image registry now listens only on the cluster's internal network, and runners reach it over WireGuard, so port 5000 never needs to be open publicly. In a distributed cluster, upgrade the coordinator before its runners. A runner can't pull images until it's upgraded too. See [the upgrade note](./distributed-runners.md). ([#1264](https://github.com/mirendev/runtime/pull/1264))
- **Local telemetry ports require a secret** - The server's loopback metrics and trace ingest ports now accept data only from Miren's own senders, which hold a shared secret, so other processes on the host can't write under the cluster's identity. Expect buildkitd to be recreated once on upgrade. ([#1343](https://github.com/mirendev/runtime/pull/1343))
- **Builds and app containers run on current runc** - Builds now use upstream BuildKit v0.34.0, and containers run on runc v1.5.2 with containerd v2.0.13. These include the November 2025 runc container-escape fixes (CVE-2025-31133, CVE-2025-52565, CVE-2025-52881). Expect buildkitd to be recreated once on upgrade. The build cache carries over. ([#1357](https://github.com/mirendev/runtime/pull/1357))
- **Every RPC dial verifies its server** - When a caller hands the server a capability re-exported from a third node, the server now verifies that node with its normal client TLS config, whatever kind of credential the caller signed in with. The POP tunnel also accepts only ordinary request paths, so every request reaches the sandbox it was meant for. ([#1358](https://github.com/mirendev/runtime/pull/1358))
- **Runner metrics carry their verified identity** - The coordinator now stamps each runner's metrics with the identity it verified, so a runner's series are always its own. ([#1293](https://github.com/mirendev/runtime/pull/1293))

**Bug Fixes**
- **Crash-looping apps back off** - Crash backoff now builds steadily toward its 15-minute cap. The streak holds through periodic resyncs, and failures before an instance reaches running count too, however long they take. ([#1269](https://github.com/mirendev/runtime/pull/1269), [#1318](https://github.com/mirendev/runtime/pull/1318), [#1330](https://github.com/mirendev/runtime/pull/1330))
- **Cloud sync keeps flowing** - Entity sync to Miren Cloud now handles nodes reported twice and old entities without a creation time, and keeps going through both. ([#1296](https://github.com/mirendev/runtime/pull/1296), [#1302](https://github.com/mirendev/runtime/pull/1302), [#1334](https://github.com/mirendev/runtime/pull/1334))
- **Scripts stay under the cloud sign-in limit** - The CLI now caches its cloud login token for every key, so back-to-back commands reuse one sign-in. If a sign-in is ever rate-limited, the message says how long to wait. Expect one fresh sign-in per key after upgrading. ([#1352](https://github.com/mirendev/runtime/pull/1352))
- **Requests get their full timeout on reused connections** - Each request to your app now gets its whole timeout budget, including over a pooled connection. ([#1351](https://github.com/mirendev/runtime/pull/1351))
- **Deploys ride out a briefly missing image layer** - When a registry momentarily reports an image layer as missing, deploys and builds now retry the pull a few times and carry on. ([#1346](https://github.com/mirendev/runtime/pull/1346))
- **Previews and production keep their instances apart** - Preview and production deploys each get their own instance pools, and scaling a preview down is treated as a normal scale-down. ([#1329](https://github.com/mirendev/runtime/pull/1329))
- **Production disks stay with production** - Ephemeral deploys with a disk, including one supplied by an addon, are now refused before they replace anything, so a preview never mounts production's disk. Visitors to an existing disk-backed preview get a page saying how to fix it: delete the preview or redeploy it without a disk. Production disks are unaffected. ([#1329](https://github.com/mirendev/runtime/pull/1329))
- **Draining instances ride through a server restart** - An old instance draining after a deploy now carries on through a server restart with its original deadline, and its logs keep flowing. ([#1301](https://github.com/mirendev/runtime/pull/1301))
- **Stuck cleanups wait for you** - Rollback steps, like removing a half-created instance, now retry with the inputs they need. Failures show in `miren debug saga show`, and a step that keeps failing pauses until you run `miren debug saga abandon`. ([#1303](https://github.com/mirendev/runtime/pull/1303), [#1316](https://github.com/mirendev/runtime/pull/1316))
- **Interrupted shared database setup resumes** - A shared PostgreSQL or MySQL provision that gets interrupted now picks up where it stopped, keeping its server. ([#1326](https://github.com/mirendev/runtime/pull/1326))
- **Secret key rotation fails safe** - Key rotation now records itself before switching the live keyring, so a rotation that fails to save leaves secrets on the original key. ([#1324](https://github.com/mirendev/runtime/pull/1324))
- **Sinatra apps build as Sinatra** - Gem detection now matches gem names exactly, so a Sinatra app gets its own build and start command even with a commented-out `rails` or a gem like `rails-html-sanitizer`. ([#1305](https://github.com/mirendev/runtime/pull/1305))
- **Go apps with a frontend build** - Go apps with a `package.json` now build. ([#1315](https://github.com/mirendev/runtime/pull/1315))
- **Disk log uploads keep going** - Each disk's log uploads continue past a cleanup that fails. `miren debug disk backup --cloud` also closes its snapshot before uploading. ([#1276](https://github.com/mirendev/runtime/pull/1276), [#1277](https://github.com/mirendev/runtime/pull/1277))
- **CI binding IDs work as shown** - `miren auth ci add` and `list` show bare IDs, and removing a binding works with the bare or the older prefixed form. ([#1261](https://github.com/mirendev/runtime/pull/1261))
- **`miren debug entity` keeps creation times** - File-based `debug entity` commands now preserve each entity's creation time. ([#1337](https://github.com/mirendev/runtime/pull/1337))
- **The server's build time is really UTC** - `miren version --server` now reports its build time in UTC. ([#1272](https://github.com/mirendev/runtime/pull/1272))

---

## v0.16.2
*2026-09-29*

**Bug Fixes**
- **Servers named with `--dns-names` get a real certificate again** - Since v0.16.0, a server started with `--dns-names` under `tls-autoprovision` served the self-signed fallback certificate for its own hostname unless a route named that host exactly, a side effect of the wildcard certificate change. That also broke anything verifying the cluster's workload identity tokens, which fetch their keys from that hostname. `--dns-names` hosts now get their certificate without a route, and with a DNS-01 provider the workload identity issuer's name does too. If you can't upgrade yet, an exact route brings the certificate back: `miren route set <host> <app>`, then `miren route down <host>` if the route shouldn't serve anything. See [TLS](./tls.md#tls-settings-reference). ([#1281](https://github.com/mirendev/runtime/pull/1281))

---

## v0.16.1
*2026-09-24*

**Bug Fixes**
- **Cloud stays in sync after a server restart** - On v0.16.0, restarting a server connected to Miren Cloud (a reboot, a crash, a manual restart) could freeze cloud's view of the cluster for up to a day while the server log repeated `entity sync stream interrupted` warnings. Sync now carries on after a restart, and a rejection it can't get past retries once a minute instead of every second. ([#1262](https://github.com/mirendev/runtime/pull/1262))

---

## v0.16.0
*2026-09-22*

**Breaking Changes**
- **Wildcard subdomains need a TLS check to get certificates** - A wildcard route used to get a Let's Encrypt certificate for any subdomain a client named, and scanners noticed: one cluster had issued more than 500 certificates for names nothing served. A name that isn't itself a route now gets a real certificate only when a live ephemeral deploy has that label, or when the route's app vouches for it through a TLS check (`miren route tls-check '*.example.com' /tls-check`). Everything else gets the fallback certificate. If you serve tenants off a wildcard route, add a check endpoint that answers `200` for the names you serve, or an exact route for each. Preview deploys need nothing new. ([#1256](https://github.com/mirendev/runtime/pull/1256))

**Features**
- **Your apps and deploys in Miren Cloud** - Until now the Miren Cloud dashboard knew little more than how many workloads a cluster ran. Registered clusters on v0.16.0 now report their apps, versions, deploys, and runners to Cloud. The dashboard's new Apps view shows each app's health and running version, and its deploy history with the commit, branch, and person behind every deploy. Each cluster page gets an apps section and a list of its runners. Cloud keeps deploy history after the cluster prunes its own copy, so nothing is lost to the new local retention limit. Clusters on earlier releases don't report apps, and the dashboard tells you to upgrade them. ([#1218](https://github.com/mirendev/runtime/pull/1218), [#1230](https://github.com/mirendev/runtime/pull/1230), [#1239](https://github.com/mirendev/runtime/pull/1239))
- **Upgrade from Miren Cloud** - A cluster's page in Miren Cloud now shows when a newer release is out and upgrades the cluster with one click, running the same verified, roll-back-on-failure upgrade as `sudo miren upgrade` and following it through the restart. Automatic upgrades are there too, off until you turn them on: pick the Stable channel, which takes a release once it has proven out (usually about a week after it ships), or Latest, plus a maintenance window. Organization admins can send the outcome of every upgrade to Slack. Clusters need v0.16.0 to be upgraded from Cloud, so the upgrade to this release is the last one done by hand. See [Upgrades from Miren Cloud](./miren-cloud/upgrades.md). ([#1218](https://github.com/mirendev/runtime/pull/1218))
- **Upgrades you can walk away from, for the whole cluster** - `sudo miren upgrade` now runs as a durable operation on the host, so a dropped SSH session no longer leaves it in an unknown state. It succeeds only when a new server process reports ready on the target build, and otherwise rolls back to the previous binary and an etcd snapshot taken just before the restart. Then it upgrades your runners one at a time, stopping if the first one fails, and brings your CLI onto the same build. `miren cluster restart` and `miren cluster upgrade` do the same from any client, including for Docker installs, and `miren server operations list|show` shows what ran. For this one release, each runner needs its own `sudo miren upgrade` before the coordinator can manage it. ([#1216](https://github.com/mirendev/runtime/pull/1216), [#1217](https://github.com/mirendev/runtime/pull/1217), [#1218](https://github.com/mirendev/runtime/pull/1218), [#1238](https://github.com/mirendev/runtime/pull/1238), [#1242](https://github.com/mirendev/runtime/pull/1242))
- **Serve static sites straight from ingress** - Set `static.dir` in `app.toml` and ingress serves those files directly, with no running sandbox. A site whose files are already in the repo doesn't need an image either. See [Static sites & SPAs](./guides/static.md). ([#1251](https://github.com/mirendev/runtime/pull/1251))
- **Deploy targets checked into the repo** - `.miren/deploy.toml` names the clusters an app deploys to, so `miren deploy staging` picks one without `-C`. Targets resolve by Miren Cloud cluster ID, so the file works for teammates with different local cluster names. Manage it with `miren deploy target`. ([#1234](https://github.com/mirendev/runtime/pull/1234))

**Improvements**
- **Memory protection for the server process** - The server now runs under a memory limit of a quarter of the machine's RAM (at least 2 GB). If it ever grows past that, the kernel restarts it rather than letting it compete with the rest of the host, and `miren logs system` notes the restart on the next boot. Apps and addon databases run outside the limit and keep running through a restart. Existing installs pick it up on their next upgrade. If you set a memory limit by hand in `/etc/systemd/system/miren.service`, move it to `sudo systemctl edit miren`, or the managed limit will override it. See [Troubleshooting](./troubleshooting.md#the-server-restarted-on-its-own). ([#1210](https://github.com/mirendev/runtime/pull/1210))
- **`miren deploy` output you can script against** - Piped deploy output was full of escape codes and replayed every build step, and the version was buried in a sentence. Non-terminal output is now plain lines ending in `Version: <id>`. `--format json` prints one result document, `--format jsonl` streams the whole deploy as events, and `--quiet` drops the progress. ([#1194](https://github.com/mirendev/runtime/pull/1194))
- **Deploys wait for their addons** - A deploy used to move on while its addon was still provisioning, so deploy tasks ran without `DATABASE_URL` and the health check timed out. Deploys now wait for each addon to become active and fail with the reason if it errors. `miren addon list` gains a STATUS column. ([#1190](https://github.com/mirendev/runtime/pull/1190))
- **Know which versions you're running** - `miren version --server` shows CLI and server side by side, and `miren doctor` warns when either is behind the latest release, with the command to fix it. The `doctor config|server|auth` subcommands are gone; plain `miren doctor` covers them. ([#1212](https://github.com/mirendev/runtime/pull/1212), [#1244](https://github.com/mirendev/runtime/pull/1244))
- **App usage over any window** - `miren top --apps` only counted sandboxes alive right now, so last week's usage for an app redeployed Tuesday only covered since Tuesday. It now reads the metrics store, which keeps a month of samples. `--series` adds a time series and `--contributors` breaks the total down per sandbox, including ones that are gone. ([#1215](https://github.com/mirendev/runtime/pull/1215))
- **Runtime health metrics ship with your app metrics** - If you send managed app metrics to a Remote Write destination, Miren's own operational metrics (control process memory and goroutines, etcd health, host usage, restarts, build version) now go with them. No new config. ([#1211](https://github.com/mirendev/runtime/pull/1211), [#1250](https://github.com/mirendev/runtime/pull/1250))
- **Upgrades bring containerd and runc along** - Upgrades kept only the `miren` binary from the release bundle, so a host stayed on the containerd and runc it was installed with. They now install the whole bundle, starting with the upgrade after this one. ([#1237](https://github.com/mirendev/runtime/pull/1237))
- **Image pull failures show up in `miren logs`** - A node that couldn't pull an image left a crash-looped deploy with no logs, and the reason only in that node's journal. It now shows up in `miren logs` and the failed deploy's output. ([#1196](https://github.com/mirendev/runtime/pull/1196))
- **Typos get a suggestion** - An unknown command or flag now names the word at fault and suggests the closest match, instead of `unexpected arguments: [lst]`. ([#1209](https://github.com/mirendev/runtime/pull/1209))
- **Deleted apps' images get cleaned up** - Images from deleted apps were never garbage collected. They're now reclaimed after 24 hours, including ones already on existing servers. ([#1224](https://github.com/mirendev/runtime/pull/1224))
- **Deployment history is bounded** - Each app now keeps its last 25 deployment records plus anything from the past 30 days, configurable under [`[deployment]`](./server-config.md#deployment). Registered clusters only prune what Miren Cloud already holds. ([#1230](https://github.com/mirendev/runtime/pull/1230))
- **Container installs match the CLI's version** - `miren server container install` defaulted to the `:latest` image. It now installs the CLI's own version, and `--version` picks another. ([#1195](https://github.com/mirendev/runtime/pull/1195))
- **The Linux binary is fully static** - It now runs on NixOS, Alpine, and other musl hosts. ([#1223](https://github.com/mirendev/runtime/pull/1223))
- **Deploys from jj workspaces record their commit** - Deploys from a jj repo without a colocated `.git` recorded no commit, branch, or author, and shipped `.jj` in the build context. Both fixed. ([#1213](https://github.com/mirendev/runtime/pull/1213))

**Security**
- **Ingress auth cookies keep their `Secure` flag** - Concurrent http and https requests through ingress auth could flip each other's `Secure` flag, and a client could strip it by sending `X-Forwarded-Proto: http` over TLS. Forwarded-scheme headers are now trusted only in `behind-proxy-http` mode. Cookie contents were encrypted throughout. ([#1245](https://github.com/mirendev/runtime/pull/1245), [#1247](https://github.com/mirendev/runtime/pull/1247))

**Bug Fixes**
- **`miren app run` returns when the command finishes** - Attached runs used to hang for up to a minute after the command exited. ([#1206](https://github.com/mirendev/runtime/pull/1206))
- **Services with UDP ports become healthy** - A service declaring a UDP port was killed on every deploy because the boot check only saw TCP listeners. Thanks [@veganstraightedge](https://github.com/veganstraightedge)! ([#1254](https://github.com/mirendev/runtime/pull/1254))
- **`miren env set` keeps commas in values** - `-e KEY=a,b,c` set three variables instead of one. It also accepts bare `KEY=VALUE` arguments now. ([#1197](https://github.com/mirendev/runtime/pull/1197))
- **Uploads survive a file growing mid-deploy** - A file being written during the upload, like a log or the deploy's own redirected output, failed the deploy with `archive/tar: write too long`. ([#1194](https://github.com/mirendev/runtime/pull/1194))
- **Downloaded CLIs report their real version** - Standalone CLI binaries since v0.14.0 reported `HEAD:<sha>` as their version. ([#1207](https://github.com/mirendev/runtime/pull/1207))
- **Long-lived sandboxes recover workload identity** - A sandbox that lost its token registration got `403 invalid token` until restarted. It now recovers on its next retry. ([#1255](https://github.com/mirendev/runtime/pull/1255))
- **The server starts after a crash mid-shutdown** - A leftover containerd task record could stop etcd or buildkit from starting on every later boot. ([#1228](https://github.com/mirendev/runtime/pull/1228))
- **Old `/usr/local/bin/miren` launchers get repaired** - A host whose launcher predated the managed symlink kept an old CLI through every upgrade. Startup now fixes the link. ([#1246](https://github.com/mirendev/runtime/pull/1246))
- **Build traces reach HTTP-only OTLP collectors** - With `OTEL_EXPORTER_OTLP_ENDPOINT` set, buildkit tried gRPC and every build's spans were dropped. ([#1248](https://github.com/mirendev/runtime/pull/1248))
- **`miren server install` works without `HOME`** - Under cloud-init it finished the install but failed to write the local client config. ([#1252](https://github.com/mirendev/runtime/pull/1252))

---

## v0.15.2
*2026-09-16*

**Bug Fixes**
- **Bundled services keep logging after a server restart** - When Miren adopted an existing etcd, VictoriaMetrics, or VictoriaLogs process after an unclean exit, it did not reattach readers to the process's stdout and stderr pipes. Enough output could fill a pipe and block the service indefinitely. Adoption now resumes draining both streams, and the etcd maintenance loop bounds its health check so a wedged etcd shows up as a warning in the logs instead of the loop going silent. ([#1232](https://github.com/mirendev/runtime/pull/1232))
- **Streaming RPC callbacks no longer panic when their stream tears** - A streaming call that ended between a frame's header and its payload handed the receiving callback a nil value, which crashed the server from inside the entity index watcher. Streaming callbacks now treat a frame with no value as the stream closing and reconnect through their normal path. ([#1233](https://github.com/mirendev/runtime/pull/1233))

---

## v0.15.1
*2026-09-11*

**Bug Fixes**
- **Stop control-plane memory growth during watch resyncs** - Periodic controller watches left streaming connections alive after each resync, accumulating goroutines and memory until the host could run out. Streaming calls now close their connections when they finish, and closed connections and sessions are released from bookkeeping. This patch keeps v0.15's transport protocol and QUIC version. ([#1202](https://github.com/mirendev/runtime/pull/1202))

---

## v0.15.0
*2026-09-09*

**Breaking Changes**
- **`post_import` is no longer a valid app.toml field** - It was still parsed and validated, but nothing in the runtime read it, and the docs stopped mentioning it a while back. Because unknown keys are a parse error, an `app.toml` that still carries a `post_import` line now fails validation rather than being ignored. Delete the line; if you need work to run on deploy, use a [deploy task](./tasks.md). ([#1091](https://github.com/mirendev/runtime/pull/1091))
- **`miren app history` drops `--status` and `--hide-failed`** - Their mixed attempt/serving semantics interacted badly with `--limit`, so the results weren't reliable. Use `--all --format json` and filter downstream; the RPC-level filter stays for compatibility. ([#1111](https://github.com/mirendev/runtime/pull/1111))

**Security**
- **`miren sandbox list --json` no longer prints resolved secrets** - It printed raw sandbox entities, which include the resolved container environment. Listing now goes through its own RPC with an allowlisted response, and both table and JSON output use it. A new CLI falls back to raw entities only when it can tell the server is too old to have the new call. ([#1154](https://github.com/mirendev/runtime/pull/1154))

**Features**
- **See what's using your cluster's CPU and memory** - Diagnosing a busy cluster meant listing sandboxes, then dialing runners one at a time for a raw dump of lifetime counters, with nothing aggregated and no way to tell an app's load from Miren's own. `miren top` lists sandboxes busiest-first, `--apps` totals each app across everything it owns, and `--nodes` shows which machine is hot and how much of that is platform overhead. Every runner already ships its metrics to one store, so the view covers the whole cluster and can look back in time: `--since 1h --aggregate max` finds the spike that paged you an hour ago. `miren sandbox inspect` picks up from there with what one sandbox runs, how it exited, and whether its pool has stopped replacing it. ([#1153](https://github.com/mirendev/runtime/pull/1153))
- **Route a hostname to a service other than `web`** - An HTTP route always reached the app's `web` service, so an app with a separately named API or dashboard service had no way to put a hostname in front of it. `miren route set <host> <app> --service api` now selects any HTTP-capable named service; leaving the flag off still means `web`. ([#1095](https://github.com/mirendev/runtime/pull/1095))
- **Unattended cluster enrollment** - Registering a cluster meant a human approving in a browser, which doesn't work for a machine booting itself from cloud-init. `miren server install --enroll-token <token>` takes a single-use token from Miren Cloud and saves an approved registration in one shot. A token cloud rejects is terminal on purpose, so an unattended machine doesn't sit waiting for an approval nobody knows to give. ([#1102](https://github.com/mirendev/runtime/pull/1102))
- **Scriptable `miren cluster add`** - Scripting `miren cluster add` meant passing `--address` yourself, which skipped the useful part: trying each address the cluster advertises, asking Miren Cloud to relay when none answer, and saving the cluster's certificate to check later connections against. `--cluster prod` on its own now does all of that, `miren cluster available` lists the names, and `--format json` reports the outcome with a code you can branch on. ([#1118](https://github.com/mirendev/runtime/pull/1118))
- **Managed application metrics** - A service can opt into managed metrics without exposing its endpoint publicly. The coordinator finds each running sandbox, scrapes it privately, and sends samples to your Prometheus Remote Write destination with Miren's own app, version, service, sandbox, runner, and cluster labels attached. Scrape and delivery failures show up in `miren logs system vmagent`. ([#1087](https://github.com/mirendev/runtime/pull/1087))

**Improvements**
- **Less config when bringing your own image** - Running software someone else packaged meant repeating what the image already knew: a wrapper Dockerfile to clear an entrypoint, a `command` to put it back, a `port` the image already declared. `services.web.image` is now a complete build source on its own, inheriting the image's entrypoint, working directory, and single exposed TCP port, and pinning the deploy by digest. Set `args` to keep the image's `ENTRYPOINT` with a different `CMD`, and `app status` names where a version came from. Explicit config still wins. ([#1090](https://github.com/mirendev/runtime/pull/1090), [#1099](https://github.com/mirendev/runtime/pull/1099), [#1108](https://github.com/mirendev/runtime/pull/1108), [#1110](https://github.com/mirendev/runtime/pull/1110), [#1106](https://github.com/mirendev/runtime/pull/1106))
- **Builds keep running when the CLI goes away** - Cancellation rode on the CLI's RPC connection, so closing a terminal stopped the build, and `miren deploy cancel` worked only because the initiating CLI noticed and cancelled locally. The server-owned deployment record is the control plane now, so a build outlives the CLI that started it, and Ctrl-C writes an explicit cancellation that unwinds cleanly. ([#1112](https://github.com/mirendev/runtime/pull/1112), [#1094](https://github.com/mirendev/runtime/pull/1094))
- **One deployment shows as active** - Legacy rows kept an `active` status after another deploy took over, so `miren app history` could show several active deployments at once even though the app served one. The app's serving pointer decides now; everything else reads `succeeded`. ([#1111](https://github.com/mirendev/runtime/pull/1111))
- **`miren app runs` is easier to scan** - Runs now show short ids the way `app history` and `app status` already do, and sort by start time, newest first. The old sort pulled failures to the front, so the position of the run you just triggered depended on how unrelated older runs ended. `--format json` still emits full ids. ([#1092](https://github.com/mirendev/runtime/pull/1092))
- **Finished sagas no longer hold up startup** - A saga is saved on every status change, and the entity index kept the old value each time, so an execution stayed listed under every status it had passed through. Recovery then read the whole set to find the few it owned, which on a 4 GB host could stall startup before ingress came up. The backlog is now swept in the background, and recovery and retention read a page at a time. ([#1166](https://github.com/mirendev/runtime/pull/1166), [#1167](https://github.com/mirendev/runtime/pull/1167))
- **Builds resolve DNS through Miren's own resolver** - v0.14 stopped the builder hardcoding public DNS, but a host using the systemd-resolved stub (`nameserver 127.0.0.53`) still ended up on `8.8.8.8`, because BuildKit strips loopback nameservers and substitutes its own. Builds now point at Miren's bridge resolver, which already serves sandboxes and forwards to the host's real upstream. ([#1103](https://github.com/mirendev/runtime/pull/1103))
- **Sandbox DNS failures say what happened** - A failed lookup returned a bare SERVFAIL, and glibc could spend ten seconds waiting for it. Resolvers now work within one 1.5-second budget for the whole request and log the query, client, transport, and upstream that failed. The bridge resolver serves UDP and TCP on both IPv4 and IPv6, and retries a truncated reply over TCP. ([#1115](https://github.com/mirendev/runtime/pull/1115))
- **Server components start in parallel when they can** - Startup was one long ordered function, with dependencies expressed through line placement and sleeps. Coordinators and runners now start independent components at the same time and wait only where something genuinely depends on something else, with shutdown following the same order in reverse. Distributed runners work the same way. ([#1100](https://github.com/mirendev/runtime/pull/1100), [#1158](https://github.com/mirendev/runtime/pull/1158), [#1161](https://github.com/mirendev/runtime/pull/1161))

**Bug Fixes**
- **BuildKit restarts cleanly** - Stopping Miren while BuildKit was still shutting down could leave containerd's task behind, and the next boot would fail with `task miren-buildkit: already exists`. Evicting that task is a precondition for startup now, and cleanup waits for the process to exit before deleting it. ([#1148](https://github.com/mirendev/runtime/pull/1148))
- **Idle apps stay idle** - The deployment launcher treated a reused pool at zero instances as a fresh deploy, so the minutely resync kept cold-starting scale-to-zero autoscale apps and waiting for them to become ready. Scale-to-zero pools now stay drained unless the pool is actually moving to a new version. ([#1150](https://github.com/mirendev/runtime/pull/1150))
- **Deploys don't wait on a removed node** - A disk-aware deploy could stall when a historical, diskless sandbox stayed STOPPED on a node that no longer existed, because each resync rewrote the decommissioned pool and waited out the same timeout. Terminal sandboxes whose node is gone are now collected, so old records stop holding pools open. ([#1162](https://github.com/mirendev/runtime/pull/1162))
- **Routine client disconnects stop printing stack dumps** - The reverse proxy uses an abort signal as ordinary control flow when a response stream can't continue, and httpingress logged every recovered panic before passing it back, so a client hanging up mid-response appeared as an Error-level stack dump. ([#1138](https://github.com/mirendev/runtime/pull/1138))
- **Requests to addon-backed services stop timing out** - An app with a `[addons.miren-postgresql]` addon could deploy and report healthy while every request touching the database hung at the ingress. On kernels built without `CONFIG_NFT_OBJREF`, the named traffic counter in every service chain was rejected, which threw out the whole batch of rules, and our cache then recorded rules the kernel never took, so the next pass saw nothing to do. Service chains now use an anonymous counter, which works on every kernel, and a rejected batch clears the cache. One visible change: the counter is per service and resets on the periodic rebuild, so it reads as a rolling window rather than a running total. ([#1165](https://github.com/mirendev/runtime/pull/1165), [#1180](https://github.com/mirendev/runtime/pull/1180))
- **HTTP metrics no longer grow without bound** - The ingress kept a counter for every distinct URL path it ever served and never evicted one, so an app with IDs in its routes, or a client walking random URLs, grew the server's memory and its metrics series indefinitely. In one v0.14.0 profile those counters were most of the live heap. Paths are now capped at 100 tracked entries per node, with the rest counted under `other`, and the busiest paths earn their slots over time rather than first-come. `miren app status` reads its top-paths view from those counters directly, so per-path error rates and latencies stay consistent with each other. ([#1188](https://github.com/mirendev/runtime/pull/1188))
- **Stuck saga records from older versions get cleared** - Some of the runtime's internal workflow records (sagas) written by older versions could never finish and never be deleted: a retry finds its earlier attempt by name, but one with a generated name has nobody left who can name it, and retention only removes finished work. Each one stayed in the store forever and every recovery pass paid to read it; one pre-upgrade snapshot held nearly 20,000 for a single addon. A background sweep now marks anything untouched for seven days as failed, which lets the existing rules retry or reap it. Setting `saga.retention_period` to 0 still means leave saga records alone, and now stops this sweep too. ([#1185](https://github.com/mirendev/runtime/pull/1185))
- **Controllers don't drop or replay stale work under load** - A busy controller queued whole event snapshots in a bounded channel, so it could act on stale state, drop an event, or sit waiting for another change after a transient failure. Each entity now gets one queue entry, is re-read immediately before reconciling, and retries on its own bounded schedule. ([#1164](https://github.com/mirendev/runtime/pull/1164))
- **A slow-starting image isn't torn down once its port is up** - The port wait raced its success signal against its deadline, so a sandbox could occasionally be marked dead with `nothing is listening on :N` just as the port came up. The wait re-checks before reporting a timeout. The next pool retry usually recovered, so this showed up as an intermittent boot failure. ([#1133](https://github.com/mirendev/runtime/pull/1133))
- **`miren login` waits out a transient outage** - The device-login poll treated any non-JSON response from the token endpoint as fatal, so a proxy returning a 502 HTML page during a brief outage ended the login with `failed to parse response: invalid character '<'`. A non-200 response keeps polling within the existing ten-minute window; a 200 with a non-JSON body is still an error. ([#1136](https://github.com/mirendev/runtime/pull/1136))
- **A failed disk restore doesn't leave a volume behind** - Cleanup deleted the disk entity directly, which skips the path that reaps its volume, so a restore that failed partway could leave the volume behind along with its mount and, where cloud is configured, a volume on the cloud side. Restore now orders its writes so a failure leaves nothing, and cleanup goes through the normal deletion path. ([#1132](https://github.com/mirendev/runtime/pull/1132))
- **Streaming RPCs reconnect after a server disappears** - A watch could stop reconnecting for the life of the process when the remote went away mid-handshake: the caller's cancellation never reached the wait for HTTP/3 settings, so the retry loop had nothing to retry on. Both phases of the dial are bounded by the caller's context now. ([#1119](https://github.com/mirendev/runtime/pull/1119), [#1143](https://github.com/mirendev/runtime/pull/1143))

---

## v0.14.0
*2026-08-27*

**Features**
- **Secrets** - Store credentials in a built-in cluster backend with `miren secret`, then reference them from `app.toml` or `miren env set --backend cluster --ref db/url`. Values are encrypted at rest and materialized into the container without being written to config or etcd. References pin to a version so rollbacks restore the old value. Dockerfile builds can also consume declared `[[build.secrets]]` through BuildKit secret mounts, keeping them out of image layers and logs. See the [secrets guide](./secrets.md). ([#1027](https://github.com/mirendev/runtime/pull/1027), [#1028](https://github.com/mirendev/runtime/pull/1028), [#1031](https://github.com/mirendev/runtime/pull/1031), [#1078](https://github.com/mirendev/runtime/pull/1078))
- **App Tasks** - Declare an entry under `tasks` like `[tasks.migrate]` to create a command and trigger to run work on deploy, on a systemd-calendar schedule, or by hand. Deploy tasks gate the version flip on success. Runs keep durable exit codes and logs, and `miren app runs` lets you inspect or reattach to them. Task-only apps can set `web = false`. See the [tasks guide](./tasks.md). ([#1019](https://github.com/mirendev/runtime/pull/1019), [#1043](https://github.com/mirendev/runtime/pull/1043), [#1045](https://github.com/mirendev/runtime/pull/1045), [#1080](https://github.com/mirendev/runtime/pull/1080))
- **Call the cluster API from inside your app** - Sandboxed code can now call the cluster API using its workload identity. `miren` works inside a container with no setup, under an app-scoped read-only role by default. Set `workload_role` in `app.toml` for another app role, or use `m app set-workload-role` for a cluster-wide role. See the [in-cluster API guide](./in-cluster-api.md). ([#1018](https://github.com/mirendev/runtime/pull/1018))
- **SQLite as an addon** - Add `[addons.miren-sqlite]` to give an app a SQLite database in its own container, replicated to the coordinator and restored when the app moves to a new node. Apps read `DATABASE_URL`, and Miren requires each service using the single-writer database to run one fixed instance. This one's early, so kick the tires and tell us what breaks. ([#1051](https://github.com/mirendev/runtime/pull/1051))
- **Per-route request timeouts** - One slow route used to be everyone's problem: to keep a long-poll or a streaming endpoint from getting cut off, you had to raise the cluster-wide request timeout for every app. Now a route carries its own: `miren route timeout longpoll.example.com 10m`, or `--clear` to fall back to the cluster default. ([#1057](https://github.com/mirendev/runtime/pull/1057))
- **Maintenance mode for routes** - `miren route down app.example.com --reason "Upgrading the database"` takes a hostname out of service and shows visitors a holding page. It returns a 503 with an optional `Retry-After`, while the app keeps running for commands and one-shot migrations. `miren route up` restores traffic. See the [maintenance mode guide](./maintenance-mode.md). ([#1066](https://github.com/mirendev/runtime/pull/1066))
- **Reach a cluster behind NAT through Miren Cloud** - A cluster behind NAT or on a home network — anything without a public route — was awkward to run `miren` against. Now you can reach it over the authenticated connection it already holds up to Miren Cloud: `miren cluster add --via-cloud`. Your credentials ride end-to-end inside the request; cloud only relays the bytes and can't read them. ([#979](https://github.com/mirendev/runtime/pull/979), [#1056](https://github.com/mirendev/runtime/pull/1056))
- **Back up disks to Miren Cloud** - Disks with `provider = "miren"` can now back up to Miren Cloud. Universal-mode disks take an on-demand snapshot with `miren disk backup --cloud` (not automatic — reading a live-mounted disk isn't crash-consistent, so you pick the moment). Accelerator-mode continuous backup, which had a bug that kept it from ever working, now works. ([#1049](https://github.com/mirendev/runtime/pull/1049))
- **Disconnect a cluster from Miren Cloud** - `miren server unregister` is the clean inverse of `register`: it revokes the cluster's cloud credentials, clears the local registration, and restarts. Pass `--local-only` to forget it locally without contacting cloud. ([#1021](https://github.com/mirendev/runtime/pull/1021))
- **Move where workload identity is anchored** - New clusters now anchor workload-identity token issuance at miren.cloud by default — cloud serves the public discovery endpoint on the cluster's behalf, while the signing key never leaves your box. Existing clusters move with `miren server identity-anchor cloud` (or `cluster` to go back), and tokens issued mid-switch keep working through an overlap window. ([#1052](https://github.com/mirendev/runtime/pull/1052))

**Improvements**
- **Builds and sandbox startup survive a restart** - Both now use the saga engine by default, journaling each step so a control-plane restart can resume or unwind work instead of stranding it. The previous path remains as an escape hatch for one release: start the server with `--labs -sagas` or `MIREN_LABS=-sagas`. See [Miren Labs](./labs.md). ([#972](https://github.com/mirendev/runtime/pull/972))
- **Next.js builds** - Deploy a Next.js app with no Dockerfile and Miren now detects it, runs `next build`, and serves it with `next start`. Before, an auto-built Next.js app shipped without its compiled output and crashed on boot. ([#980](https://github.com/mirendev/runtime/pull/980))
- **app.toml editor support** - Miren now publishes a JSON Schema for app.toml, so an editor that understands it can validate your config and autocomplete fields as you type. Linked from the app.toml reference. ([#1070](https://github.com/mirendev/runtime/pull/1070), [#1075](https://github.com/mirendev/runtime/pull/1075))
- **`sandbox exec` finds the sandbox for you** - `miren sandbox exec --app myapp -- <cmd>` picks a running sandbox instead of making you list them, find a RUNNING row, and copy an ID. `sandbox list` takes the same `--app`/`--service` filters. ([#1058](https://github.com/mirendev/runtime/pull/1058))
- **Clearer debug output** - `miren debug entity` was rebuilt around readable cards and tables and no longer chokes on large kinds. `miren debug saga` lists saga executions and shows each one's timing, errors, and undo state without decoding base64 by hand. `miren debug etcdctl` talks to the embedded etcd with the endpoint and credentials filled in for you. ([#1030](https://github.com/mirendev/runtime/pull/1030), [#1026](https://github.com/mirendev/runtime/pull/1026), [#1023](https://github.com/mirendev/runtime/pull/1023))
- **A warning when local disks share a directory** - Two `provider = "local"` disks at different mount paths silently pointed at the same host directory. Miren now warns at deploy time and names the paths, before the collision corrupts data. ([#1065](https://github.com/mirendev/runtime/pull/1065), [#1084](https://github.com/mirendev/runtime/pull/1084))
- **`server install` checks its dependencies** - `miren server install` and `miren runner install` now verify `iptables` and `nft` are present and tell you how to install them for your distro, instead of failing quietly at runtime when networking doesn't come up. ([#1067](https://github.com/mirendev/runtime/pull/1067))
- **Finished sagas get cleaned up** - Now that sagas run by default, terminal executions no longer pile up forever — they're swept after 7 days, tunable with `saga.retention_period`. ([#1022](https://github.com/mirendev/runtime/pull/1022))

**Bug Fixes**
- **Addon variables survive rollback and restart** - An addon's variables (like `DATABASE_URL`) were copied into a config version once and never updated, so deploying, rolling back, or restarting an older version handed the app a config with the variable missing — recoverable only by destroying the addon, which dropped the database. Bindings now resolve live, so the variable is always there. ([#1063](https://github.com/mirendev/runtime/pull/1063))
- **Addons recover after a coordinator crash** - Killing a coordinator partway through provisioning an addon left it stuck "provisioning" forever, with the app up but never actually running. Recovery now finishes the job. ([#1048](https://github.com/mirendev/runtime/pull/1048))
- **Disk handoff waits for the old process to let go** - On a disk-backed deploy, a replacement could start against the same local disk while the retiring process still held it — once observed deleting a file its replacement had just written. Miren now waits for the old sandboxes to fully exit first. ([#1077](https://github.com/mirendev/runtime/pull/1077))
- **Rolling back to a specific version works again** - `miren app rollback` to a canonical version ID came back "missing" because the lookup mangled the ID. It now accepts bare, short, and full references. ([#1076](https://github.com/mirendev/runtime/pull/1076))
- **Auto-builds keep the base image's environment** - An app built without a Dockerfile lost every environment variable its base image set, which broke Bun (its recent images move `node` onto a `PATH` the base image sets). Auto-builds now inherit that environment. ([#1079](https://github.com/mirendev/runtime/pull/1079))
- **Builds respect your network's DNS** - The builder hardcoded public DNS servers, so builds on a network with an internal resolver — split-horizon DNS, a private mirror — couldn't resolve internal names. It now uses the host's DNS configuration. ([#1083](https://github.com/mirendev/runtime/pull/1083))
- **Wildcard routes fall back to the active version** - A wildcard route (`*.app.example.com`) read the subdomain as a version label and returned 404 when it wasn't one, so it couldn't serve tenants off your active version. Only wildcard routes now fall back; exact routes stay strict. ([#1068](https://github.com/mirendev/runtime/pull/1068))
- **`cluster add` writes a config that connects** - Adding a cluster by hand wrote an entry with no identity, so the next command failed with a `tls: failed to find any PEM data` error far from the real cause. It now records the credentials from your login, and `cluster remove` can remove the active cluster. ([#1042](https://github.com/mirendev/runtime/pull/1042))
- **Accelerator disk backups keep running** - An accelerator-mode disk stopped backing up the moment it acquired its cloud lease, because of a mismatched volume ID, then retried the rejected upload forever. Fixed. ([#1074](https://github.com/mirendev/runtime/pull/1074))
- **`miren logs` exits without a scary error** - A finished `miren logs` run could print all its records, succeed, and still leave a `stream reset` error on the terminal from a harmless shutdown race. That's gone. ([#1050](https://github.com/mirendev/runtime/pull/1050))
- **Connect notice stays out of piped output** - The "connecting to…" notice went to stderr even when you were piping `--format json 2>&1` into another tool, corrupting the stream. It's now suppressed when the output isn't a terminal. ([#1053](https://github.com/mirendev/runtime/pull/1053))
- **Networking recovers after an etcd compaction** - A per-node lease watch could get stuck after etcd compacted its history, spamming logs and quietly disabling lease-revocation detection until the process restarted. Picked up the upstream flannel fix. ([#1035](https://github.com/mirendev/runtime/pull/1035))

**Documentation**
- **Minimum working examples on every feature page** - Every feature page now opens with a copy-pasteable minimal example, so you can get something working before reading the reference. ([#1046](https://github.com/mirendev/runtime/pull/1046))
- **Raw Markdown for docs pages** - Every docs page is now served as raw Markdown at its `.md` URL, friendlier for agents and LLMs reading the docs. ([#1071](https://github.com/mirendev/runtime/pull/1071))
- **Self-hosting headscale** - A new recipe walks through running headscale (an open-source Tailscale control server) on Miren. ([#1054](https://github.com/mirendev/runtime/pull/1054))

---

## v0.13.0
*2026-08-04*

**Breaking Changes**
- **VictoriaMetrics and VictoriaLogs now listen on loopback only** - Neither authenticates anybody, so reachability was the entire access control. If you were scraping either directly from another host, that stops working. ([#998](https://github.com/mirendev/runtime/pull/998))
- **The cluster-local registry now requires authentication** - A cluster with no hostname used to get no workload identity issuer, and ran an open registry as a result. Every cluster gets an issuer now and the registry is authenticated everywhere; Miren mints the tokens itself, so there's nothing to configure. ([#990](https://github.com/mirendev/runtime/pull/990), [#991](https://github.com/mirendev/runtime/pull/991), [#994](https://github.com/mirendev/runtime/pull/994))

**Features**
- **Distributed runners** - One machine eventually runs out of room, so now you can add another: `miren runner install` joins a node to your coordinator and Miren schedules sandboxes across the cluster, with node-to-node traffic on an encrypted WireGuard overlay. On by default after baking in labs, with `MIREN_LABS=-distributedrunners` as the escape hatch for one release. See the [distributed runners guide](./distributed-runners.md). ([#971](https://github.com/mirendev/runtime/pull/971), [#983](https://github.com/mirendev/runtime/pull/983), [#985](https://github.com/mirendev/runtime/pull/985), [#987](https://github.com/mirendev/runtime/pull/987), [#989](https://github.com/mirendev/runtime/pull/989), [#992](https://github.com/mirendev/runtime/pull/992), [#1008](https://github.com/mirendev/runtime/pull/1008))
- **Running Miren on a Tailscale-only host** - A tailnet-only cluster failed every connection with a bare timeout, because Miren dropped tailnet addresses from what a cluster advertises and sent QUIC handshakes too large for a 1280-MTU link. Both are fixed, and there's a [guide for running on a tailnet](./tailscale.md). ([#1000](https://github.com/mirendev/runtime/pull/1000), [#1001](https://github.com/mirendev/runtime/pull/1001))

**Security**
- **Safer archive extraction for build contexts and releases** - Build contexts reach the extractor before BuildKit can isolate them, and it trusted every archive entry name. Extraction and the release downloader now check containment and refuse to write through existing symlinks. ([#988](https://github.com/mirendev/runtime/pull/988), [#1005](https://github.com/mirendev/runtime/pull/1005))
- **Password-protected routes reject off-site redirects** - The return-path check rejected `//evil.com` but let `/\evil.com` through, which browsers normalize to the same thing and follow off-site. ([#1006](https://github.com/mirendev/runtime/pull/1006))
- **Workload identity subjects are unambiguous** - Subject claims joined labels and values with `:` while still allowing that character inside the values, so two distinct workloads could collapse to one federation identity. ([#1010](https://github.com/mirendev/runtime/pull/1010))

**Improvements**
- **Deployments are tracked by the server** - The CLI used to own the deployment record, so a client that crashed could strand one, and the lock against concurrent deploys was a list-then-create with a 30-minute timeout. The servers own it now, behind a real state machine and a lock two racing deploys cannot both win. ([#975](https://github.com/mirendev/runtime/pull/975))
- **Clearer errors when a cluster is unreachable** - `timeout: no recent network activity` was the answer to nearly every problem, and it usually just meant the server wasn't running. Miren tells "not running", "too old to answer this", and "healthy but doesn't have what you asked for" apart now, and `miren doctor` gives one verdict instead of separate probes that disagree. ([#996](https://github.com/mirendev/runtime/pull/996))
- **Coordinators and runners log less** - Every systemd-installed coordinator ran at Debug indefinitely because `server install` defaulted to `-vv`, and the audit trail spent about half its bytes re-recording unchanged certificate details on every RPC. Daemons start at Info now and those records are deduplicated, cutting a coordinator's output by roughly two thirds. ([#1009](https://github.com/mirendev/runtime/pull/1009))
- **Labs features report their status at startup** - A feature that defaults to on used to say nothing at boot, which is the state an operator most wants confirmed. Every boot now logs where each labs feature ended up, and [Miren Labs](./labs.md) documents the `-` prefix (`MIREN_LABS=-distributedrunners`) that turns one back off. ([#1012](https://github.com/mirendev/runtime/pull/1012))

**Bug Fixes**
- **Deploys keep serving traffic for apps with mixed services** - The shim that keeps legacy local storage mounted probed at the app level but injected a disk into every service, so a stateless web service sitting beside a Valkey service took the drain-then-create deploy path and left a few seconds with nothing listening. ([#997](https://github.com/mirendev/runtime/pull/997))
- **Sandboxes on reused addresses receive workload identity tokens** - The token server maps a caller's source address to an app and never corrected a stale entry, so a sandbox that landed on a recently recycled address got `403 invalid token` for its entire life. ([#1003](https://github.com/mirendev/runtime/pull/1003))
- **Sandbox metrics continue across a restart** - Sandboxes that outlive a restart get adopted, but their cgroup metrics were never re-registered, so CPU and memory stopped at the restart while logs kept flowing and everything looked healthy. ([#999](https://github.com/mirendev/runtime/pull/999))
- **Schema reindexing completes on large clusters** - The reindex was capped by a two-minute startup deadline and restarted from the first entity on every boot, so a large cluster never finished one and entities could stay missing their index entries. It's a resumable background job now. ([#1004](https://github.com/mirendev/runtime/pull/1004))
- **GitHub autodeploy works for renamed and newly created repositories** - GitHub now bakes numeric IDs into the OIDC subject claim, and `miren auth ci add --github` built its match pattern from the owner and repo names, so bindings were inert from the moment you created them. They match on the `repository` claims now. Upgrade servers before CLIs. ([#995](https://github.com/mirendev/runtime/pull/995))
- **Sandbox tokens are released when the sandbox stops** - Token state was released on entity delete, which the normal exit path never reaches, so the refresher kept minting a fresh JWT every 45 minutes for sandboxes that had exited long ago. ([#1002](https://github.com/mirendev/runtime/pull/1002))
- **Disk undelete waits for the volume to mount** - `miren disk undelete` reported the disk provisioned before the runner had mounted the volume, so a lease created in that window stayed failed forever. ([#970](https://github.com/mirendev/runtime/pull/970))

---

## v0.12.1
*2026-07-24*

**Security**
- **Fixed an unauthenticated path traversal in the cluster-local OCI registry** ([GHSA-p37g-hvg3-r6wr](https://github.com/mirendev/runtime/security/advisories/GHSA-p37g-hvg3-r6wr)) - The registry on `:5000` accepted unauthenticated blob uploads and joined the client-supplied digest onto a filesystem path without checking it, so a traversing digest wrote attacker-controlled content anywhere on the host, as root. Paths are now validated before they reach the filesystem, and uploads are verified against the digest they claim. Port 5000 isn't among the inbound ports our firewall docs ask you to open, but it's open to every container on the node by design. Upgrade and restart the server to pick up the fix.

**Improvements**
- **Rotate an addon's credentials with `miren addon rotate`** - Changing a database password meant manual `ALTER` surgery on the running engine and remembering to redeploy everything that connected to it. `miren addon rotate <name>` changes the credential, records the new secret, and redeploys the apps that use it. Covers Valkey, PostgreSQL and MySQL (shared and dedicated), and RabbitMQ, for both the per-app user and the admin credential. Rotations are idempotent and crash-recoverable, and only one runs per addon at a time. ([#948](https://github.com/mirendev/runtime/pull/948), [#952](https://github.com/mirendev/runtime/pull/952), [#953](https://github.com/mirendev/runtime/pull/953), [#956](https://github.com/mirendev/runtime/pull/956))
- **`miren login` stops registering a key every time** - Each login minted a fresh ed25519 keypair and registered it with the cloud, a lot of permanent server-side state for a routine sign-in. Login now keeps the tokens it already receives and renews them in the background. `--persistent-key` opts back into the old behavior, and an identity that already has a key keeps it. Logging out revokes the refresh token, so a copied config stops renewing. ([#968](https://github.com/mirendev/runtime/pull/968))
- **The `miren` on your `$PATH` keeps up with the server** - The install docs put `miren` at `/usr/local/bin/miren`, but `miren server upgrade` only advanced the managed binary, so the CLI you were typing quietly drifted from the server it talked to. `server install` and `server upgrade` now keep that path pointed at the managed release, tracking upgrades and rollbacks on their own. Existing boxes heal on the first upgrade after this ships, and a path something else owns is left alone. ([#969](https://github.com/mirendev/runtime/pull/969))
- **An image with no command runs its own entrypoint** - A Dockerfile build with no service command used to flatten the image's `ENTRYPOINT` and `CMD` into a shell string and run it under `/bin/sh -c`, which is where PID 1 and signal forwarding go subtly wrong. The entrypoint now runs directly in exec form, the way `docker run` behaves. Giving a `command` is unchanged. ([#951](https://github.com/mirendev/runtime/pull/951))

**Bug Fixes**
- **Two addons on the same app both get their variables** - Attach a second addon and only one reached the app. The other went `active` with its variables sitting on the association, but they never appeared in `miren env list` or the running process, so nothing looked wrong until the app 500'd. Both reconciled at once and the second write overwrote the first. Those writes are guarded now, and a losing write retries on top of the winner so the two sets compose. The same guard covers the env-var and configuration paths. ([#954](https://github.com/mirendev/runtime/pull/954), [#957](https://github.com/mirendev/runtime/pull/957))
- **`miren app history` shows deploys from CI** - Deploys from a laptop showed up, deploys through CI didn't, and `miren app versions` told the correct story the whole time. A manual deploy and a CI deploy identify the cluster differently, by name and by address, and history filtered on an exact match. Each cluster's store only ever holds its own deployments, so the filter is gone. ([#966](https://github.com/mirendev/runtime/pull/966))
- **Dockerfile builds pick up their image's `WORKDIR`** - Miren read a built image's config back through an in-cluster registry name the coordinator can't resolve, so the lookup failed on every Dockerfile build and `WorkingDir` silently fell back to `/app`. The config now comes straight from the build. ([#955](https://github.com/mirendev/runtime/pull/955))

**Documentation**
- Corrected the glossary's claim that sandboxes are isolated with gVisor. They run under runc, isolated by kernel namespaces and cgroups. ([#973](https://github.com/mirendev/runtime/pull/973))

---

## v0.12.0
*2026-07-21*

**Breaking Changes**
- **LSVD disk volumes are no longer supported** - The legacy LSVD/NBD disk backend has been removed entirely, along with the one-time migration that converted LSVD volumes to the Universal (loop-device) format. That automatic migration shipped in **v0.6.0** and has run on first boot of every release since. If a node still holds un-migrated LSVD volume data when it reaches this release, that data can no longer be converted and the volume will not come back. Before upgrading to this version, upgrade to **at least v0.6.0** and boot it once so every LSVD volume is migrated first.

**Features**
- **Miren Anywhere** - Deploy from your laptop, a homelab box, or anything behind NAT or a firewall, and your apps are reachable anyway. Your cluster dials out to Miren Cloud and a POP at the edge carries inbound traffic back to it, so nothing ever has to accept a connection from the internet, and the "deploy succeeds but the URL just times out" wall disappears. Read the [launch post](https://miren.dev/blog/miren-anywhere). ([#913](https://github.com/mirendev/runtime/pull/913), [#924](https://github.com/mirendev/runtime/pull/924), [#778](https://github.com/mirendev/runtime/pull/778))

**Improvements**
- **Env vars injected into sandboxes gained a `MIREN_RUNTIME_` prefix** - `MIREN_APP` meant two different things: the app name injected into your running sandbox, and the CLI's target app read from your own environment. Running `miren` inside a sandbox therefore picked up the sandbox's app and silently ignored the `.miren/app.toml` in front of it. The injected variables now have unambiguous namespaced names: `MIREN_RUNTIME_APP`, `MIREN_RUNTIME_VERSION`, `MIREN_RUNTIME_INSTANCE_NUM`. The old names (`MIREN_APP`, `MIREN_VERSION`, `MIREN_INSTANCE_NUM`) are still injected as deprecated aliases with the same values, so apps reading them keep working — but they will be removed in a future release, so migrate to the `MIREN_RUNTIME_*` names when convenient. `MIREN_APP` as a CLI input is unchanged (CI pipelines that set it keep working), and running `miren` inside a sandbox now resolves the app from `.miren/app.toml` rather than the injected alias. The `MIREN_IDENTITY_*` workload identity variables are unchanged. See [App Configuration](./app-configuration.md#variables-miren-injects). ([#925](https://github.com/mirendev/runtime/pull/925), [#940](https://github.com/mirendev/runtime/pull/940))
- **Version retention reclaims disk under pressure** - Every retained app version pins a container image, an overlayfs snapshot, and a registry blob, so on a frequently-deploying cluster the age-based retention window could hold enough recent versions to fill the disk faster than they age out. When storage crosses the image-GC threshold (80%), version retention now sheds that age-based surplus and prunes each app down to its active version plus the retention count, reclaiming space automatically. Below the threshold nothing changes, and the active version and retention count are always kept. ([#936](https://github.com/mirendev/runtime/pull/936))
- **`miren deploy --summary-json`** - Write a deploy's results (the deploy id, the version Miren assigned, and the route URLs) to a JSON file, so CI and other automation can read them directly instead of scraping deploy output. The [`mirendev/actions` deploy action](https://github.com/mirendev/actions/pull/3) uses it to surface those details in CI deploy output. ([#906](https://github.com/mirendev/runtime/pull/906))
- **Audit logging for control-plane access** - Miren now records an audit trail of RPC calls against the control plane (who called what, from where, and the outcome) plus every successful certificate authentication, tagged `module=audit` so it's easy to filter in the server log. ([#910](https://github.com/mirendev/runtime/pull/910))
- **etcd sizes itself to the node** - The bundled etcd now scales its memory footprint (roughly 10% of system RAM) and its compaction and snapshot cadence to the machine at startup, instead of using one fixed configuration everywhere, so it stays a well-behaved co-tenant on everything from a 1 GB box to a 64 GB one. Its keyspace quota keeps a safe floor and only widens on larger nodes, and values stay overridable via `ETCD_*` env. ([#900](https://github.com/mirendev/runtime/pull/900))
- **A clearer answer when a self-hosted cluster is unreachable** - A cluster with a firewalled inbound port used to register fine but silently never appear in `miren cluster add`, which looked like an auth problem. Those clusters now show up marked "no reachable address" with a pointer to the fix, and the dashboard can spell out which port and protocol were blocked. ([#896](https://github.com/mirendev/runtime/pull/896), [#916](https://github.com/mirendev/runtime/pull/916))
- **`miren logs` is color-coded by service** - App output printed at the same weight as the router's request firehose, so your own logs were hard to pick out. Each line now gets a stable per-service color and a `service.id` prefix you can follow through interleaved output, and the router gets its own lane with the HTTP status colored by class so a `500` pops out of a wall of `200`s. Color and spacing adapt to the terminal but the content doesn't, so piping to `grep` is unchanged; run `miren debug colors` to see the palette. ([#942](https://github.com/mirendev/runtime/pull/942))

**Bug Fixes**
- **`miren app restart` now actually restarts** - `miren app restart` cheerfully reported "stopped 0 sandboxes" and then, well, did nothing. A typo in an entity-system write had the stop silently rejected; we corrected it and tightened up validation so the same class of bug can't recur. ([#927](https://github.com/mirendev/runtime/pull/927), [#932](https://github.com/mirendev/runtime/pull/932))
- **Mounted disks are writable by your app's user** - A disk mounted as root-owned, so an image running as a non-root user couldn't write to it without a `chown` shim in the entrypoint. Miren now hands the disk to whatever user your container runs as, and an `owner` field (`keep`, `uid`, or `uid:gid`) covers the cases that want something different. ([#935](https://github.com/mirendev/runtime/pull/935))
- **Sensitive env-var values are masked in `miren app status`** - `miren app status` didn't properly mask sensitive env-var values, so a `DATABASE_URL` with an embedded password would print in full. It now masks them consistently, and you can reveal a value one at a time with `miren env get <key> --unmask`. ([#911](https://github.com/mirendev/runtime/pull/911))
- **Entity-store index leaks plugged** - We chased down a couple of spots where the entity store's index management left stale entries behind. Those leaks are plugged, and a new background GC keeps any future leak from growing the store unbounded. ([#898](https://github.com/mirendev/runtime/pull/898), [#903](https://github.com/mirendev/runtime/pull/903), [#917](https://github.com/mirendev/runtime/pull/917))
- **Superseded app instances are retired after an update** - A runtime update that changed how sandboxes are built could leave a stateless app running a duplicate set of instances alongside the originals. Miren now retires the superseded instances once their replacements are healthy. ([#934](https://github.com/mirendev/runtime/pull/934))
- **Orphaned disk mounts no longer wedge a node** - A disk mount left pointing at a deleted volume could spin in a tight loop that filled etcd and jammed the runtime on its next boot. The loop is fixed, and orphaned mounts like it are cleaned up automatically. ([#914](https://github.com/mirendev/runtime/pull/914))
- **Explicit local disks are recognized wherever they're mounted** - Declaring a local disk the normal way still warned that your `app.toml` had no disk configured and quietly added a second, duplicate mount. Miren now recognizes an explicitly declared local disk at any mount path. ([#930](https://github.com/mirendev/runtime/pull/930))
- **`route protect --help` shows the password-provider example again** - A duplicate registration had shadowed the fuller help text, dropping the example for protecting a route with a password provider. It's back in both `--help` and the docs. ([#931](https://github.com/mirendev/runtime/pull/931))
- **Section help works behind a global flag** - `miren -C prod auth help` showed top-level help instead of `auth`'s subcommands. Section help now works regardless of a preceding global flag. ([#908](https://github.com/mirendev/runtime/pull/908))

---

## v0.11.1
*2026-07-08*

**Improvements**
- **Podman support for containerized server installs** - `miren server docker install` is now `miren server container install`, working across both Docker and Podman (the old `server docker *` commands stay as deprecated aliases). Pick a runtime with `--runtime docker|podman` or let it auto-detect. Rootful Podman works end to end; rootless isn't supported for sandboxes, so the installer now stops up front with the fix rather than letting deploys crash-loop later. ([#894](https://github.com/mirendev/runtime/pull/894))
- **CLI colors adapt to your terminal background** - On light-background terminals the output was washed out and hard to read. Miren now detects light vs. dark and picks a readable palette, with `NO_COLOR`/`FORCE_COLOR` and a `MIREN_THEME` override honored. Run `miren debug colors` to see what it detected. ([#893](https://github.com/mirendev/runtime/pull/893))
- **Memory metrics for the control process** - The coordinator now reports its own memory and goroutine counts to the bundled metrics stack (under `entity="miren/control"`), so a growing control-plane heap is finally visible instead of invisible. A localhost pprof endpoint lets you grab a live heap profile during an incident. ([#892](https://github.com/mirendev/runtime/pull/892))
- **Install warnings stop nagging correctly-sized hosts** - A host provisioned at a nominal 8GB/100GB reports slightly less and used to trip the memory and disk warnings anyway. A 10% tolerance fixes it. ([#894](https://github.com/mirendev/runtime/pull/894))

**Bug Fixes**
- **Fixed an authentication bypass in the RPC control plane** ([GHSA-8fh7-7q4q-cq52](https://github.com/mirendev/runtime/security/advisories/GHSA-8fh7-7q4q-cq52)) - The RPC listener on `:8443` asked for a TLS client certificate but never checked it chained to the cluster CA, and a certificate identity gets full privileges. Anyone able to reach the port could present a forged cert and act as a cluster superuser. Certificates are now verified against the CA before they're trusted. Upgrade and restart the server to pick up the fix.

---

## v0.11.0
*2026-07-06*

**Features**
- **Version retention and image blob reclamation** - Every deploy used to mint an AppVersion that lived forever, bloating the entity store and pinning old images on disk. Miren now runs a periodic retention GC that per-app keeps the most recent `retention_count` versions (or anything newer than `retention_period`), always keeps the active version, and skips anything a running or pending sandbox still references. Reclaimed versions release their artifacts so the existing image and blob GC can finally recover the disk. ([#877](https://github.com/mirendev/runtime/pull/877))
- **Absolute time windows for `miren logs`** - `miren logs` could only ever look backward from now via `--last`. All four log subcommands (`app`, `sandbox`, `build`, `system`) now take a `--since`/`--until` pair, each of which accepts an RFC3339 timestamp, a friendly local form like `"2026-06-25 14:00"`, or a duration read as "that long ago." `--since 2h --until 30m` gives you exactly the window from two hours ago to thirty minutes ago. The old `--last` still works as shorthand. ([#868](https://github.com/mirendev/runtime/pull/868))

**Improvements**
- **`miren deploy` waits for healthy and reports the truth** - Deploy used to print "All traffic moved to new version" the instant it flipped the record active, before anything actually served a request, so a crash-looping app and a healthy one looked identical. Deploy now waits for the new version to come up healthy (sandbox RUNNING plus the network health check) before reporting, prints the crash logs when a version never comes up, and exits non-zero so CI catches it. The same wait wires into `rollback` and `env set`/`env delete`. ([#869](https://github.com/mirendev/runtime/pull/869))
- **Miren detects the port your app actually binds** - If an app ignores `$PORT` and hardcodes a different port, you used to get `port 3000 not reachable after 15s` and a killed instance with no hint why. Now when the configured port doesn't appear, Miren looks at what the app is actually listening on inside its sandbox: if it bound a single reachable port, traffic routes there with a note in the logs suggesting you set `$PORT` or `[services.web] port` to match; if it's ambiguous, the failure names exactly what was seen. ([#862](https://github.com/mirendev/runtime/pull/862))
- **Ruby version detection from `.ruby-version` and the Gemfile** - The Ruby buildpack never read any version source, defaulting to a hardcoded value and only honoring `[build] version`. It now reads `.ruby-version` first, falling back to an inline `ruby "x.y"` directive in the Gemfile, matching how the Go stack reads `go.mod`. The file is also staged before `bundle install` so a `ruby file: ".ruby-version"` Gemfile resolves cleanly. ([#858](https://github.com/mirendev/runtime/pull/858))
- **Go buildpack moved to a glibc/bookworm base** - Go was the last stack still building on Alpine/musl, which was where a whole class of prebuilt-binary and cgo compatibility problems lived. The Go buildpack now builds on `golang:<v>-bookworm` (which ships a C toolchain so cgo works) and compiles multi-stage: by default the binary is built `CGO_ENABLED=0` and ships on a tiny `distroless/static` runtime, while cgo apps get an adaptive glibc runtime stage. Full patch versions from version files now resolve directly through the pull-through cache instead of being truncated to major.minor. ([#865](https://github.com/mirendev/runtime/pull/865), [#864](https://github.com/mirendev/runtime/pull/864))
- **`miren server` docker install handles taken ports gracefully** - Installing via Docker assumed it could grab 80, 443, and 8443, and failed with a raw daemon error (after cloud registration) if something already held one. A pre-flight check now verifies each port is free and tailors its guidance to which one conflicted: a taken HTTP port can move with `--http-port`, while a taken 443 (common with `tailscale serve`, nginx, Caddy) gets pointed at `--ingress-mode behind-proxy-http` so Miren serves plain HTTP behind the existing TLS terminator. ([#867](https://github.com/mirendev/runtime/pull/867))
- **Quieter server journal** - In steady state, most of the server's journal was reconcile loops heartbeating on every tick even when nothing had changed, which made it harder to spot the lines that actually mattered. The highest-volume offenders (the sandboxpool counts line, the deployment launcher's per-pass narration, the sandbox controller's per-reconcile lines) are now gated on real work instead of firing every pass. ([#878](https://github.com/mirendev/runtime/pull/878))

**Bug Fixes**
- **Fixed a coordinator that could hang for hours on startup** - After a restart, the coordinator could park in `starting entity migration` and never bind its ports, leaving apps unreachable even though their containers kept running fine. The startup maintenance phase reads the entire entity keyspace in one unbounded request, and on an etcd that has built up a lot of MVCC history (compaction falling behind, say), that read can stall indefinitely. The maintenance phase is now bounded by a 2-minute timeout, so it fails fast and retries on the next boot instead of hanging forever, and all five full-keyspace startup scans now read in bounded pages. ([#871](https://github.com/mirendev/runtime/pull/871), [#872](https://github.com/mirendev/runtime/pull/872), [#873](https://github.com/mirendev/runtime/pull/873))
- **Fixed two sandboxes getting handed the same bridge IP** - Two live sandboxes could end up sharing one IP, causing ARP conflicts and dropped packets that surfaced to your app as flapping connections and intermittent "empty reply (no responder)" errors. A container-watchdog bug was releasing a still-running sandbox's IP lease while its container kept using the address, and later that "free" IP got handed to a second sandbox. The watchdog now releases an IP only after the container is confirmed removed, and re-fetches the sandbox directly by ID (a linearizable lookup, not a laggy index read) before treating it as orphaned. ([#856](https://github.com/mirendev/runtime/pull/856))
- **Disk leases outlived dead sandboxes** - An app with a single-writer persistent disk could get stuck for ~an hour: a sandbox would bind the disk lease, fail its port health check, get marked DEAD with the lease still held, and each replacement would fail with `disk … has an active lease` until the lease aged out ~66 minutes later, repeating the cycle. The boot-failure path now releases leases like the graceful stop path already did, and the orphan-lease sweep runs on the 5-minute periodic instead of only at startup. ([#861](https://github.com/mirendev/runtime/pull/861))
- **Remote calls over Tailscale hung on the first RPC** - `miren` calls to any cluster reached over Tailscale hung with `timeout: no recent network activity`, while on-box and public-IP calls worked fine. quic-go's default initial packet size (1280 bytes, a 1308-byte IP packet with don't-fragment set) is too big for Tailscale's 1280-MTU interface, so the handshake's opening packet was rejected by the kernel and never hit the wire. Miren now pins the QUIC `InitialPacketSize` to 1200 so the handshake fits. ([#870](https://github.com/mirendev/runtime/pull/870))
- **Fixed unbounded memory growth on a giant log line** - An app that wrote a large blob to stdout without newlines could grow the control process's memory without limit, and on a busy host that could be enough to trip the OOM killer and disrupt other apps sharing the machine. A log line only flushes on `\n`, so a multi-gigabyte payload with no newline accumulated in a single unbounded buffer before being parsed and marshaled as one entry. The partial-line buffer is now capped at 1 MiB, so memory stays bounded no matter what an app emits. ([#875](https://github.com/mirendev/runtime/pull/875))
- **Fixed a BuildKit cache that grew past its configured cap** - The build cache could climb well past its configured size limit and eat into your disk, even though a manual prune always brought it right back down, which was the tell that it was collectable and GC just wasn't doing it. The generated `buildkitd.toml` set `keepBytes` (a floor that BuildKit migrates to `reservedSpace`) but left the real ceiling, `maxUsedSpace`, at zero, and a 7-day `keepDuration` transitively pinned nearly the whole cache through recently-touched descendants. The config now sets `maxUsedSpace` and uses age-less policy tiers so GC actually enforces the cap. ([#879](https://github.com/mirendev/runtime/pull/879))
- **Fixed a flannel log-spam loop that could fill a node's disk** - On a long-running node, flannel's networking could spin into a tight retry loop that wrote several gigabytes of logs a day until the disk filled and the node dropped out of the cluster. The cause was in flannel's legacy etcd subnet-watch: it never advanced its watch start revision, so once etcd compacted past that revision every reconnect failed with "required revision has been compacted" and immediately retried. Miren now pins a `mirendev/flannel` fork that re-lists at a current revision when the watch is compacted and advances the resume revision as events arrive, so a reconnect moves forward instead of hot-looping. (The same patch is being upstreamed.) ([#874](https://github.com/mirendev/runtime/pull/874))
- **Non-Go files dropped from pure-Go images** - The Go stack's default pure-Go path assembled a `distroless-static` runtime that copied only `/bin/app`, silently dropping READMEs, templates, and data dirs, which broke apps that read files at runtime relative to `/app`. Every other stack already shipped the full tree; the pure-Go branch now copies the built `/app` tree too, excluding only Go source and module build inputs the compiled binary never needs. ([#882](https://github.com/mirendev/runtime/pull/882))
- **Auto-mounted local storage orphaned duplicate pools** - An unattended reboot took an app with auto-mounted local storage offline for ~90 minutes while a healthy sandbox sat idle in a sibling pool. Auto-mounted storage was patched into the sandbox spec at build time rather than the resolved config, which spawned a replacement pool but left the stale-pool drain's gate off, so the superseded pool lingered forever; and the activator pinned each `(version, service)` to the first pool it saw and never re-pointed it. The auto-mount is now registered as a real disk so the drain reaps it, and the activator drops a binding once its pool stops referencing the version. ([#883](https://github.com/mirendev/runtime/pull/883))
- **buildkitd reuse failed after an ungraceful miren restart** - With `KillMode=process`, a crash, double-SIGTERM, or stop that exceeded the timeout left buildkitd orphaned but still running; the next boot reused that daemon without restarting it, but its client-side session state was bound to the exited process, so new builds failed with `NotFound: no such session`. Miren now rebinds the daemon to the current process on restart. ([#885](https://github.com/mirendev/runtime/pull/885))
- **Fixed an activator crash under heavy activation load** - When a lot of apps woke from idle at once, a mutex-handling bug in the activator's pool-lookup retry loop could crash the server with `fatal error: sync: Unlock of unlocked RWMutex`, which on a single-node cluster takes the whole process down with it. A branch that noticed another goroutine had already populated the pool cache did a bare `continue`, which re-entered the inner retry loop with the lock released instead of breaking back out to the outer wait logic; the next backoff then tried to unlock an already-unlocked mutex. The loop is now labeled so that branch breaks all the way out with the lock in the expected state, and a new stress test reconstructs the race. It surfaced now because [#883](https://github.com/mirendev/runtime/pull/883)'s pool-eviction work increased pool churn enough to push traffic through this path. ([#888](https://github.com/mirendev/runtime/pull/888))
- **Fixed an indexwatch panic on watch-stream reconnect** - A watch-stream reconnect could crash the process with `panic: send on closed channel` from the indexwatch layer, because the `updates` channel had two independent senders and a `select` on `ctx.Done()` doesn't protect against a send racing the close (a closed-channel send case is always ready, and `select` picks randomly). The send and close are now serialized behind a mutex plus a `closed` flag. ([#887](https://github.com/mirendev/runtime/pull/887))

**Documentation**
- Added a [Workload Identity](https://miren.md/workload-identity) guide covering the per-cluster OIDC issuer, the token file and on-demand token server, AWS/GCP/Azure federation, and external token verification. ([#855](https://github.com/mirendev/runtime/pull/855))
- Documented [password route protection](https://miren.md/route-protect) (adding a password provider, attaching it, the login/session flow, and rotation), which had existed in the CLI but only in the auto-generated command reference. ([#866](https://github.com/mirendev/runtime/pull/866))
- Removed `post_import` from the docs. It was a documented, parsed, and validated `app.toml` key that nothing in the runtime ever read, so a deploy with `post_import = "…rake db:migrate"` reported success while the migration silently never ran. Pulling it from the docs stops advertising a step that doesn't happen. ([#884](https://github.com/mirendev/runtime/pull/884))

---

## v0.10.0
*2026-06-09*

**Features**
- **Workload identity tokens for sandboxes** - Every sandbox now receives a signed OIDC workload identity token (GitHub Actions-style) at `/var/run/miren/identity-token`, with `MIREN_IDENTITY_TOKEN_PATH`, `MIREN_OIDC_ISSUER_URL`, and `MIREN_IDENTITY_TOKEN_URL` injected into the environment. Your cluster publishes standard `/.well-known/openid-configuration` and JWKS endpoints, so external systems like AWS STS can verify tokens and federate access — no long-lived cloud credentials baked into your app. Tokens default to RS256 (universally supported by federation verifiers), auto-refresh on a background loop, and an on-demand endpoint lets a sandbox request tokens with a custom audience or TTL. Works on both embedded and distributed runners. ([#834](https://github.com/mirendev/runtime/pull/834), [#846](https://github.com/mirendev/runtime/pull/846), [#852](https://github.com/mirendev/runtime/pull/852))
- **Admin API is now GA** - The admin API graduates out of Miren Labs and is always on — no more `--labs adminapi` flag needed. Expose and call admin methods on your app over JSON-RPC; see the [admin interface docs](https://miren.md/admin-interface) for the security model, auditing, and per-language examples. ([#832](https://github.com/mirendev/runtime/pull/832))
- **Automatic TLS for cloud-provisioned cluster hostnames** - When a cluster has a cloud-provisioned `*.miren.systems` hostname, Miren now provisions a real ACME certificate for it on startup instead of serving the self-signed fallback. The hostname is pinned in the allowed-hosts set so route deletions can't strip its cert. ([#836](https://github.com/mirendev/runtime/pull/836))

**Improvements**
- **Cleaner `miren logs` output** - Structured JSON log lines from your app are now parsed at ingress: the message becomes the log body, `time`/`level` noise is stripped, and your own fields are promoted to first-class attributes. Internal bookkeeping is namespaced under `miren.*` and hidden from text output, and log brackets show the real short ID (e.g. `[CBZ]`) instead of a truncated entity key. Existing `--service` / `sandbox` filters keep working against both old and new entries. ([#838](https://github.com/mirendev/runtime/pull/838))
- **`logs -f` collapses repeated lines** - When following logs, consecutive lines that differ only by their timestamp (e.g. a once-a-second health ping) now collapse into a single live-updated `[ Repeated 14x over 14s ]` summary instead of burying new output. Only engages for interactive text follow — JSON, piped, and non-follow output stay verbatim, so `grep` and machine consumers are unaffected. ([#845](https://github.com/mirendev/runtime/pull/845))

**Bug Fixes**
- **Fixed TLS failures reaching recreated distributed runners** - `miren app run` and `miren sandbox exec` against a distributed runner could fail with `certificate is valid for ... not <ip>` after the runner VM was recreated with a new internal IP but a persisted certificate. Runners now detect a stale certificate on start and re-issue it from the coordinator, self-healing on the next restart. ([#848](https://github.com/mirendev/runtime/pull/848))

**Documentation**
- Expanded the [admin interface](https://miren.md/admin-interface) page with the full security model, auditing behavior, JSON-RPC shape, and CLI usage. ([#831](https://github.com/mirendev/runtime/pull/831))
- Expanded the [terminology](https://miren.md/terminology) page from 12 to 35 canonical definitions. ([#850](https://github.com/mirendev/runtime/pull/850))

---

## v0.9.1
*2026-06-04*

**Bug Fixes**
- **New services could come up without a network address** - If the cluster hit a brief internal hiccup (etcd compaction, a leader change, or a network blip), a service created right around that moment could be left without an IP and stay unreachable until the server was restarted. If you've seen a freshly deployed service that never became reachable for no obvious reason, this was a likely cause. ([#841](https://github.com/mirendev/runtime/pull/841))
- **Ephemeral preview deploys would stop responding until a server restart** - A preview (ephemeral) deploy would work at first, then stop responding to requests, and never serve again until the miren server itself was restarted. That situation is now fixed; these deploys keep serving and recover on their own. ([#837](https://github.com/mirendev/runtime/pull/837))
- **NodePort services accumulated duplicate firewall rules** - NodePort services piled up duplicate iptables rules over time, and HTTP services that declared a `node_port` didn't always get one. Both are fixed, and existing duplicate rules are cleaned up automatically as sandboxes recycle. ([#840](https://github.com/mirendev/runtime/pull/840))

---

## v0.9.0
*2026-05-28*

**Breaking Changes**
- **`auth provider add` reshaped into per-type subcommands** - The asymmetric pair of `auth provider add NAME --provider-url ...` (OIDC) and the separate `auth provider add-password NAME ...` is gone, replaced by a single shape: `auth provider add oidc|github|password NAME [flags]`. Migration: prepend `oidc` to existing OIDC commands, and replace `add-password` with `add password` (with a space). The CLI now exposes three types directly instead of an "oidc with optional connector" indirection. ([#817](https://github.com/mirendev/runtime/pull/817))

**Features**
- **Route protection: native GitHub identity provider** - GitHub was the awkward gap in the v0.8.0 route protection story. It has no OIDC endpoint, so the answer was "stand up Dex yourself." Miren now talks to GitHub directly via an embedded Dex connector library, and adding a provider is just `miren auth provider add github my-gh --client-id $ID --client-secret $SECRET --org mirendev:platform,eng`. Org and team membership land in your app as `X-User-Login` and `X-User-Groups` headers. ([#817](https://github.com/mirendev/runtime/pull/817))

**Improvements**
- **`miren doctor server` checks QUIC reachability** - The endpoint probe now exercises QUIC alongside HTTPS/HTTP. A host firewall that allows TCP 8443 but blocks UDP 8443 (a common UFW misconfiguration) used to silently break every external `miren deploy` with all-green doctor output; the new probe surfaces it with a pointed "host firewall may be blocking inbound UDP" message. ([#819](https://github.com/mirendev/runtime/pull/819))
- **`miren server register` restarts the systemd unit for you** - Re-registering against a live cluster used to print a "you must now restart miren server" warning that was easy to miss. The CLI now detects an active `miren.service` and restarts it itself, while fresh `miren install` flows stay quiet because install owns the lifecycle. ([#824](https://github.com/mirendev/runtime/pull/824))
- **Better admin CLI per-method help** - `miren admin <method> --help` (or `-h`) now shows method help instead of erroring with `unknown parameter(s): help`. Calling a method that declares params with no args renders the help block instead of a raw JSON-RPC error. Missing-required and unknown-param errors embed the full method definition so you can see what was expected at the point of failure. ([#823](https://github.com/mirendev/runtime/pull/823))

**Bug Fixes**
- **Fixed `sandbox exec` stdout redirection and short-ID lookup** - `miren sandbox exec -i app cat /data/db > backup.db` used to print the database contents to the terminal because the TTY check only looked at stdin; redirected stdout now stays binary-clean and skips PTY allocation. The same command also now resolves short IDs like `7g7` (as displayed by `sandbox list`) instead of erroring with "no container found". ([#828](https://github.com/mirendev/runtime/pull/828))
- **Fixed deploy panic leaving the server lock stuck for 30 minutes** - An explain-mode deploy could race RPC stream-handler goroutines against the main goroutine closing the status channel, panicking the deploy and leaving the server-side deploy lock held until its TTL. The status channel is now serialized behind a mutex, and a panic-recovery guard releases the lock immediately on crash. ([#822](https://github.com/mirendev/runtime/pull/822))
- **Fixed ephemeral preview deploys scaling under load** - Ephemeral pools followed normal auto-mode scaling, so traffic bursts ratcheted the pool up instead of queuing on the single preview sandbox. Ephemeral pools are now pinned at `desired_instances = 1` and refuse to scale. The same PR fixes an activator race that returned leases with empty URLs (causing httpingress to fail with `unsupported protocol scheme ""`) and bumps the per-request wait cap from 50s to 120s to cover cold image pulls. ([#821](https://github.com/mirendev/runtime/pull/821))
- **Fixed `tls.additional_names` / `tls.additional_ips` rejected in `behind-proxy-http` mode** - The validator refused these fields under `behind-proxy-http`, but they also feed the API server and etcd certs, which exist regardless of ingress mode. Operators had no way to set just the API cert SANs, which broke external `miren deploy` with `leaf cert SAN doesn't match`. ([#820](https://github.com/mirendev/runtime/pull/820))

---

## v0.8.0
*2026-05-20*

**Breaking Changes**
- **Ingress configuration reshaped around named modes** - The ingress and TLS configuration is now organized as three explicit modes — `tls-autoprovision` (default, behavior unchanged), `behind-proxy-http`, and `behind-proxy-https` — with an optional `ingress.address` for custom bind addresses. The legacy `tls.standard_tls` knob is retired (dev environments already used `--self-signed-tls`). One small behavior change in autoprovision mode: requests to raw-IP or localhost Hosts on `:80` now follow the HTTPS redirect like any other request instead of being shortcut to the default route over plain HTTP. Pick `behind-proxy-http` if you want explicit plain-HTTP for a dev workflow. ([#799](https://github.com/mirendev/runtime/pull/799))

**Features**
- **Route protection: shared-password auth** - Protect any route behind a shared password. Run `miren auth provider add-password my-gate`, then `miren route protect blog.example.com --provider my-gate`, and your route gets a login form with a 24h encrypted session cookie on success. Good for staging gates, internal dashboards, and anywhere "the half-dozen people who know the password" is enough. ([#787](https://github.com/mirendev/runtime/pull/787))
- **Route protection: OIDC single sign-on** - Plug your identity provider into a Miren route and the authenticated user's identity arrives at your app as plain HTTP headers like `X-User-Email`. No OAuth library, JWT validation, or callback handler needed in your code. Google, GitLab, and self-hosted Keycloak work directly; GitHub via a Dex federation layer. ([#764](https://github.com/mirendev/runtime/pull/764), [#788](https://github.com/mirendev/runtime/pull/788))
- **Route protection: Web Application Firewall** - Inspect requests for attack payloads before they reach your app. `miren route waf <host> --level N` runs Coraza with the full OWASP Core Rule Set in front of any route, blocking SQL injection, XSS, path traversal, command injection, and friends. Levels 1-4 map to OWASP paranoia levels; level 1 is the right starting point for most apps. When both auth and WAF are on a route, WAF runs first. See the [route protection docs](https://miren.md/route-protect) and the [announcement post](https://miren.dev/blog/route-protection). ([#786](https://github.com/mirendev/runtime/pull/786))
- **Ephemeral deployments** - Deploy a labeled, time-boxed version of your app that lives alongside the active version and is reachable at `<label>.<your-route>` without touching production traffic. `miren deploy --ephemeral pr-33 --ttl 24h` creates one; `miren app versions` shows what's live, what's ephemeral, and when each expires. Expired versions are cleaned up automatically, and TLS certs provision on first hit so ephemeral subdomains get real certificates instead of the cluster's self-signed fallback. ([#745](https://github.com/mirendev/runtime/pull/745), [#807](https://github.com/mirendev/runtime/pull/807))
- **Smarter `miren init`** - `miren init` now scans your project for the environment variables your app actually needs and pre-sets them on the app before the first deploy, the same as if you'd run `miren config set` yourself. Generated secrets (Rails `SECRET_KEY_BASE`), file-backed keys (`RAILS_MASTER_KEY`), framework defaults, and source-detected reads across Python/Node/Bun/Go/Ruby/Rust are recognized; the ones we can resolve are picked up automatically by the first build. See [What `miren init` Does for You](./app-configuration.md#what-miren-init-does-for-you). ([#567](https://github.com/mirendev/runtime/pull/567))

**Improvements**
- **Automatic npm/bun installation for mixed-stack apps** - Rails, Django, Go, or Rust apps that ship a `package.json` (or `bun.lock`/`bun.lockb`) now get npm or bun installed onto the base image automatically and `npm install`/`bun install` run as the unprivileged `app` user. Apps that vendor their own `node_modules` still skip the install step. ([#810](https://github.com/mirendev/runtime/pull/810))
- **Per-service `port_timeout` in app.toml** - Services that need longer than the default 15s to bind their port (Prisma migrations on first boot are a classic culprit) can now declare `port_timeout = "120s"` in their service block. Web and worker services in the same app can hold different timeouts so a slow-booting worker doesn't make web fail-fast change too. ([#792](https://github.com/mirendev/runtime/pull/792))
- **Sandbox hostname in `/etc/hosts`** - Each sandbox now gets a real IP→hostname entry in `/etc/hosts` so processes that resolve their own hostname (e.g. Erlang's EPMD) see their sandbox IP instead of loopback. ([#784](https://github.com/mirendev/runtime/pull/784))
- **CLI top-level help grouped by user intent** - `miren --help` now organizes its 30+ top-level commands into five named buckets (Getting started, Monitoring your app, Configuring your app, Client operations, Server operations) so deployers don't have to scan past server-administration commands to find `deploy` and `rollback`. ([#812](https://github.com/mirendev/runtime/pull/812))
- **Honest upload progress and ETA in `miren deploy`** - The "total" in the upload progress line is no longer fictional and the line now shows a time-domain ETA (`eta ~8h 15m`) instead of a fluctuating projected total. ([#804](https://github.com/mirendev/runtime/pull/804))
- **`sandbox exec` accepts a positional sandbox ID** - `miren sandbox exec yKm -- hostname` now works the way you'd expect from copying the ID out of `sandbox list`. ([#800](https://github.com/mirendev/runtime/pull/800))
- **Trustworthy public-address advertising** - The coordinator now trusts per-family netcheck results so an IPv4 success doesn't drop IPv6 reachability, and CGNAT/Tailscale addresses in `100.64.0.0/10` are filtered out of discovered IPs by default. Operators who actually want a CGNAT address advertised can set it explicitly via `AdditionalIPs`. ([#808](https://github.com/mirendev/runtime/pull/808), [#809](https://github.com/mirendev/runtime/pull/809))
- **Better `.gitignore` handling in source uploads** - Switched the source-bundler to go-git's gitignore matcher, which correctly handles negations like Bridgetown's default `!/tmp/pids/` pattern. Vanilla `bridgetown new` apps now deploy without a missing-pidfile crash. ([#777](https://github.com/mirendev/runtime/pull/777))

**Bug Fixes**
- **Fixed containerd FIFO directory leak on sandbox teardown** - Sandbox cleanup paths now attach a non-nil `cio.NewAttach()` when fetching tasks for deletion so containerd actually removes its FIFO directories. The leak was exhausting `/run`'s inode budget on long-lived hosts. ([#797](https://github.com/mirendev/runtime/pull/797))
- **Fixed `miren upgrade --check --channel` ignoring `--channel`** - The version/channel resolution happened after the `--check` early return, so `miren upgrade --check --channel main` was silently reporting against `latest`. Resolution is now shared across `miren upgrade`, `server upgrade`, and `runner upgrade` so they can't drift apart again. ([#798](https://github.com/mirendev/runtime/pull/798))
- **Fixed `miren login` cancel being reported as a timeout** - Hitting Ctrl-C during login now distinguishes cancellation from `context.DeadlineExceeded` and reports it accordingly. ([#773](https://github.com/mirendev/runtime/pull/773))

---

## v0.7.1
*2026-04-22*

**Improvements**
- **Cut steady-state log noise** - Roughly 76% reduction in server log volume during normal operation. Removed per-request auth success logs, redundant controller reconcile lines, heartbeat spam, and other content-free chatter that drowned out useful signal. ([#767](https://github.com/mirendev/runtime/pull/767))

**Bug Fixes**
- **Fixed Valkey addon causing app connection errors** - The valkey sandbox was starting without `--requirepass` while apps received a URL containing the password, so every client got `ERR AUTH called without any password configured`. Password is now baked directly into the server command at provision time. ([#771](https://github.com/mirendev/runtime/pull/771))
- **Fixed short IDs not resolving for several commands** - `sandbox exec`, `logs sandbox`, and `deploy cancel` weren't resolving short IDs like you'd expect from seeing them in other output. Worst case was `deploy cancel` silently no-op'ing while reporting success, leaving the deploy lock stuck until its 30-minute timeout. ([#769](https://github.com/mirendev/runtime/pull/769))
- **Fixed Rust source-only deploys shipping stale binaries** - Changing only source files in a Rust app could silently ship the previously built binary. The workspace crate now force-rebuilds on every deploy while the dependency cache stays intact. ([#768](https://github.com/mirendev/runtime/pull/768))
- **Fixed activator fail-fast killing healthy replacement deploys** - When a crash-looping version was replaced with a fix, the activator counted dead sandboxes from the broken version and fail-fasted the fix before it got to boot a sandbox of its own. Fail-fast accounting is now scoped to the requesting version. ([#766](https://github.com/mirendev/runtime/pull/766))
- **Fixed silent app.toml parse errors during build** - A parse error in `app.toml` used to be logged and discarded, and the build continued as if no config existed — services, env vars, and addons silently gone. Parse errors now fail the build and surface the full diagnostic (file, line, suggestions) to the client. ([#765](https://github.com/mirendev/runtime/pull/765))

---

## v0.7.0
*2026-04-14*

**Breaking Changes**
- **Local shared storage is now opt-in** - Apps that need persistent local storage now declare it explicitly as a disk with `provider = "local"` in app.toml instead of getting an automatic bind mount at `/miren/data/local`. This makes storage dependencies visible to the scheduler, which needs to know about them as we build out multi-node cluster support. If your app has existing data in local storage, Miren detects it automatically, keeps mounting it, and shows a warning during deploy with a link to add the config. No data loss, just a nudge to make the dependency explicit at your own pace. See [Migrating from automatic local storage](https://miren.md/disks#migrating-from-automatic-local-storage) for details. ([#700](https://github.com/mirendev/runtime/pull/700), [#719](https://github.com/mirendev/runtime/pull/719))

**Features**
- **Managed addons** - Miren now provisions and manages backing services alongside your apps. Add a database or cache with `miren addon create`, and Miren handles the container lifecycle, networking, and credential injection. Launch includes PostgreSQL, MySQL, Valkey, Memcache, and RabbitMQ, with version selection and custom OCI image support. ([#688](https://github.com/mirendev/runtime/pull/688), [#706](https://github.com/mirendev/runtime/pull/706), [#720](https://github.com/mirendev/runtime/pull/720), [#726](https://github.com/mirendev/runtime/pull/726), [#727](https://github.com/mirendev/runtime/pull/727), [#743](https://github.com/mirendev/runtime/pull/743), [#755](https://github.com/mirendev/runtime/pull/755), [#758](https://github.com/mirendev/runtime/pull/758), [#760](https://github.com/mirendev/runtime/pull/760))
- **Short entity IDs** - Entities now get short 3-8 character identifiers that work anywhere a full ID does. CLI tables are easier to read and IDs are easy to type from memory. ([#696](https://github.com/mirendev/runtime/pull/696), [#721](https://github.com/mirendev/runtime/pull/721), [#741](https://github.com/mirendev/runtime/pull/741))
- **CLI aliases** - Define custom command shortcuts in `.miren/app.toml` under `[aliases]`. Supports multi-word names and appends extra arguments. ([#693](https://github.com/mirendev/runtime/pull/693))
- **Disk undelete** - Deleted disks are now soft-deleted with a 7-day retention window. `disk undelete` restores them, and `disk list-deleted` shows what's recoverable. ([#694](https://github.com/mirendev/runtime/pull/694))
- **`miren app restart`** - New command to restart an app immediately. Deploys also now reset crash cooldown, so a new deploy isn't blocked by stale backoff from a previous crash. ([#702](https://github.com/mirendev/runtime/pull/702))

**Improvements**
- **Better config error messages** - Typos and validation errors in `.miren/app.toml` now show file location, underline the problem, and suggest corrections with color output. ([#709](https://github.com/mirendev/runtime/pull/709))
- **Faster `app list`** - App list aggregation moved server-side, significantly reducing round trips for clusters with many apps. ([#701](https://github.com/mirendev/runtime/pull/701))
- **Disk-aware pool draining** - Services with disks now drain old pools before starting new ones, preventing data conflicts during deploys. ([#725](https://github.com/mirendev/runtime/pull/725))
- **Hardened embedded etcd** - Defenses against bbolt freelist bloat that could cause etcd to slow down over time. ([#733](https://github.com/mirendev/runtime/pull/733))
- **App name in sandbox list** - `sandbox list` now shows which app each sandbox belongs to. ([#757](https://github.com/mirendev/runtime/pull/757))
- **Dual-stack IP discovery** - Cluster address reporting now discovers both IPv4 and IPv6 public addresses, and TLS certificates include public IP SANs automatically. ([#708](https://github.com/mirendev/runtime/pull/708), [#712](https://github.com/mirendev/runtime/pull/712))

**Bug Fixes**
- **Fixed deploy from subdirectory using wrong source directory** ([#716](https://github.com/mirendev/runtime/pull/716))
- **Friendlier TLS certificate behavior when DNS isn't ready yet** - ACME challenges now back off gracefully instead of burning through rate limits when a domain's DNS isn't fully propagated. ([#710](https://github.com/mirendev/runtime/pull/710), [#730](https://github.com/mirendev/runtime/pull/730))
- **Fixed overlay IP allocator assigning duplicate IPs after restart** ([#707](https://github.com/mirendev/runtime/pull/707))
- **Fixed sandbox hostname resolution for addon sub-containers** ([#728](https://github.com/mirendev/runtime/pull/728))
- **Fixed stale pool reuse when volume/mount config changes** ([#718](https://github.com/mirendev/runtime/pull/718))
- **Self-healing loop-backed volumes after unclean shutdown** - After a SIGKILL, miren now detects and cleans up stale loop devices instead of mounting a second one and corrupting the filesystem. ([#756](https://github.com/mirendev/runtime/pull/756))
- **Fixed release bundle detection for CLI-only installs** ([#759](https://github.com/mirendev/runtime/pull/759))

---

## v0.6.1
*2026-03-24*

**Improvements**
- **Faster system log queries** - `miren logs system` now returns results in under a second instead of ~10 seconds by using VictoriaLogs' native `limit` parameter instead of server-side sorting. ([#681](https://github.com/mirendev/runtime/pull/681))
- **JSON output for more CLI commands** - `debug netdb list`, `debug netdb status`, and `doctor config` now support `--format json`. Added `--json` as a shorthand for `--format json` on all commands that support it. ([#687](https://github.com/mirendev/runtime/pull/687))

**Bug Fixes**
- **Fixed delta deploys failing when cached and changed files share directories** - Deploying after a cached delta could fail with `mkdir: file exists` when both the cached and changed file sets contained the same directory. ([#689](https://github.com/mirendev/runtime/pull/689))
- **Fixed CLI commands ignoring per-app cluster selection** - Commands like `route list`, `sandbox list`, and `app list` now respect the cluster chosen via `cluster switch` in an app directory, instead of silently falling back to the global active cluster. ([#683](https://github.com/mirendev/runtime/pull/683))

**Documentation**
- Added a top-level Deployment docs page covering the full deploy lifecycle. ([#684](https://github.com/mirendev/runtime/pull/684))

---

## v0.6.0
*2026-03-17*

**Features**
- **Disk storage system overhaul** - The disk subsystem has been rewritten with a new Universal mode backed by loop devices, replacing the previous LSVD/NBD architecture. Existing LSVD volumes are migrated automatically on first boot. Includes disk backup/restore support and a new cloud accelerator mode for segment upload/replay. ([#639](https://github.com/mirendev/runtime/pull/639))
- **System logs accessible from the CLI** - `miren logs system` queries server logs directly from the CLI — same interface as app logs, with `--follow`, `--last`, and `--format json` all working. Under the hood, server logs are ingested into VictoriaLogs through a structured handler, so all attributes (module, level, error fields) are preserved and queryable. `miren logs` is also restructured into proper subcommands (`app`, `sandbox`, `build`, `system`) — bare `miren logs` still works as shorthand for `miren logs app`. ([#645](https://github.com/mirendev/runtime/pull/645), [#662](https://github.com/mirendev/runtime/pull/662), [#679](https://github.com/mirendev/runtime/pull/679))
- **Delta file transfer for deploys** - The deploy client now sends a file manifest first; the server compares it against the cached source from the previous deploy and the client only uploads what changed. Subsequent deploys of unchanged code upload nothing. ([#670](https://github.com/mirendev/runtime/pull/670))
- **Wildcard routes** - Route all subdomains of a domain to a single app with `miren route set *.example.com myapp`. Wildcard routes match any subdomain and the bare domain, with exact routes taking priority. TLS certificates are provisioned automatically for each matching subdomain. ([#659](https://github.com/mirendev/runtime/pull/659))

**Improvements**
- **Upload progress bar and caching summary** - Deploy uploads show a real progress bar with percentage and speed. After upload, a summary shows how many files were cached from the previous deploy and estimated time saved. ([#680](https://github.com/mirendev/runtime/pull/680))
- **Eager TLS certificate provisioning** - Adding a route now triggers certificate provisioning immediately in the background. HTTPS connections no longer stall 30–90 seconds on first access. ([#661](https://github.com/mirendev/runtime/pull/661), [#664](https://github.com/mirendev/runtime/pull/664))
- **Deploy progress tracks build steps** - The progress bar now tracks build steps instead of layer downloads, so it stays active on cached-image deploys. ([#665](https://github.com/mirendev/runtime/pull/665))
- **JSON output for log and app commands** - `miren logs` (all subcommands), `miren app`, `miren app status`, and `miren app history` all support `--format json` for scripting and automation. ([#675](https://github.com/mirendev/runtime/pull/675), [#673](https://github.com/mirendev/runtime/pull/673))
- **Group help for CLI discovery** - `miren help --commands` lists all commands with synopses (supports `--format json`). `miren help app.list version sandbox.stop` shows help for multiple commands at once using dot notation. ([#676](https://github.com/mirendev/runtime/pull/676))
- **System requirements check at install** - The installer now verifies at least 4 GB memory and 50 GB storage before proceeding. ([#663](https://github.com/mirendev/runtime/pull/663))

**Bug Fixes**
- **Fixed rapid deploys causing orphaned sandboxes** - Deploying the same app multiple times in quick succession no longer leaves orphaned sandboxes running or stale routing entries. ([#672](https://github.com/mirendev/runtime/pull/672))
- **Fixed disk config silent failures** - Using `size` instead of `size_gb` in disk config no longer leaves sandboxes stuck in PENDING forever; unknown fields now surface as errors. ([#666](https://github.com/mirendev/runtime/pull/666))
- **Fixed app TUI showing wrong concurrency** - The `miren app` details view now correctly shows fixed instance counts instead of "auto" for services with explicit concurrency settings. ([#667](https://github.com/mirendev/runtime/pull/667))
- **Fixed env var file values including trailing newlines** - `KEY=@filepath` now trims trailing line endings from file contents. ([#671](https://github.com/mirendev/runtime/pull/671))

---

## v0.5.0
*2026-03-10*

**Features**
- **Multi-port and non-HTTP services** - Apps can now expose multiple ports with different protocols (TCP, UDP, HTTP) using `[[services.<name>.ports]]` in app.toml. Node ports are validated at deploy time to prevent conflicts. Enables use cases like IRC servers alongside HTTP endpoints. ([#641](https://github.com/mirendev/runtime/pull/641))
- **CI deployments with GitHub Actions** - Deploy from GitHub Actions and other CI systems using short-lived identity tokens instead of long-lived secrets. Bind repos to apps with `miren auth ci add --github OWNER/REPO -a APP`, and GitHub Actions will authenticate automatically. Target clusters from CI with the `MIREN_CLUSTER` env var. ([#631](https://github.com/mirendev/runtime/pull/631), [#633](https://github.com/mirendev/runtime/pull/633), [#635](https://github.com/mirendev/runtime/pull/635))
- **Required environment variables** - Declare env vars as `required = true` in app.toml and deploys will fail early with a clear message listing what's missing. Vars can also be marked `sensitive` and given a `description` that appears in `miren env list`. ([#638](https://github.com/mirendev/runtime/pull/638))

**Improvements**
- **Zero-config app initialization** - Running any app command without an `app.toml` now offers to run `miren init` for you interactively, inferring the app name from your directory. In CI, the error message tells you what to do. ([#654](https://github.com/mirendev/runtime/pull/654))
- **Bun runtime detection without lockfile** - Bun apps without dependencies are now detected via `bunfig.toml`, the `packageManager` field in package.json, or `bun`/`bunx` commands in package.json scripts. ([#656](https://github.com/mirendev/runtime/pull/656))
- **`env set`/`env delete` show deployment progress** - Environment variable changes now go through the deployment service and show activation progress and routes, matching the UX of `deploy` and `rollback`. ([#630](https://github.com/mirendev/runtime/pull/630))

**Bug Fixes**
- **Fixed 502 errors during deployment rollovers** - The HTTP ingress now retries on a stale connection instead of immediately returning 502, and the launcher waits for new sandboxes to be ready before scaling down old ones. ([#637](https://github.com/mirendev/runtime/pull/637))
- **Fixed streaming responses being buffered** - SSE, chunked downloads, and long-polling now work correctly. The previous timeout implementation buffered entire responses in memory before sending; timeouts are now handled at the transport level so data streams incrementally. ([#634](https://github.com/mirendev/runtime/pull/634))
- **Fixed `miren exec` panic after command finishes** - `miren exec` and `miren app run` no longer panic when the remote command completes. ([#655](https://github.com/mirendev/runtime/pull/655))
- **Fixed `app run` panic when stdin isn't a terminal** - `miren app run` no longer panics in non-interactive contexts like piped input or CI. ([#632](https://github.com/mirendev/runtime/pull/632))
- **Fixed firewall rules leaking on sandbox teardown** - Port forwarding rules are now cleaned up when sandboxes stop, preventing stale rules from making node ports unreachable after redeployment. ([#644](https://github.com/mirendev/runtime/pull/644))

---

## v0.4.1
*2026-02-18*

**Bug Fixes**

- **Fixed app startup directory regression** - Apps deployed before the WORKDIR fix (v0.4.0) would boot with CWD `/` instead of `/app`, causing crashes. The `/app` default is now restored as a fallback for existing app versions without a stored `start_directory`. ([#621](https://github.com/mirendev/runtime/pull/621), [#623](https://github.com/mirendev/runtime/pull/623))
- **Fixed noisy RPC error logs** - Deploying to a server without telemetry capabilities no longer produces a spurious `[ERROR] error resolving capability` message. Optional capability lookups now degrade quietly at Debug level. ([#622](https://github.com/mirendev/runtime/pull/622))

---

## v0.4.0
*2026-02-17*

**Features**

- **First-class rollbacks** - Redeploy a previous app version without rebuilding. Use `miren rollback` for an interactive picker that shows your recent versions, or `miren deploy --version <id>` to deploy a specific version directly. Each rollback creates a full deployment record with provenance tracking. ([#590](https://github.com/mirendev/runtime/pull/590))

- **OpenTelemetry tracing** - Comprehensive distributed tracing across the Miren runtime. Traces cover HTTP ingress, deploy/build pipelines, containerd operations, and CLI commands. CLI spans are shipped through the server via a proxy exporter. Cluster identity is included in trace resource attributes. See [Observability](./observability.md) for configuration details. ([#595](https://github.com/mirendev/runtime/pull/595), [#601](https://github.com/mirendev/runtime/pull/601), [#602](https://github.com/mirendev/runtime/pull/602), [#609](https://github.com/mirendev/runtime/pull/609))

**Improvements**

- **Per-app cluster pinning** - The CLI now remembers which cluster to use for each app. The first time you use `-C <cluster>` with a command, that cluster is saved locally for the app. Resolution order: explicit `-C` flag > per-app pin > global active cluster. Use `miren cluster current` to see which cluster the CLI will target. ([#596](https://github.com/mirendev/runtime/pull/596))
- **Better app.toml error messages** - Invalid `app.toml` files now surface the actual parse error instead of the confusing "app is required" message. ([#614](https://github.com/mirendev/runtime/pull/614))
- **Exclude dead sandboxes from listing** - `miren sandbox list` now hides dead sandboxes by default, showing only active ones. Use `--all` to see everything. ([#585](https://github.com/mirendev/runtime/pull/585))
- **Redact secrets from debug bundles** - `miren debug bundle` now redacts sensitive information and includes guidance on sharing bundles safely. ([#612](https://github.com/mirendev/runtime/pull/612))
- **`-v` flag moved to `-V`** - The version flag is now `-V`/`--version`, freeing `-v` for `--verbose` across all commands. ([#593](https://github.com/mirendev/runtime/pull/593), [#594](https://github.com/mirendev/runtime/pull/594))
- **Disk mount robustness** - Improved disk mount lifecycle handling with better error recovery and integration test coverage. ([#597](https://github.com/mirendev/runtime/pull/597))

**Bug Fixes**

- **Fixed Dockerfile WORKDIR ignored** - App containers now honor the `WORKDIR` directive from your Dockerfile instead of always defaulting to `/`. ([#617](https://github.com/mirendev/runtime/pull/617))
- **Fixed nested .gitignore files ignored in deploy** - Deploy tarballs now respect `.gitignore` files in subdirectories, not just the root. This prevents things like `web/node_modules/` from inflating your deploy upload. ([#608](https://github.com/mirendev/runtime/pull/608))
- **Fixed disk space GC** - Garbage collection for BuildKit cache and registry blobs now works correctly, preventing disk space from being consumed by stale build artifacts. ([#588](https://github.com/mirendev/runtime/pull/588))
- **Fixed activator pool cache lockout** - The activator pool cache no longer permanently locks out at MaxPoolSize, which was preventing scale-to-zero apps from recovering after hitting the pool size limit. ([#616](https://github.com/mirendev/runtime/pull/616))
- **Fixed disk lease leak in sandbox cleanup** - Periodic sandbox cleanup now properly releases disk leases before deleting sandboxes. ([#613](https://github.com/mirendev/runtime/pull/613))
- **Fixed empty host in route commands** - `miren route set` and `miren route show` now validate that a host is provided instead of accepting empty strings. ([#591](https://github.com/mirendev/runtime/pull/591))
- **Fixed deployment cluster filter** - Deployments are now correctly filtered by cluster, and `miren app history` defaults are improved. ([#589](https://github.com/mirendev/runtime/pull/589))

---

## v0.3.1
*2026-02-06*

**Features**

- **Build-time environment variables** - Environment variables are now available during the build process, so build commands like `npm run build` can access API keys, database URLs, and other configuration. Variables from `app.toml`, existing config, and `--env`/`--secret` CLI flags are all injected at build time. ([#581](https://github.com/mirendev/runtime/pull/581))

**Improvements**

- **Preserve disk mounts during server restart** - The LSVD disk manager now survives server restarts, keeping disk mounts active. Use `systemctl reload miren` for a soft restart that preserves mounts, or `systemctl restart miren` for a full restart. This significantly reduces disruption when updating the miren server. ([#554](https://github.com/mirendev/runtime/pull/554))

  **For existing installations:** To enable this feature, either re-run `sudo miren server install --force` to regenerate the systemd unit file, or manually add the following line to `/etc/systemd/system/miren.service` under the `[Service]` section and run `systemctl daemon-reload`:
  ```
  ExecReload=/bin/kill -USR1 $MAINPID
  ```

- **Batch env var setting** - Setting multiple environment variables now creates a single app version instead of N intermediate versions. ([#578](https://github.com/mirendev/runtime/pull/578))
- **Smarter deploy coalescing** - Rapid successive deploys are now coalesced so only the latest version is launched, avoiding unnecessary churn from intermediate sandbox pools. ([#579](https://github.com/mirendev/runtime/pull/579))
- **Default app name from app.toml** - CLI commands like `app delete`, `route set`, and `route set-default` now infer the app name from `.miren/app.toml` when not specified. ([#562](https://github.com/mirendev/runtime/pull/562))
- **Clearer scaling display** - Instance counts now show `(auto)` or `(fixed)` suffix, and sandbox pool listings include a MODE column. ([#566](https://github.com/mirendev/runtime/pull/566))
- **Deploy validation for services** - Deploys now fail early with a clear error when no services are defined, instead of silently deploying an unservable app. ([#563](https://github.com/mirendev/runtime/pull/563))
- **Smarter `miren upgrade`** - Upgrade now checks permissions upfront, offers interactive sudo vs user-directory install picker, and supports a `--user` flag for non-root installation. ([#564](https://github.com/mirendev/runtime/pull/564))

**Bug Fixes**

- **Fixed build log retention** - Build logs are now properly persisted when using the central BuildKit daemon, restoring the ability to retrieve build output after a deploy with `miren logs --build`. ([#561](https://github.com/mirendev/runtime/pull/561), [#570](https://github.com/mirendev/runtime/pull/570))
- **Fixed orphaned container shims** - Containerd shims are no longer left behind when app containers crash. ([#577](https://github.com/mirendev/runtime/pull/577))
- **Fixed env vars wiped by app.toml** - Adding the first `[[env]]` entry to `app.toml` no longer silently drops existing environment variables. ([#580](https://github.com/mirendev/runtime/pull/580))
- **Fixed DNS during sandbox startup** - DNS no longer returns empty responses during sandbox startup; unknown source IPs are now lazily resolved via entity store lookup. ([#576](https://github.com/mirendev/runtime/pull/576))
- **Fixed nil panic in `miren env list`** - Running `miren env list` when an app isn't deployed to the current cluster no longer crashes. ([#572](https://github.com/mirendev/runtime/pull/572))

---

## v0.3.0
*2026-01-27*

**Features**

- **Automatic image garbage collection** - Container images are now automatically garbage collected to prevent disk exhaustion. Images are kept if less than 30 days old or within the last 20 releases per app. Garbage collection runs weekly or immediately when disk usage exceeds 80%. ([#544](https://github.com/mirendev/runtime/pull/544))
- **Deploy-time environment variables** - Set environment variables atomically with your deployment using `miren deploy -e KEY=VALUE` or `-s SECRET=value` for sensitive values. Supports reading from files with `@file` syntax and interactive prompts. ([#521](https://github.com/mirendev/runtime/pull/521))
- **Graceful shutdown during redeploy** - Apps now receive proper graceful shutdown time during redeploy instead of being force-killed. Configure per-service with `shutdown_timeout` in app.toml (default 10 seconds). ([#520](https://github.com/mirendev/runtime/pull/520))
- **`miren deploy cancel`** - Cancel stuck in-progress deployments without waiting for the 30-minute lock expiry. ([#517](https://github.com/mirendev/runtime/pull/517))
- **`miren debug bundle`** - New diagnostic command that collects system info, logs, container state, and process info into a tar.gz archive for troubleshooting. ([#531](https://github.com/mirendev/runtime/pull/531))
- **Domain allow list for TLS** - Automatic TLS certificate provisioning is now restricted to domains with explicitly configured routes, preventing certificate issuance for arbitrary domains pointed at the server. ([#542](https://github.com/mirendev/runtime/pull/542))

**Improvements**

- **Better app history display** - The `miren app history` command now shows deployment IDs (useful for `deploy cancel`) and improved status formatting. ([#529](https://github.com/mirendev/runtime/pull/529), [#532](https://github.com/mirendev/runtime/pull/532))

**Bug Fixes**

- **Fixed server restart killing all sandboxes** - Sandbox recovery no longer incorrectly kills all sandboxes when the server restarts. ([#546](https://github.com/mirendev/runtime/pull/546))
- **Fixed disk lease transfers** - Disk leases are now properly released when sandboxes stop, allowing new sandboxes to acquire them. ([#516](https://github.com/mirendev/runtime/pull/516))
- **Fixed sandbox exec issues** - Fixed panic when running `sandbox exec` without a TTY and fixed wrong entrypoint being applied to service containers. ([#515](https://github.com/mirendev/runtime/pull/515), [#518](https://github.com/mirendev/runtime/pull/518))
- **Fixed deployment panic handling** - Panics during deployment are now properly marked as failed instead of leaving deployments stuck. ([#513](https://github.com/mirendev/runtime/pull/513))
- **Fixed WebSocket 502 errors** - WebSocket connections no longer fail with 502 Bad Gateway. ([#507](https://github.com/mirendev/runtime/pull/507))
- **Fixed cluster switch for multi-identity setups** - Improved identity handling and UX when switching between clusters. ([#535](https://github.com/mirendev/runtime/pull/535))

---

## v0.2.1
*2025-12-19*

**Improvements**

- **Improved `miren doctor`** - The diagnostic command now suggests commands for you to run instead of running them automatically. Includes better guidance for config, auth, and server issues, plus clickable routes in app listings. ([#491](https://github.com/mirendev/runtime/pull/491))
- **Smarter install defaults** - `miren server install` and `miren download` now default to the version matching your binary instead of always using `main`. ([#500](https://github.com/mirendev/runtime/pull/500), [#502](https://github.com/mirendev/runtime/pull/502))

**Bug Fixes**

- **Fixed scale-to-zero pool deletion** - Pools for apps at scale-to-zero are no longer prematurely deleted after being idle for an hour, which was causing "pool has reached maximum size" errors when traffic resumed. ([#497](https://github.com/mirendev/runtime/pull/497))
- **Fixed activator cache cleanup** - The activator now proactively cleans up cached pool references when pools are deleted, preventing stale cache errors. ([#498](https://github.com/mirendev/runtime/pull/498))
- **Fixed disk debug commands** - `miren debug disk status` and related commands now correctly parse disk IDs. ([#499](https://github.com/mirendev/runtime/pull/499))

---

## v0.2.0
*2025-12-17*

**Features**

- **`miren app run`** - Run commands in a one-off sandbox with your app's configuration. Great for debugging, migrations, or one-off tasks. ([#489](https://github.com/mirendev/runtime/pull/489))
- **Persistent BuildKit daemon** - Builds are now significantly faster thanks to a persistent BuildKit daemon that maintains layer caching across builds. No more cold starts! ([#490](https://github.com/mirendev/runtime/pull/490))
- **`miren doctor` command** - New diagnostic command to help troubleshoot your Miren setup. Includes `miren doctor apps` to check app status and `miren doctor auth` to verify authentication. ([#484](https://github.com/mirendev/runtime/pull/484))
- **`miren deploy --analyze`** - Preview what Miren will detect about your app before actually building it. Great for understanding how your project will be configured. ([#485](https://github.com/mirendev/runtime/pull/485))
- **Rust and uv support** - Miren now auto-detects Rust projects and Python projects using uv, and builds them appropriately. ([#485](https://github.com/mirendev/runtime/pull/485))
- **Log filtering** - Filter logs by service name with `miren logs --service <name>` and by content with `miren logs -g <pattern>`. Also includes a faster chunked log streaming API under the hood. ([#487](https://github.com/mirendev/runtime/pull/487), [#466](https://github.com/mirendev/runtime/pull/466))
- **Debug networking commands** - New `miren debug netdb` commands for inspecting IP allocations and cleaning up orphaned leases. Helpful for advanced troubleshooting. ([#478](https://github.com/mirendev/runtime/pull/478))

**Bug Fixes**

- **Fixed IP address leaks** - Resolved several issues where IP addresses could leak during sandbox lifecycle events, container cleanup, and entity patch failures. ([#479](https://github.com/mirendev/runtime/pull/479))
- **Fixed stale pool reference** - Deleting and recreating an IP pool no longer causes "error acquiring lease" failures. ([#483](https://github.com/mirendev/runtime/pull/483))
- **Fixed LSVD write handling** - LSVD now uses proper Go file writes instead of raw unix calls, improving reliability. ([#477](https://github.com/mirendev/runtime/pull/477))
- **Fixed deployment cancellation race** - Cancelling a deploy with Ctrl-C no longer causes a race condition between the main and UI goroutines. ([#482](https://github.com/mirendev/runtime/pull/482))
- **Fixed authentication bypass** - Local/non-cloud mode now properly requires client certificates. ([#469](https://github.com/mirendev/runtime/pull/469))
- **Fixed entity revision check** - Entity patches no longer incorrectly enforce revision checks when `fromRevision` is 0. ([#470](https://github.com/mirendev/runtime/pull/470))
- **Fixed IPv6 environments** - VictoriaMetrics and VictoriaLogs now listen on IPv6, fixing issues in environments with IPv6 enabled. ([#481](https://github.com/mirendev/runtime/pull/481))

**Documentation**

- Updated system requirements to 4GB RAM and 20GB disk ([#480](https://github.com/mirendev/runtime/pull/480))
- Improved getting started documentation ([#471](https://github.com/mirendev/runtime/pull/471))
- Fixed missing pages in docs sidebar navigation ([#467](https://github.com/mirendev/runtime/pull/467))

---

## v0.1.0
*2025-12-09*

Initial preview release.
