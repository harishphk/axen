---
title: axen install
description: Reference for axen install
---

## axen install

Install skills from a local path or git repository

```
axen install [namespace] [flags]
```

### Options

```
  -a, --all                        Install/Sync all skills from the manifest
  -b, --bundle strings             Comma-separated list of skill bundles to install
  -c, --conflict-strategy string   Conflict resolution strategy: prompt, overwrite, keep (default "prompt")
  -d, --dry-run                    Preview changes without executing
  -f, --force                      Overwrite existing skills
  -h, --help                       help for install
  -s, --skills strings             Comma-separated list of specific skills to install
  -t, --targets strings            Comma-separated list of target directories to install into
```

### Options inherited from parent commands

```
      --no-color   Disable colored output
  -v, --verbose    Enable verbose/debug logging
```

### SEE ALSO

* [axen](/commands/axen/)	 - Axen - A minimal skill manager for AI agents

