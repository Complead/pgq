# Repository Guidelines

## Overview

`pgq` is a PostgreSQL query tool for [pi](https://pi.dev) with SSH tunnel support and named profiles. It's distributed as a pi package (skill + pre-built binary).

## Development

- Build: `go build -o pgq.exe .`
- Test locally: `./pgq.exe --profile <name> "SELECT 1"`
- Release: tag with `vX.Y.Z` and push — GitHub Actions builds binaries for all platforms

## Rules

- **Do not commit or push without explicit user approval.**
- **Do not create tags or releases without explicit user approval.**
