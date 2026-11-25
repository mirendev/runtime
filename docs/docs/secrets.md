---
title: Secrets
description: Store credentials encrypted in your cluster and reference them from app config, with every deploy recording which version it used.
keywords: [secrets, credentials, encryption, rotation, env vars, secret backend]
---

import CliCommand from '@site/src/components/CliCommand';

# Secrets

A secret is a credential Miren holds **encrypted**, that your app config **points at** rather than contains. There are two ways to get one. Mark an env var sensitive, with `miren env set -s` or `sensitive = true` in `app.toml`, and Miren stores it as a secret that [belongs to that app](#sensitive-env-vars-are-stored-as-secrets). Or store a secret yourself with `miren secret set` and reference it from every app that needs it.

| | `miren env set -s KEY` | `miren secret set` and a reference |
|---|---|---|
| Stored | encrypted at rest | encrypted at rest |
| In CLI output | never present, only the reference is | never present, only the reference is |
| Used by | the one app that set it | any app that references it |
| Rotation | set the variable again | rotate once, apps re-pin |

Use `-s` for a credential one app needs. Use a secret of your own when several apps share a credential, or when you want to rotate it in one place.

Miren decrypts a secret only into memory, never back to the cluster store in the clear. This happens at two points by default: when a deploy resolves your reference to a concrete version, and when the container that needs the value is created. A build can add a third, for a [build secret](#using-a-secret-at-build-time) or a [sensitive env var](#sensitive-env-vars-during-a-build): the value is decrypted into the builder's memory for the steps that use it, which BuildKit keeps out of the image unless your own build command copies or prints it.

## Storing a secret

<CliCommand context="client">

```miren
miren secret set payments/stripe-key
```

</CliCommand>

You are prompted with masking; the value is never echoed, logged, or written to disk by the CLI. Each write mints an immutable version and prints its handle:

```text
Stored payments/stripe-key@x1A  (cluster, enabled)
```

That `@x1A` is the version. It is an opaque id, not a counter.

To read a value from a file instead of being prompted — useful for certificates and JSON keys — use `--value @filename`. A trailing newline is trimmed, since a credential with one appended is the most common way a copied token stops working.

<CliCommand context="client">

```miren
miren secret set tls/cert --value @server.pem
```

</CliCommand>

Storing a value identical to the current version is reported as unchanged rather than minting a duplicate, so re-running the command is safe.

## Using a secret in an app

Point an environment variable at it. The value does not travel through your shell, your config file, or your terminal — only the reference does.

<CliCommand context="client">

```miren
miren env set -e STRIPE_API_KEY --ref payments/stripe-key
```

</CliCommand>

`--backend` defaults to `cluster`, so it is only needed when you have another backend registered.

Or declare it in `app.toml`, which is safe to commit:

```toml
[[env]]
key = "STRIPE_API_KEY"
backend = "cluster"
ref = "payments/stripe-key"
```

Your app reads `STRIPE_API_KEY` as an ordinary environment variable. Nothing in the app needs to know it came from a secret.

`miren env list` shows the reference rather than a mask, because there is no local value to hide:

```text
NAME             VALUE                              SOURCE
STRIPE_API_KEY   → cluster:payments/stripe-key@x1A  manual
DATABASE_POOL    10                                 manual
```

Note the asymmetry: `backend` is optional on the command line but **required** in `app.toml`, where a `ref` without one is rejected rather than assumed. A reference cannot be combined with a value — set one or the other.

## Sensitive env vars are stored as secrets

You don't have to create a secret yourself to get one. A sensitive env var, set with `miren env set -s`, `miren deploy -s`, or `sensitive = true` in `app.toml`, is stored as a secret that [belongs to its app](#secrets-that-belong-to-an-app), and the app's config keeps only a reference to it:

<CliCommand context="client">

```miren
miren env set -s DATABASE_PASSWORD
```

</CliCommand>

```text
NAME                VALUE                                     SOURCE
DATABASE_PASSWORD   → cluster:shop/DATABASE_PASSWORD@k2T      manual
```

The secret lives at `<app>/<KEY>`, `<app>/<service>/<KEY>` for a variable scoped to one service, or `<app>/tasks/<task>/<KEY>` for one scoped to a task. A name a secret path can't hold as is, such as `_API_TOKEN` or `spring.datasource.password`, is spelled out behind an `x-` prefix instead, so `spring.datasource.password` lives at `<app>/x-spring_2Edatasource_2Epassword`. Setting the variable again stores a new version of the secret, and setting the same value again reuses the current one. Your app reads `DATABASE_PASSWORD` the same way it always has.

Secrets are write-only, so nothing in the CLI shows a sensitive value once it is set. To change one, set it again.

An existing app's sensitive values move into secrets the next time any version of it is created, by a deploy or an env change. Versions created before that still hold the old values inline until they are pruned, and so do etcd snapshots taken before the upgrade. If that matters for a credential, rotate it. A deploy's workflow record (its saga) also holds the sensitive values that deploy was given, until saga retention removes the record.

## Using a secret at build time

An `[[env]]` reference reaches your app at runtime, not during the build. A build sometimes needs a credential of its own: a token for a private package registry, or for a private Git repository your app depends on. For those, declare a build secret under `[build]` in `app.toml`.

Each entry has an `id` and a `ref` naming the secret. `backend` names which store to resolve against and defaults to `cluster`, Miren's own built-in store (see [Backends](#backends) for registering others), so you set it only when the secret lives in a different backend. The `id` may contain letters, digits, and `_.-`.

How the build uses the secret depends on how your app builds.

### Automatic language builds

When Miren builds your app from its detected language, it mounts each build secret on the step that installs your dependencies, as an environment variable (`env`) or a file (`file`). [Private Dependencies](./private-dependencies.md) walks through it, with recipes for private Git repositories and for npm, Bundler, pip, uv, Poetry, and Cargo registries.

The secret is mounted only on the steps that fetch dependencies, and it is never written to a layer. Its value is not part of the build cache key either, so rotating it doesn't force a rebuild.

### Dockerfile builds

A Dockerfile build ignores `env` and `file`. You wire each secret into a `RUN --mount=type=secret` step yourself, using the `id`:

```toml
[build]
dockerfile = "Dockerfile"

[[build.secrets]]
id = "npm_token"
ref = "registry/npm-token"
```

The value appears as a file under `/run/secrets/<id>` for the duration of that one `RUN`, and BuildKit places it nowhere else on its own. What your command does with it from there is the subject of the warning below:

```dockerfile
RUN --mount=type=secret,id=npm_token \
    NPM_TOKEN="$(cat /run/secrets/npm_token)" npm ci
```

### How build secrets are kept out of the image

The credential is resolved to plaintext only in the builder's memory, handed to BuildKit over the build session, and mounted into the steps that ask for it. It never becomes a build argument, and BuildKit never writes it to the build log or an image layer on its own, so it is not visible in `docker history` or to anyone who later pulls the image. A plain variable set with `-e` is different: it is passed to the build as a build argument, which does end up in the image.

### Sensitive env vars during a build

Sensitive env vars reach a build the same way build secrets do, never as build arguments. This covers the values Miren stores for you; a secret you reference yourself with `[[env]]` or `--ref` stays out of the build, so declare a build secret for that. An automatic language build exposes each one in the environment of the steps that see your other variables, such as asset precompilation and `onbuild` commands. A Dockerfile build gets each one as a secret named after the variable, which a `RUN` step can read into its environment:

```dockerfile
RUN --mount=type=secret,id=DATABASE_PASSWORD,env=DATABASE_PASSWORD \
    bin/rails assets:precompile
```

A Dockerfile `ARG` with the name of a sensitive variable is empty, and the build prints a warning that shows the `RUN --mount` line to use instead.

:::warning[Read the secret, don't print it]
BuildKit keeps the value out of layers and out of its own logs, but it cannot stop a command from leaking it. If a Dockerfile copies it into an `ENV`, or anything writes it to a file a later layer keeps or prints it to the build log (an `echo`, a `set -x`, a verbose tool, an install script in one of your dependencies), the value ends up in the image or the log.
:::

A build secret must resolve at build time: if the `ref` cannot be found, or the cluster has no secret backend registered, the build fails rather than proceeding without the credential. An automatic language build also fails on a secret with neither `env` nor `file`, since it would have nowhere to put it. Each `id` must be unique within the list and contain only letters, digits, and `_.-`, and the value is capped at 500 KB.

## Pinning: which version a deploy used

Every deploy records the exact secret version it resolved. That pin — the `@x1A` above — is stored in the immutable config for that app version.

This is what makes two things work:

- **"What did we ship?"** is answerable for the most sensitive input a deploy has.
- **Rollback restores the right secret.** Rolling back to an older version brings back the value *that version ran with*, not today's. Miren never deletes a version an old config still points at.

## Rotating

Rotating mints a new version. **Running apps are not disturbed** — there is no surprise mid-run swap.

<CliCommand context="client">

```miren
miren secret set payments/stripe-key
```

</CliCommand>

How the rotation reaches your apps depends on how the reference was authored:

- **Declared in `app.toml`** — the reference floats, so the next `miren deploy` picks up the new version automatically.
- **Set with `miren env set`** — the reference is pinned when you set it, so re-run the same `env set` command to move it. This rolls out immediately.

To hold a variable at a specific version regardless, write the version into the reference: `--ref payments/stripe-key@x1A`. This is how you run a rotation overlap, with one variable tracking the new value and another holding the outgoing one while the change propagates.

## Revoking

Disabling a version stops it resolving. Anything still pointing at it **fails closed** on its next deploy rather than falling back to a different value — a revoked credential must never silently become a working one.

<CliCommand context="client">

```miren
miren secret disable payments/stripe-key@x1A
```

</CliCommand>

Disabling is reversible with `miren secret enable`; the value itself is untouched.

:::warning[Revoking does not reach running processes]
Already-running sandboxes keep the value they started with. Disabling a version prevents new resolutions — it does not reach into processes that already hold the secret. Restart or redeploy the affected apps if you need them off the old value.
:::

:::danger[Destroy cannot be undone]
`miren secret destroy` deletes the value for good, and anything still referencing that version can never resolve again. Prefer `miren secret disable` when responding to a leak: it fails closed just as hard and leaves you able to recover if something still needed the value.
:::

## Seeing what you have

<CliCommand context="client">

```miren
miren secret list
miren secret versions payments/stripe-key
```

</CliCommand>

```text
PATH                 APP   BACKEND  CURRENT  VERSIONS
payments/stripe-key  -     cluster  @m4Q     @m4Q @x1A(disabled)
registry/npm-token   -     cluster  @p7R     @p7R
shop/db-password     shop  cluster  @k2T     @k2T
```

`APP` names the app a secret belongs to, or `-` for one any app can use. See [Secrets that belong to an app](#secrets-that-belong-to-an-app).

Both support `--format json`.

## Secrets that belong to an app

A secret can belong to one app. Name the app when you create the secret:

<CliCommand context="client">

```miren
miren secret set shop/db-password --app shop
```

</CliCommand>

A secret created without `--app` belongs to no app, and works exactly as described above for every caller. The app is assigned only when a secret is created, so `--app` on an existing secret fails unless the secret already belongs to that app. The path is only a name: `shop/` in the example is a convention, and grants nothing.

A secret that belongs to an app is kept to that app in two ways:

- **Only that app's config can reference it.** An `[[env]]` or `[[build.secrets]]` entry, or `miren env set --ref`, that points another app at it fails the deploy or the write. This holds for operators too: to share a secret between apps, leave it unowned.
- **Only callers allowed to act on that app can reach it.** Secret commands check the caller's access to the owning app as well as to the secret store, so a caller limited to some apps does not see or touch the secrets of the others.

Deleting an app deletes the secrets that belong to it, along with all their versions. Nothing can recover them, and creating a new app with the same name does not bring them back.

## How it is stored

Each version is sealed with its own random data key, and only that key is encrypted by a cluster key. So:

- Rotating the cluster key re-encrypts a few bytes per version, never the values themselves.
- A leaked data key exposes exactly one version rather than every secret.
- The cluster key only ever performs small fixed-size operations, so it can move behind a KMS later without your stored data changing shape.

Within Miren, the plaintext exists only transiently and only in memory: while a deploy resolves it, and while the container that needs it is being created. It is never written to the cluster store, a sandbox spec, an image layer, or a log.

On a multi-node cluster the value does cross the network once. A runner holds no key material, so the coordinator decrypts and returns the value over the cluster's authenticated connection, where it lives only long enough to be handed to the container.

Once the container starts, your application holds its own copy for as long as it runs — an environment variable is readable by the process and anything that can inspect it. Miren stops handing the value around; it cannot un-give it to the app you handed it to.

:::warning[Protect your etcd backups]
After migration, etcd holds the authoritative secret keyring and cluster CA, encrypted under a host-only key at `<data-path>/server/cluster-sealing.key`. The local `secrets.keyring` and CA files are recoverable caches; the sealing key is not. Back it up separately to a restricted location, never together with snapshots sent to Cloud. Without it, an etcd snapshot cannot decrypt secrets or recover signing credentials.

Restore requires both the snapshot and the original sealing key, installed with permissions `0600` before coordinator startup. See [coordinator metadata](./server-config.md#coordinator-metadata). Losing the sealing key and its separate backup makes secrets unrecoverable. Before upgrading an older cluster, retain its keyring and CA backups until migration succeeds, then keep backing up the sealing key. Restrict snapshot access too: not all application/entity data is encrypted.
:::

## The cluster key

Everything above rotates *secrets*. The key that encrypts them rotates too, and Miren handles it.

Each stored version is sealed with its own data key, and only that data key is encrypted by the cluster key. Rotating the cluster key therefore rewrites a few dozen bytes per version and never touches the values themselves, so the work does not grow with how large your secrets are.

A cluster rotates its key automatically once it passes 90 days old (`secrets.key_rotation_period`; set it to `0` to rotate only on request). To rotate now, which is what an incident calls for:

<CliCommand context="client">

```miren
miren secret rotate-key
miren secret keyring
```

</CliCommand>

```text
KEY          CURRENT  AGE       VERSIONS
Qa1gSJKRrOU  -        3 months  12
p9XmK2vNbQs  ✓        just now  4

Rotating off Qa1gSJKRrOU — 4 versions rewrapped so far.
```

A key other than the current one with versions still on it is a rotation part-way through. Nothing is unreadable while that runs — every key in the ring can still decrypt what it wrapped — and the old key is retired only once its count reaches zero. An interrupted rotation resumes on its own, because the work left is "versions still on the old key", which the cluster can always re-ask.

:::note[Rotating the key does not touch your secrets]
This changes how values are encrypted at rest. It does not change any secret's value or mint new versions, so nothing referencing a secret needs redeploying.
:::

## Backends

`cluster` is Miren's own store, and is always available. It is one *backend instance* among what a cluster may register — the model is designed so that external managers (Vault, AWS Secrets Manager, GCP Secret Manager) can be registered alongside it under their own names, with references written the same way:

```toml
[[env]]
key = "SIGNING_KEY"
backend = "prod-vault"
ref = "secret/data/storefront#signing"
```

Miren only ever *reads* an external manager — it never writes into one, so that manager stays the source of truth for its own secrets. Only the `cluster` backend ships today.
