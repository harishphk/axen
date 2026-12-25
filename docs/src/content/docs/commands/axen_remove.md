---
title: axen remove
description: Reference for axen remove
---

## axen remove

Remove a repository or specific skills

```
axen remove [namespace] [flags]
```

### Options

```
  -a, --all              Remove the entire repository and all its skills
  -b, --bundle strings   Comma-separated list of specific bundles to remove
  -d, --dry-run          Preview changes without executing
  -e, --exclude          Automatically add removed skills to the exclude list (bypasses prompt)
  -h, --help             help for remove
  -s, --skills strings   Comma-separated list of specific skills to remove
      --stop-sync        Stop auto-syncing all skills when removing from a sync_all source (bypasses prompt)
```

### Options inherited from parent commands

```
      --no-color   Disable colored output
  -v, --verbose    Enable verbose/debug logging
```

### SEE ALSO

* [axen](/commands/axen/)	 - Axen - A minimal skill manager for AI agents

