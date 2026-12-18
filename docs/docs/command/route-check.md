---
title: "miren route check"
sidebar_label: "route check"
description: "Check what's left before a hostname goes live"
---

# miren route check

Check what's left before a hostname goes live

## Usage

```bash
miren route check <host> [flags]
```

## Arguments

- `host` — Hostname to check (e.g., shop.example.com)

## Flags

- `--cluster, -C` — Cluster name
- `--config` — Path to the config file
- `--format` — Output format (text, json) (default: `text`)
- `--json` — Shorthand for --format json

## Global Options

- `--options` — Path to file containing options
- `--server-address` — Server address to connect to (default: `127.0.0.1:8443`)
- `--verbose, -v` — Enable verbose output

## Examples

**Check a hostname's DNS, certificate, and app:**

```bash
miren route check shop.example.com
```

## See also

- [`miren route`](./route.md)
