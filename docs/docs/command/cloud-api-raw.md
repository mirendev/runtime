---
title: "miren cloud api raw"
sidebar_label: "cloud api raw"
description: "Send a request to any Miren Cloud API endpoint"
---

# miren cloud api raw

Send a request to any Miren Cloud API endpoint

## Usage

```bash
miren cloud api raw <method> <path> [flags]
```

## Arguments

- `method` — HTTP method
- `path` — Path, relative to /api/v2 unless it starts with /api/

## Flags

- `--data, -d` — Request body; @file reads it from a file, @- from stdin
- `--identity, -i` — Cloud identity to use

## Global Options

- `--options` — Path to file containing options
- `--server-address` — Server address to connect to (default: `127.0.0.1:8443`)
- `--verbose, -v` — Enable verbose output

## Examples

**Read a cluster:**

```bash
miren cloud api raw GET /clusters/cluster-abc123
```

**Send a body:**

```bash
miren cloud api raw PATCH /clusters/cluster-abc123 --data '{"tags":{"env":"prod"}}'
```

## See also

- [`miren cloud api`](./cloud-api.md)
